import type { Dispatch, MutableRefObject, SetStateAction } from "react";
import Hls, { type HlsConfig } from "hls.js";
import { toast } from "sonner";

import { fetchIptvStream, type IptvStream } from "./api";

type MpegtsModule = typeof import("mpegts.js").default;
type MpegtsPlayer = ReturnType<MpegtsModule["createPlayer"]>;

/** Automatic re-tunes in a row before the player gives up and shows Retry. */
const MAX_RECONNECTS = 6;
/** Playback this long without trouble resets the reconnect budget. */
const STABLE_MS = 30_000;
/** A playing stream whose clock stands still this long is re-tuned. */
const STALL_MS = 25_000;

/**
 * hls.js tuned for live channels: keep a few segments behind the live edge,
 * reload the playlist in the background, and retry slow or failed loads
 * several times before an error becomes fatal.
 */
const LIVE_RETRY = { maxNumRetry: 6, retryDelayMs: 1_000, maxRetryDelayMs: 8_000 };
const LIVE_HLS_CONFIG: Partial<HlsConfig> = {
  enableWorker: true,
  lowLatencyMode: false,
  liveSyncDurationCount: 3,
  liveMaxLatencyDurationCount: 10,
  maxBufferLength: 30,
  backBufferLength: 30,
  playlistLoadPolicy: {
    default: {
      maxTimeToFirstByteMs: 10_000,
      maxLoadTimeMs: 20_000,
      timeoutRetry: LIVE_RETRY,
      errorRetry: LIVE_RETRY,
    },
  },
  fragLoadPolicy: {
    default: {
      maxTimeToFirstByteMs: 10_000,
      maxLoadTimeMs: 30_000,
      timeoutRetry: LIVE_RETRY,
      errorRetry: LIVE_RETRY,
    },
  },
};

/** A pause longer than this resumes from the server's buffer instead of the stream. */
const PAUSE_TO_SHIFT_MS = 5_000;
/** Keeps the server's buffer filling while the picture is paused. */
const SHIFT_KEEPALIVE_MS = 10_000;
/** Closer to the channel's own time than this counts as live. */
export const LIVE_EDGE_SECONDS = 20;

export function absolute(path: string): string {
  return new URL(path, window.location.origin).toString();
}

function backoff(n: number): number {
  return Math.min(1000 * 2 ** n, 15_000);
}

interface IptvChannelOptions {
  video: HTMLVideoElement;
  channelId: string;
  /** Play the HLS form first, for the subtitles only that one exposes. */
  preferHls: boolean;
  /** Re-tunes in a row; survives the re-tune itself. */
  reconnects: MutableRefObject<number>;
  /** Seconds behind live the next (re)start should begin at. */
  behindRef: MutableRefObject<number>;
  goToRef: MutableRefObject<((behind: number) => void) | null>;
  setStatus: (status: "loading" | "reconnecting" | "playing" | "error") => void;
  setStream: (stream: IptvStream) => void;
  setUsingTs: (ts: boolean) => void;
  setShifted: (shifted: boolean) => void;
  setClock: Dispatch<SetStateAction<{ behind: number; max: number }>>;
  /** Tears this player down and starts a new one on the same channel. */
  retune: () => void;
  shiftUnavailable: () => string;
}

/**
 * Plays an IPTV channel: the live stream (MPEG-TS or HLS), or the server's
 * buffer of the last half hour. See LiveTvPlayer for the choices it makes.
 * Returns the teardown.
 */
export function playIptvChannel({
  video,
  channelId,
  preferHls,
  reconnects,
  behindRef,
  goToRef,
  setStatus,
  setStream,
  setUsingTs,
  setShifted,
  setClock,
  retune,
  shiftUnavailable,
}: IptvChannelOptions): () => void {
  const abort = new AbortController();
  let hls: Hls | null = null;
  let ts: MpegtsPlayer | null = null;
  let disposed = false;
  let retrying = false;
  let everPlayed = false;
  let retryTimer: number | undefined;
  let stableTimer: number | undefined;
  let lastTime = -1;
  let lastProgress = Date.now();
  // The server's buffer: its address, and since when this stream ran.
  let shiftUrl: string | undefined;
  let shiftWindow = 0;
  let liveSince = 0;
  let pausedAt = 0;
  let lastKeepalive = 0;
  let edge: { first: number; last: number; at: number } | null = null;

  const fail = () => {
    if (!disposed) setStatus("error");
  };
  // Re-tune with a fresh stream link. The effect reruns on the new attempt,
  // which tears this player down first.
  const reconnect = () => {
    if (disposed || retrying) return;
    // Paused: nothing to repair now. Resuming plays the server's buffer.
    if (pausedAt > 0 && shiftUrl) return;
    retrying = true;
    window.clearTimeout(stableTimer);
    if (reconnects.current >= MAX_RECONNECTS) {
      fail();
      return;
    }
    const delay = backoff(reconnects.current);
    reconnects.current += 1;
    setStatus("reconnecting");
    retryTimer = window.setTimeout(() => {
      if (!disposed) retune();
    }, delay);
  };
  const playing = () => {
    if (disposed || retrying) return;
    everPlayed = true;
    lastProgress = Date.now();
    setStatus("playing");
    window.clearTimeout(stableTimer);
    stableTimer = window.setTimeout(() => {
      reconnects.current = 0;
    }, STABLE_MS);
  };
  video.addEventListener("playing", playing);
  video.addEventListener("ended", reconnect);

  /** Restarts this channel at a distance from live (0 is live). */
  const restartAt = (behind: number) => {
    if (disposed || retrying) return;
    retrying = true;
    behindRef.current = behind;
    setStatus("loading");
    setShifted(behind > 0);
    setClock((c) => ({ ...c, behind }));
    retune();
  };
  const liveEdge = () => (edge ? edge.last + (Date.now() - edge.at) / 1000 : 0);
  goToRef.current = (target) => {
    if (!shiftUrl) return;
    if (target < LIVE_EDGE_SECONDS) {
      if (behindRef.current > 0 || pausedAt > 0) restartAt(0);
      return;
    }
    if (edge && behindRef.current > 0) {
      behindRef.current = target;
      video.currentTime = Math.max(edge.first + 1, liveEdge() - target);
      void video.play().catch(() => undefined);
      return;
    }
    restartAt(Math.min(target, shiftWindow));
  };
  const onPause = () => {
    if (!retrying && everPlayed && shiftUrl && !edge) pausedAt = Date.now();
  };
  const onPlay = () => {
    if (pausedAt === 0) return;
    const pausedFor = Date.now() - pausedAt;
    pausedAt = 0;
    if (pausedFor > PAUSE_TO_SHIFT_MS) {
      restartAt(Math.min(pausedFor / 1000, shiftWindow));
    }
  };
  video.addEventListener("pause", onPause);
  video.addEventListener("play", onPlay);
  const shiftClock = window.setInterval(() => {
    if (!shiftUrl || retrying) return;
    if (edge) {
      const behind = Math.max(0, liveEdge() - video.currentTime);
      if (everPlayed) behindRef.current = Math.max(behind, 1);
      setClock({ behind, max: liveEdge() - edge.first });
      return;
    }
    if (liveSince === 0) return;
    const now = Date.now();
    const behind = pausedAt > 0 ? (now - pausedAt) / 1000 : 0;
    setClock({ behind, max: Math.min((now - liveSince) / 1000, shiftWindow) });
    if (pausedAt > 0 && now - lastKeepalive > SHIFT_KEEPALIVE_MS) {
      lastKeepalive = now;
      void fetch(shiftUrl, { signal: abort.signal }).catch(() => undefined);
    }
  }, 1_000);

  // Catches the hangs no library reports: the stream stays "open" but no
  // new frames arrive, so the clock stops.
  const watchdog = window.setInterval(() => {
    if (!everPlayed || retrying || video.paused) {
      lastProgress = Date.now();
      return;
    }
    if (video.currentTime !== lastTime) {
      lastTime = video.currentTime;
      lastProgress = Date.now();
    } else if (Date.now() - lastProgress > STALL_MS) {
      reconnect();
    }
  }, 2_000);

  const playTs = async (url: string, fallbackHls?: string) => {
    const mpegts = (await import("mpegts.js")).default;
    if (disposed) return;
    if (!mpegts.getFeatureList().mseLivePlayback) {
      if (fallbackHls) playHls(fallbackHls, undefined);
      else fail();
      return;
    }
    setUsingTs(true);
    ts = mpegts.createPlayer(
      { type: "mpegts", isLive: true, url: absolute(url) },
      {
        enableWorker: true,
        lazyLoad: false,
        liveBufferLatencyChasing: true,
        liveBufferLatencyMaxLatency: 8,
        liveBufferLatencyMinRemain: 2,
        // An endless stream would otherwise fill the source buffer until
        // the browser refuses more data.
        autoCleanupSourceBuffer: true,
        autoCleanupMaxBackwardDuration: 60,
        autoCleanupMinBackwardDuration: 30,
      },
    );
    const player = ts;
    ts.on(mpegts.Events.ERROR, () => {
      if (!everPlayed && fallbackHls && !disposed) {
        // TS never got going here: try the HLS form instead.
        player.destroy();
        if (ts === player) ts = null;
        playHls(fallbackHls, undefined);
        return;
      }
      reconnect();
    });
    // A live TS body never ends on its own; when it does, the provider
    // closed the connection.
    ts.on(mpegts.Events.LOADING_COMPLETE, reconnect);
    ts.attachMediaElement(video);
    ts.load();
    void Promise.resolve(ts.play()).catch(() => undefined);
  };

  // An arrow, not a function declaration, so `video` stays narrowed to
  // non-null; playTs only calls it after both are defined.
  const playHls = (url: string, fallbackTs: string | undefined) => {
    // The server buffers only what it plays as MPEG-TS.
    shiftUrl = undefined;
    const broken = () => {
      if (!everPlayed && fallbackTs) {
        void playTs(fallbackTs);
      } else {
        reconnect();
      }
    };
    if (Hls.isSupported()) {
      let mediaRecoveries = 0;
      let networkRecoveries = 0;
      setUsingTs(false);
      hls = new Hls({
        ...LIVE_HLS_CONFIG,
        // Never an end time: the bar shows a live stream, not a video
        // that runs out.
        liveDurationInfinity: true,
      });
      // Subtitle tracks run "hidden": the caption overlay draws them in
      // the profile's colours instead of the browser's white default.
      hls.subtitleDisplay = false;
      // A segment arriving means the network is fine again.
      hls.on(Hls.Events.FRAG_LOADED, () => {
        networkRecoveries = 0;
      });
      hls.on(Hls.Events.ERROR, (_event, data) => {
        if (!data.fatal || disposed) return;
        if (data.type === Hls.ErrorTypes.MEDIA_ERROR && mediaRecoveries < 2) {
          mediaRecoveries += 1;
          hls?.recoverMediaError();
          return;
        }
        // A hiccup after playback started: resume loading in place, so
        // the buffer refills without tearing the stream down.
        if (data.type === Hls.ErrorTypes.NETWORK_ERROR && everPlayed && networkRecoveries < 3) {
          networkRecoveries += 1;
          hls?.startLoad();
          return;
        }
        hls?.destroy();
        hls = null;
        broken();
      });
      hls.loadSource(url);
      hls.attachMedia(video);
      hls.on(Hls.Events.MANIFEST_PARSED, () => {
        void video.play().catch(() => undefined);
      });
      return;
    }
    if (video.canPlayType("application/vnd.apple.mpegurl")) {
      setUsingTs(false);
      video.src = url;
      video.addEventListener("error", broken, { once: true });
      void video.play().catch(() => undefined);
      return;
    }
    if (fallbackTs) {
      void playTs(fallbackTs);
    } else {
      fail();
    }
  };

  /** Plays the server's buffer, starting this far behind live. */
  const playShift = (url: string, behind: number) => {
    setUsingTs(false);
    hls = new Hls({
      enableWorker: true,
      lowLatencyMode: false,
      // hls.js starts this far from the end, and never jumps ahead itself.
      liveSyncDuration: behind,
      liveMaxLatencyDuration: behind + 24 * 3600,
      maxBufferLength: 30,
      backBufferLength: 60,
      manifestLoadPolicy: LIVE_HLS_CONFIG.playlistLoadPolicy,
      playlistLoadPolicy: LIVE_HLS_CONFIG.playlistLoadPolicy,
      fragLoadPolicy: LIVE_HLS_CONFIG.fragLoadPolicy,
      liveDurationInfinity: true,
    });
    const player = hls;
    let mediaRecoveries = 0;
    player.subtitleDisplay = false;
    player.on(Hls.Events.LEVEL_UPDATED, (_event, data) => {
      const first = data.details.fragments[0];
      if (first) edge = { first: first.start, last: data.details.edge, at: Date.now() };
    });
    player.on(Hls.Events.ERROR, (_event, data) => {
      if (!data.fatal || disposed || hls !== player) return;
      if (data.type === Hls.ErrorTypes.MEDIA_ERROR && mediaRecoveries < 3) {
        mediaRecoveries += 1;
        player.recoverMediaError();
        return;
      }
      if (everPlayed && video.paused) {
        player.startLoad();
        return;
      }
      // Nothing buffered (any more): carry on live.
      toast.info(shiftUnavailable());
      restartAt(0);
    });
    player.on(Hls.Events.MANIFEST_PARSED, () => {
      void video.play().catch(() => undefined);
    });
    player.loadSource(url);
    player.attachMedia(video);
  };

  fetchIptvStream(channelId, abort.signal)
    .then((tuned) => {
      if (disposed) return;
      setStream(tuned);
      const canShift = !!tuned.timeshift_url && Hls.isSupported();
      const wanted = behindRef.current;
      if (canShift && !(preferHls && tuned.hls_url)) {
        shiftUrl = tuned.timeshift_url;
        shiftWindow = Math.max(0, (tuned.timeshift_seconds ?? 0) - 15);
        liveSince = Date.now();
      }
      if (shiftUrl && wanted > 0) {
        setShifted(true);
        playShift(shiftUrl, wanted);
        return;
      }
      behindRef.current = 0;
      setShifted(false);
      // MPEG-TS first: one continuous connection to the provider, the
      // way IPTV boxes play it. HLS reloads a playlist and opens a new
      // provider connection per segment, which some panels answer by
      // ending the session. HLS stays for browsers without MSE (iPhone)
      // and providers without TS.
      if (preferHls && tuned.hls_url) {
        // Chosen from the CC menu, for the subtitles only HLS exposes.
        playHls(tuned.hls_url, tuned.ts_url);
      } else if (tuned.ts_url) {
        void playTs(tuned.ts_url, tuned.hls_url);
      } else if (tuned.hls_url) {
        playHls(tuned.hls_url, undefined);
      } else {
        fail();
      }
    })
    .catch(() => {
      if (!abort.signal.aborted) reconnect();
    });

  return () => {
    disposed = true;
    abort.abort();
    window.clearTimeout(retryTimer);
    window.clearTimeout(stableTimer);
    window.clearInterval(watchdog);
    window.clearInterval(shiftClock);
    goToRef.current = null;
    video.removeEventListener("pause", onPause);
    video.removeEventListener("play", onPlay);
    video.removeEventListener("playing", playing);
    video.removeEventListener("ended", reconnect);
    hls?.destroy();
    if (ts) {
      ts.pause();
      ts.unload();
      ts.detachMediaElement();
      ts.destroy();
    }
    // Stop the browser from holding the upstream connection open: most
    // providers allow only one or two streams at a time.
    video.removeAttribute("src");
    video.load();
  };
}
