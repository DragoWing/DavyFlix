import Hls from "hls.js";

import { randomUUID } from "@/lib/uuid";
import { detectBandwidthEstimateKbpsV3 } from "@/player/client-context-v3";
import type { PlayerConfig } from "@/player/context/PlayerConfigContext";
import { replanV2 } from "@/player/lifecycle-v2";
import { buildReplanRequestV3, buildStartRequestV3 } from "@/player/playback-session-wire-v3";
import {
  QUALITY_ORIGINAL_V3,
  type ClientCodecCapabilitiesV3,
  type ClientPlaybackContextV3,
  type PlanV3,
} from "@/player/protocol-v3";
import { sendSessionProgress, stopSequencedSession } from "@/player/session-mutations";
import { startPlaybackV2 } from "@/player/start-v2";
import { buildPlayerStreamUrl } from "@/player/stream-url";
import type { PlayerSubtitleInfo } from "@/player/types";

import { fetchLiveOnAir, type IptvProgramme, type LiveOnAir } from "./api";

/**
 * DavyFlix fork: plays a DavyFlix Live (library) channel.
 *
 * The server says what the channel plays and how far in it is (on-air); this
 * starts an ordinary playback session of that file at that position, so
 * AIOStreams versions, transcoding and subtitles work as on a title's page.
 * Progress is client-owned, so watching a channel never changes the profile's
 * history or resume points. At the end of a programme the next one starts.
 */

/** What the player shows about the running programme. */
export interface LibraryTuning {
  subtitles: PlayerSubtitleInfo[];
  /** The server's own subtitle choice for the profile, or null. */
  selectedSubtitle: number | null;
  /** Title time minus player time. */
  timelineOffset: number;
  startPosition: number;
}

export interface LibraryChannelCallbacks {
  onStatus: (status: "loading" | "reconnecting" | "playing" | "error") => void;
  onTuned: (tuning: LibraryTuning | null) => void;
  /** Nothing playable is on now: the next programme starts later. */
  onWaiting: (next: IptvProgramme | "soon" | null) => void;
  /** Seconds behind the channel's own clock, and how far back it can go. */
  onClock: (behind: number, max: number) => void;
}

export interface LibraryChannelPlayer {
  /** Moves to this many seconds behind the channel (0 is live). */
  goTo: (behind: number) => void;
  destroy: () => void;
}

const HEARTBEAT_MS = 10_000;
/** Quick zaps past a channel start nothing on the server. */
const ZAP_SETTLE_MS = 300;
/** A title that runs a little past its slot may finish. */
const OVERRUN_SECONDS = 90;
/** A programme that follows on within this time starts at its beginning. */
const FOLLOW_ON_SECONDS = 120;
/** The next programme gets its session this long before the current one ends. */
const PREPARE_SECONDS = 30;
const PREPARE_WAIT_MS = 15_000;
const MAX_FAILURES = 5;
/** Replans of one session before it is started afresh. */
const MAX_REPLANS = 2;
const LOAD_RETRY = { maxNumRetry: 6, retryDelayMs: 1_000, maxRetryDelayMs: 8_000 };
/** A segment or playlist may block while the server encodes it. */
const LOAD_POLICY = {
  default: {
    maxTimeToFirstByteMs: 45_000,
    maxLoadTimeMs: 60_000,
    timeoutRetry: LOAD_RETRY,
    errorRetry: LOAD_RETRY,
  },
};

interface RunningTitle {
  plan: PlanV3;
  sessionId: string;
  attemptId: string;
  planKeys: string[];
}

/** Where in the live programme to start, given how far behind the viewer is. */
export function startPositionFor(
  livePosition: number,
  behind: number,
  followsProgramme: boolean,
): number {
  const position = Math.max(0, livePosition - behind);
  return followsProgramme && position < FOLLOW_ON_SECONDS ? 0 : position;
}

function subtitlesOf(plan: PlanV3, fileId: number, config: PlayerConfig): PlayerSubtitleInfo[] {
  const token = config.getAccessToken();
  return plan.subtitle.inventory
    .filter((item) => item.delivery === "sidecar" && !!item.url)
    .map((item) => ({
      index: item.combined_index,
      media_file_id: fileId,
      track_id: item.track_id,
      language: item.language ?? "",
      codec: item.codec,
      label: item.label ?? item.language ?? `${item.combined_index + 1}`,
      source:
        item.source === "external" || item.source === "embedded" || item.source === "downloaded"
          ? item.source
          : undefined,
      forced: item.forced,
      hearing_impaired: item.hearing_impaired,
      default: item.default,
      url: buildPlayerStreamUrl(config.apiBaseUrl, item.url ?? "", token),
    }));
}

export function playLibraryChannel({
  video,
  channelId,
  config,
  clientCapabilities,
  clientPlaybackContext,
  startBehind,
  callbacks,
}: {
  video: HTMLVideoElement;
  channelId: string;
  config: PlayerConfig;
  clientCapabilities: ClientCodecCapabilitiesV3;
  clientPlaybackContext: ClientPlaybackContextV3;
  startBehind: number;
  callbacks: LibraryChannelCallbacks;
}): LibraryChannelPlayer {
  let destroyed = false;
  /** Bumped by every new start; an older one that answers late is dropped. */
  let generation = 0;
  let hls: Hls | null = null;
  let timer: number | undefined;
  let failures = 0;
  let replans = 0;
  let airing: { info: LiveOnAir; askedAt: number } | null = null;
  let running: RunningTitle | null = null;
  /** The next programme, started ahead so the change takes no time on the server. */
  let prepared: { start: string; fileId: number; title: RunningTitle } | null = null;
  /** The programme `prepared` was asked for while this one ran; asked once. */
  let preparedAfter: string | null = null;
  let preparing: Promise<void> = Promise.resolve();
  let preparation = 0;
  let stopping: Promise<unknown> = Promise.resolve();
  let pendingStart: number | null = null;

  const livePosition = () =>
    airing ? airing.info.start_position + (performance.now() - airing.askedAt) / 1000 : 0;
  const offset = () => running?.plan.timeline.timeline_offset_seconds ?? 0;
  const titleTime = () => video.currentTime + offset();
  const behind = () => (running ? Math.max(0, livePosition() - titleTime()) : startBehind);
  const slotSeconds = () => {
    const programme = airing?.info.programme;
    if (!programme) return Number.POSITIVE_INFINITY;
    return (Date.parse(programme.end) - Date.parse(programme.start)) / 1000;
  };

  const unload = () => {
    hls?.destroy();
    hls = null;
    video.removeAttribute("src");
    video.load();
  };
  const stopSession = () => {
    const session = running;
    running = null;
    if (!session) return;
    stopping = stopSequencedSession(config, session.sessionId, true).catch(() => undefined);
  };
  const dropPrepared = () => {
    const title = prepared?.title;
    prepared = null;
    preparedAfter = null;
    preparation += 1;
    if (title) void stopSequencedSession(config, title.sessionId, true).catch(() => undefined);
  };
  const later = (ms: number, run: () => void) => {
    window.clearTimeout(timer);
    timer = window.setTimeout(() => {
      if (!destroyed) run();
    }, ms);
  };

  const failed = () => {
    if (destroyed) return;
    const back = running ? behind() : startBehind;
    stopSession();
    unload();
    generation += 1;
    failures += 1;
    if (failures > MAX_FAILURES) {
      callbacks.onStatus("error");
      return;
    }
    callbacks.onStatus("reconnecting");
    later(Math.min(1_000 * 2 ** (failures - 1), 15_000), () => void tune(back, null));
  };

  /** Loads what a plan points at and starts it at the plan's own position. */
  const load = (plan: PlanV3) => {
    unload();
    const url = buildPlayerStreamUrl(config.apiBaseUrl, plan.stream.url, config.getAccessToken());
    const start = plan.timeline.player_start_seconds;
    pendingStart = start;
    const isHls = plan.stream.protocol === "hls";
    if (isHls && Hls.isSupported()) {
      let mediaRecoveries = 0;
      const player = new Hls({
        lowLatencyMode: false,
        maxBufferLength: 40,
        backBufferLength: 60,
        startPosition: start,
        startFragPrefetch: true,
        manifestLoadPolicy: LOAD_POLICY,
        playlistLoadPolicy: LOAD_POLICY,
        fragLoadPolicy: LOAD_POLICY,
      });
      hls = player;
      player.subtitleDisplay = false;
      player.on(Hls.Events.ERROR, (_event, data) => {
        if (!data.fatal || destroyed || hls !== player) return;
        if (data.type === Hls.ErrorTypes.MEDIA_ERROR && mediaRecoveries < 2) {
          mediaRecoveries += 1;
          player.recoverMediaError();
          return;
        }
        void recover(
          data.type === Hls.ErrorTypes.NETWORK_ERROR ? "network_error" : "decoder_error",
          data.details,
        );
      });
      player.loadSource(url);
      player.attachMedia(video);
    } else {
      video.src = url;
    }
    void video.play().catch(() => undefined);
  };

  const adopt = (plan: PlanV3, fileId: number) => {
    callbacks.onTuned({
      subtitles: subtitlesOf(plan, fileId, config),
      selectedSubtitle: plan.selected_tracks.subtitle?.index ?? null,
      timelineOffset: plan.timeline.timeline_offset_seconds,
      startPosition: plan.timeline.source_start_seconds,
    });
    load(plan);
  };

  /** Asks the server for another way to play this title after a failure. */
  const recover = async (classification: string, message?: string) => {
    const session = running;
    const mine = generation;
    if (!session || replans >= MAX_REPLANS) {
      failed();
      return;
    }
    replans += 1;
    callbacks.onStatus("reconnecting");
    const position = titleTime();
    const attempted = [...session.planKeys, session.plan.plan_attempt_key];
    try {
      const decision = await replanV2(
        config,
        session.sessionId,
        buildReplanRequestV3({
          operation: "failure_recovery",
          positionSeconds: position,
          failure: { classification, ...(message ? { message } : {}) },
          plan: session.plan,
          playbackAttemptId: session.attemptId,
          replanRequestId: randomUUID(),
          planAttemptId: randomUUID(),
          qualityPreference: QUALITY_ORIGINAL_V3,
          attemptedPlanKeys: attempted,
          attemptCount: attempted.length,
          clientCapabilities,
          clientPlaybackContext,
        }),
      );
      if (destroyed || mine !== generation || running !== session) return;
      const plan = decision.playback_plan;
      if (!plan) {
        failed();
        return;
      }
      running = {
        ...session,
        plan,
        sessionId: plan.session_id ?? session.sessionId,
        planKeys: attempted,
      };
      adopt(plan, Number(airing?.info.file_id ?? 0));
    } catch {
      if (!destroyed && mine === generation) failed();
    }
  };

  /** Starts a playback session of a file on the server; nothing loads yet. */
  const openTitle = async (
    fileId: number,
    profileId: string,
    position: number,
  ): Promise<RunningTitle | null> => {
    const attemptId = randomUUID();
    const estimate = detectBandwidthEstimateKbpsV3();
    const decision = await startPlaybackV2(config, {
      ...buildStartRequestV3({
        fileId,
        profileId,
        playbackAttemptId: attemptId,
        qualityPreference: QUALITY_ORIGINAL_V3,
        position,
        forceStartPosition: true,
        progressPersistence: "client",
        fileSelection: "auto",
        bandwidthEstimateKbps: estimate ?? null,
        bandwidthEstimateSource: estimate === undefined ? undefined : "probe",
        clientCapabilities,
        clientPlaybackContext,
      }),
      // The Live player draws every subtitle itself, as plain text.
      subtitle_fidelity_preference: "compatible",
    });
    const plan = decision.playback_plan;
    const sessionId = plan?.session_id ?? decision.session_id;
    if (plan && sessionId) return { plan, sessionId, attemptId, planKeys: [] };
    if (sessionId) void stopSequencedSession(config, sessionId, true).catch(() => undefined);
    return null;
  };

  /** Starts the running programme's file at this many seconds into it. */
  const start = async (position: number) => {
    const fileId = Number(airing?.info.file_id ?? 0);
    const profileId = config.getProfileId();
    generation += 1;
    const mine = generation;
    replans = 0;
    callbacks.onStatus("loading");
    if (!fileId || !profileId) {
      failed();
      return;
    }
    stopSession();
    unload();
    try {
      // A profile may be limited to one stream: let the previous one end first.
      await Promise.race([stopping, new Promise((resolve) => setTimeout(resolve, 1_500))]);
      if (destroyed || mine !== generation) return;
      const title = await openTitle(fileId, profileId, position);
      if (destroyed || mine !== generation) {
        if (title) {
          void stopSequencedSession(config, title.sessionId, true).catch(() => undefined);
        }
        return;
      }
      if (!title) {
        failed();
        return;
      }
      running = title;
      adopt(title.plan, fileId);
    } catch {
      if (!destroyed && mine === generation) failed();
    }
  };

  /**
   * Starts the session of what follows while the current programme still runs:
   * finding a working stream is what takes the time at a change. When the
   * server refuses (a limit of one stream), the change just takes longer.
   */
  const prepareNext = async (programme: IptvProgramme) => {
    const profileId = config.getProfileId();
    if (!profileId) return;
    preparedAfter = programme.start;
    preparation += 1;
    const mine = preparation;
    try {
      // A viewer who is behind goes on with what is on the channel by then.
      const info = await fetchLiveOnAir(channelId, livePosition() < slotSeconds());
      const fileId = Number(info.file_id ?? 0);
      if (destroyed || mine !== preparation) return;
      if (info.status !== "on_air" || !info.programme || !fileId) return;
      const title = await openTitle(fileId, profileId, 0);
      if (!title) return;
      if (destroyed || mine !== preparation) {
        void stopSequencedSession(config, title.sessionId, true).catch(() => undefined);
        return;
      }
      prepared = { start: info.programme.start, fileId, title };
    } catch {
      // The change starts the session itself then.
    }
  };

  /**
   * Asks what is on and plays it. `after` is the programme that just ended:
   * the next one then starts at its beginning, also when the same one is still
   * on (its file is shorter than its slot).
   */
  const tune = async (back: number, after: IptvProgramme | null) => {
    generation += 1;
    const mine = generation;
    callbacks.onWaiting(null);
    try {
      if (after) {
        // Almost ready is still sooner than starting over.
        await Promise.race([
          preparing,
          new Promise((resolve) => setTimeout(resolve, PREPARE_WAIT_MS)),
        ]);
      }
      let info = await fetchLiveOnAir(channelId);
      if (destroyed || mine !== generation) return;
      const stillOn = (p: IptvProgramme | null | undefined) =>
        !!after && !!p && Date.parse(p.start) <= Date.parse(after.start);
      if (info.status === "on_air" && stillOn(info.programme)) {
        // DavyFlix: the title ended before its slot. The next programme starts
        // now rather than at its slot, so the viewer does not wait; the viewer
        // is then a little ahead of the channel. More than a slot ahead, the
        // channel waits as before.
        const next = await fetchLiveOnAir(channelId, true);
        if (destroyed || mine !== generation) return;
        if (next.status === "on_air" && next.programme && !stillOn(next.programme)) info = next;
      }
      airing = { info, askedAt: performance.now() };
      const ended = stillOn(info.programme);
      if (info.status !== "on_air" || !info.programme || ended) {
        stopSession();
        unload();
        callbacks.onTuned(null);
        callbacks.onWaiting(info.next ?? "soon");
        const wait = Date.parse(info.until) - Date.parse(info.server_time);
        later(Math.min(Math.max(wait, 2_000), 60_000), () => void tune(0, after));
        return;
      }
      const slot = slotSeconds();
      const position = startPositionFor(info.start_position, back, !!after);
      const ready = prepared;
      if (ready && after && position === 0 && ready.start === info.programme.start) {
        prepared = null;
        preparedAfter = null;
        stopSession();
        replans = 0;
        airing.info = { ...info, file_id: String(ready.fileId) };
        running = ready.title;
        callbacks.onStatus("loading");
        adopt(ready.title.plan, ready.fileId);
        return;
      }
      dropPrepared();
      await start(Number.isFinite(slot) ? Math.min(position, slot) : position);
    } catch {
      if (!destroyed && mine === generation) failed();
    }
  };

  const advance = () => {
    const programme = airing?.info.programme ?? null;
    const back = behind();
    stopSession();
    void tune(back, programme);
  };

  const onPlaying = () => {
    if (!running) return;
    callbacks.onStatus("playing");
  };
  const onLoadedMetadata = () => {
    // hls.js seeks by itself (startPosition); a native source does not.
    if (hls || pendingStart === null) return;
    if (pendingStart > 0.5) video.currentTime = pendingStart;
    pendingStart = null;
  };
  const onEnded = () => {
    if (running) advance();
  };
  const onError = () => {
    if (!running || hls || !video.error) return;
    void recover(video.error.code === 2 ? "network_error" : "decoder_error", video.error.message);
  };
  video.addEventListener("playing", onPlaying);
  video.addEventListener("loadedmetadata", onLoadedMetadata);
  video.addEventListener("ended", onEnded);
  video.addEventListener("error", onError);

  let lastBeat = 0;
  let lastPreparedBeat = 0;
  let steadySince = 0;
  const ticker = window.setInterval(() => {
    if (destroyed) return;
    const now = Date.now();
    if (prepared && now - lastPreparedBeat >= HEARTBEAT_MS) {
      lastPreparedBeat = now;
      void sendSessionProgress(config, prepared.title.sessionId, {
        position: 0,
        is_paused: true,
      }).catch(() => undefined);
    }
    if (!running) return;
    callbacks.onClock(behind(), Math.max(0, livePosition()));
    if (now - lastBeat >= HEARTBEAT_MS && video.readyState > 0) {
      lastBeat = now;
      void sendSessionProgress(config, running.sessionId, {
        position: titleTime(),
        is_paused: video.paused,
      }).catch(() => undefined);
    }
    if (video.paused || video.readyState < 3) {
      steadySince = now;
      return;
    }
    if (now - steadySince > 30_000) failures = 0;
    const slot = slotSeconds();
    const length = Number.isFinite(video.duration) ? video.duration + offset() : null;
    const mayFinish = length !== null && length <= slot + OVERRUN_SECONDS;
    if (titleTime() >= slot && !mayFinish) {
      advance();
      return;
    }
    const left = (mayFinish ? length : slot) - titleTime();
    const programme = airing?.info.programme;
    if (left <= PREPARE_SECONDS) {
      if (programme && preparedAfter !== programme.start) preparing = prepareNext(programme);
    } else if (preparedAfter && left > PREPARE_SECONDS * 2) {
      // The viewer went back: do not keep a session open for later.
      dropPrepared();
    }
  }, 1_000);

  later(ZAP_SETTLE_MS, () => void tune(startBehind, null));

  return {
    goTo: (target) => {
      if (!airing?.info.programme || !running) return;
      const position = Math.max(0, livePosition() - Math.max(0, target));
      const local = position - offset();
      const { can_seek_anywhere: anywhere } = running.plan.timeline;
      const reachable = (ranges: TimeRanges) => {
        for (let i = 0; i < ranges.length; i++) {
          if (local >= ranges.start(i) && local <= ranges.end(i)) return true;
        }
        return false;
      };
      if (position < slotSeconds() && local >= 0 && (anywhere || reachable(video.buffered))) {
        video.currentTime = local;
        void video.play().catch(() => undefined);
        return;
      }
      // The channel moved on to another programme while the viewer was behind.
      if (position >= slotSeconds()) void tune(Math.max(0, target), null);
      else void start(position);
    },
    destroy: () => {
      destroyed = true;
      generation += 1;
      dropPrepared();
      window.clearTimeout(timer);
      window.clearInterval(ticker);
      video.removeEventListener("playing", onPlaying);
      video.removeEventListener("loadedmetadata", onLoadedMetadata);
      video.removeEventListener("ended", onEnded);
      video.removeEventListener("error", onError);
      stopSession();
      unload();
    },
  };
}
