import { useEffect, useMemo, useRef, type RefObject } from "react";

import type { PlayerConfig } from "@/player/context/PlayerConfigContext";
import type { PlanV3 } from "@/player/protocol-v3";
import { stopSequencedSession } from "@/player/session-mutations";
import type { PlayerAudioTrack, PlayerSubtitleInfo, QualityOption } from "@/player/types";
import { PLAYBACK_SPEEDS } from "@/player/utils/playbackSpeed";
import { formatLanguageName } from "@/pages/ItemDetail/components/versionFormatUtils";
import { audioTrackLabel } from "@/lib/mediaFormat";

import { controlClient } from "./controlClient";
import { localPlayerChanged, setLocalPlayer, type LocalPlayer } from "./localPlayer";
import type { RemoteControls } from "./protocol";

const REPORT_DEBOUNCE_MS = 200;

export interface PlayerControlInput {
  /** False in a Watch Party, which has its own way to play together. */
  enabled: boolean;
  config: PlayerConfig;
  videoRef: RefObject<HTMLVideoElement | null>;
  sessionId: string;
  attemptId: string | null | undefined;
  contentId: string | undefined;
  plan: PlanV3;
  presented: boolean;
  playing: boolean;
  duration: number;
  volume: number;
  muted: boolean;
  speed: number;
  qualities: readonly QualityOption[];
  qualityId: string;
  audioTracks: readonly PlayerAudioTrack[];
  audioIndex: number;
  subtitles: readonly PlayerSubtitleInfo[];
  subtitleIndex: number | null;
  mediaTime: () => number;
  setPlayback: (action: "play" | "pause") => void;
  seek: (seconds: number) => void;
  setVolume: (volume: number) => void;
  setMuted: (muted: boolean) => void;
  setSpeed: (speed: number) => void;
  selectQuality: (id: string) => void;
  selectAudio: ((index: number, position: number) => void) | undefined;
  selectSubtitle: (index: number | null) => void;
  exit: () => Promise<void>;
}

/** iPhone and iPad only change volume with their own buttons. */
const volumeIsFixed =
  typeof navigator !== "undefined" &&
  (/iPad|iPhone|iPod/.test(navigator.userAgent) ||
    (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1));

function trackLabel(language: string | undefined, detail: string | undefined): string {
  const name = language ? formatLanguageName(language) : "";
  const rest = detail?.trim() ?? "";
  if (!name) return rest || "?";
  return !rest || rest.toLowerCase() === name.toLowerCase() ? name : `${name} · ${rest}`;
}

const short = (label: string) => Array.from(label).slice(0, 200).join("");

/**
 * DavyFlix Control: makes this tab's video player one the profile's other
 * screens can see, take over and operate.
 */
export function usePlayerControl(input: PlayerControlInput) {
  const latest = useRef(input);
  latest.current = input;

  const { duration, volume, muted, speed, qualities, qualityId } = input;
  const { audioTracks, audioIndex, subtitles, subtitleIndex } = input;
  const controls = useMemo<RemoteControls>(
    () => ({
      ...(duration > 0 && Number.isFinite(duration) ? { duration } : {}),
      ...(volumeIsFixed ? {} : { volume: Math.round(volume * 100), muted }),
      speed,
      speeds: [...PLAYBACK_SPEEDS],
      qualities: qualities.map((option) => ({
        id: option.id,
        label: short(option.label),
        selected: option.id === qualityId,
      })),
      audio: audioTracks.map((track, index) => ({
        id: String(index),
        label: short(
          trackLabel(track.languages?.[0] ?? track.language, track.title || audioTrackLabel(track)),
        ),
        selected: index === audioIndex,
      })),
      // A live translation is only in this tab.
      subtitles: subtitles
        .filter((track) => !track.live)
        .map((track) => ({
          id: String(track.index),
          label: short(trackLabel(track.language, track.label)),
          selected: track.index === subtitleIndex,
        })),
    }),
    [
      duration,
      volume,
      muted,
      speed,
      qualities,
      qualityId,
      audioTracks,
      audioIndex,
      subtitles,
      subtitleIndex,
    ],
  );
  const controlsRef = useRef(controls);
  controlsRef.current = controls;

  const { enabled, sessionId } = input;
  useEffect(() => {
    if (!enabled || !sessionId) return;
    const video = () => latest.current.videoRef.current;
    const player: LocalPlayer = {
      sessionId,
      get attemptId() {
        return latest.current.attemptId ?? null;
      },
      get contentId() {
        return latest.current.contentId;
      },
      get fileId() {
        return latest.current.plan.effective_media_file_id;
      },
      get audioTrackId() {
        return latest.current.plan.selected_tracks.audio?.id;
      },
      get subtitleTrackId() {
        const { subtitles: tracks, subtitleIndex: active } = latest.current;
        return tracks.find((track) => track.index === active)?.track_id;
      },
      get subtitlesOff() {
        return latest.current.subtitleIndex === null;
      },
      get controls() {
        return controlsRef.current;
      },
      presented: () => latest.current.presented,
      loading: () => {
        const element = video();
        return (
          !element || element.seeking || element.readyState < HTMLMediaElement.HAVE_FUTURE_DATA
        );
      },
      paused: () => video()?.paused ?? true,
      position: () => latest.current.mediaTime(),
      play: () => latest.current.setPlayback("play"),
      pause: () => latest.current.setPlayback("pause"),
      seek: (seconds) => latest.current.seek(seconds),
      nudge: (rate) => {
        const element = video();
        const wanted = rate ?? latest.current.speed;
        if (element && element.playbackRate !== wanted) element.playbackRate = wanted;
      },
      tune: (tuning) => {
        const now = latest.current;
        if (tuning.volume !== undefined) now.setVolume(tuning.volume / 100);
        if (tuning.muted !== undefined) now.setMuted(tuning.muted);
        if (tuning.speed !== undefined) now.setSpeed(tuning.speed);
        if (tuning.quality_id && tuning.quality_id !== now.qualityId)
          now.selectQuality(tuning.quality_id);
        if (tuning.audio_id && Number(tuning.audio_id) !== now.audioIndex)
          now.selectAudio?.(Number(tuning.audio_id), now.mediaTime());
        if (tuning.subtitles_off) now.selectSubtitle(null);
        else if (tuning.subtitle_id) now.selectSubtitle(Number(tuning.subtitle_id));
      },
      stop: async () => {
        const { config, exit } = latest.current;
        await exit();
        await stopSequencedSession(config, sessionId);
      },
    };
    setLocalPlayer(player);
    return () => setLocalPlayer(null);
  }, [enabled, sessionId]);

  // Tell the others at once about anything they show.
  const { playing, presented, plan, videoRef } = input;
  useEffect(() => {
    if (!enabled) return;
    const timer = window.setTimeout(localPlayerChanged, REPORT_DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
  }, [enabled, controls, playing, presented, plan]);
  useEffect(() => {
    const element = videoRef.current;
    if (!enabled || !element) return;
    element.addEventListener("seeked", localPlayerChanged);
    return () => element.removeEventListener("seeked", localPlayerChanged);
  }, [enabled, videoRef, sessionId, presented]);

  // A title taken over from another screen keeps that screen's subtitle.
  const carriedFor = useRef<string | null>(null);
  const attemptId = input.attemptId ?? null;
  useEffect(() => {
    if (!presented || !attemptId || carriedFor.current === attemptId) return;
    const start = controlClient.startedFrom(attemptId);
    if (!start) return;
    if (start.subtitles_off) {
      carriedFor.current = attemptId;
      latest.current.selectSubtitle(null);
      return;
    }
    if (!start.subtitle_track_id) return;
    const track = subtitles.find((candidate) => candidate.track_id === start.subtitle_track_id);
    if (!track) return; // It may still arrive; until then the profile's choice stands.
    carriedFor.current = attemptId;
    if (track.index !== latest.current.subtitleIndex) latest.current.selectSubtitle(track.index);
  }, [presented, attemptId, subtitles]);
}
