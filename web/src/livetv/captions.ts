import { useEffect, useState, type RefObject } from "react";

/**
 * DavyFlix fork: subtitle logic for the Live TV player (components are in
 * LiveTvCaptions.tsx).
 *
 * - Embedded tracks: every subtitle or caption TextTrack the media element
 *   exposes. hls.js turns CEA-608/708 captions and WebVTT subtitle renditions
 *   into TextTracks; Safari does the same natively. The MPEG-TS path
 *   (mpegts.js) exposes none, which the menu explains.
 * - Live Captions: speech to text on the stream's own audio with the Web
 *   Speech API, where the browser accepts an audio track (current Chrome and
 *   Edge). Other browsers say it is unavailable rather than falling back to
 *   the microphone.
 *
 * The browser never paints the cues itself (tracks run "hidden"): the
 * overlay draws them with the profile's subtitle appearance
 * (playback.subtitle_appearance), the same colour and size the regular
 * player uses.
 */

export type CaptionChoice = { kind: "off" } | { kind: "track"; key: string } | { kind: "live" };

export interface CaptionTrack {
  key: string;
  label: string;
}

const CHOICE_STORAGE_KEY = "davyflix.livetv.captions";
const LANGUAGE_STORAGE_KEY = "davyflix.livetv.liveCaptionsLang";

export const LIVE_CAPTION_LANGUAGES = [
  "nl-NL",
  "en-US",
  "en-GB",
  "de-DE",
  "fr-FR",
  "es-ES",
  "it-IT",
  "pt-PT",
  "tr-TR",
  "pl-PL",
] as const;

/** The label useSubtitleTracks gives the track it fills for a library channel. */
const SIDECAR_TRACK_LABEL = "Vio";

function isCaptionTrack(track: TextTrack): boolean {
  if (track.label === SIDECAR_TRACK_LABEL) return false;
  return track.kind === "subtitles" || track.kind === "captions";
}

function trackKey(track: TextTrack): string {
  return `${track.language}|${track.label}`;
}

export function readCaptionChoice(): CaptionChoice {
  try {
    const raw = window.localStorage.getItem(CHOICE_STORAGE_KEY) ?? "off";
    if (raw === "live") return { kind: "live" };
    if (raw.startsWith("track:")) return { kind: "track", key: raw.slice(6) };
  } catch {
    // Storage refused: start with captions off.
  }
  return { kind: "off" };
}

export function storeCaptionChoice(choice: CaptionChoice) {
  const raw = choice.kind === "track" ? `track:${choice.key}` : choice.kind;
  try {
    window.localStorage.setItem(CHOICE_STORAGE_KEY, raw);
  } catch {
    // Not kept in a private window; the choice still applies now.
  }
}

export function readLiveCaptionLanguage(uiLanguage: string): string {
  try {
    const stored = window.localStorage.getItem(LANGUAGE_STORAGE_KEY);
    if (stored) return stored;
  } catch {
    // Fall through to the interface language.
  }
  return uiLanguage.toLowerCase().startsWith("nl") ? "nl-NL" : "en-US";
}

export function storeLiveCaptionLanguage(lang: string) {
  try {
    window.localStorage.setItem(LANGUAGE_STORAGE_KEY, lang);
  } catch {
    // Not kept; still used now.
  }
}

/** Caption and subtitle tracks of the media element, kept current. */
export function useCaptionTracks(videoRef: RefObject<HTMLVideoElement | null>, resetKey: unknown) {
  const [tracks, setTracks] = useState<CaptionTrack[]>([]);
  useEffect(() => {
    const video = videoRef.current;
    if (!video) return;
    const list = video.textTracks;
    const read = () => {
      const seen = new Set<string>();
      const out: CaptionTrack[] = [];
      for (const track of Array.from(list)) {
        if (!isCaptionTrack(track)) continue;
        const key = trackKey(track);
        if (seen.has(key)) continue;
        seen.add(key);
        out.push({ key, label: track.label || track.language || `CC${String(out.length + 1)}` });
      }
      setTracks((prev) =>
        prev.length === out.length && prev.every((t, i) => t.key === out[i]?.key) ? prev : out,
      );
    };
    read();
    list.addEventListener("addtrack", read);
    list.addEventListener("removetrack", read);
    return () => {
      list.removeEventListener("addtrack", read);
      list.removeEventListener("removetrack", read);
    };
  }, [videoRef, resetKey]);
  return tracks;
}

function cueText(cue: TextTrackCue): string {
  const raw = (cue as VTTCue).text ?? "";
  // VTT voice/class/style tags; the overlay applies the profile's own style.
  return raw.replace(/<[^>]*>/g, "").trim();
}

/**
 * Runs the chosen track "hidden" (cues fire, nothing painted) and every other
 * caption track disabled, and returns the text of the cues showing now.
 */
export function useActiveCueText(
  videoRef: RefObject<HTMLVideoElement | null>,
  choice: CaptionChoice,
  tracks: CaptionTrack[],
): string {
  const [cue, setCue] = useState({ key: "", text: "" });
  const selectedKey = choice.kind === "track" ? choice.key : null;
  useEffect(() => {
    const video = videoRef.current;
    if (!video) return;
    let selected: TextTrack | null = null;
    for (const track of Array.from(video.textTracks)) {
      if (!isCaptionTrack(track)) continue;
      if (!selected && selectedKey !== null && trackKey(track) === selectedKey) {
        selected = track;
        if (track.mode !== "hidden") track.mode = "hidden";
      } else if (track.mode !== "disabled") {
        track.mode = "disabled";
      }
    }
    if (!selected || selectedKey === null) return;
    const track = selected;
    const key = selectedKey;
    const update = () => {
      const lines: string[] = [];
      for (const active of Array.from(track.activeCues ?? [])) {
        const line = cueText(active);
        if (line) lines.push(line);
      }
      setCue({ key, text: lines.join("\n") });
    };
    track.addEventListener("cuechange", update);
    return () => track.removeEventListener("cuechange", update);
  }, [videoRef, selectedKey, tracks]);
  return selectedKey !== null && cue.key === selectedKey ? cue.text : "";
}

// --- Live Captions (Web Speech API on the stream's audio) -------------------

interface SpeechAlternative {
  transcript: string;
}
interface SpeechResult {
  readonly isFinal: boolean;
  readonly length: number;
  [index: number]: SpeechAlternative;
}
interface SpeechResultEvent extends Event {
  readonly resultIndex: number;
  readonly results: { readonly length: number; [index: number]: SpeechResult };
}
interface SpeechErrorEvent extends Event {
  readonly error: string;
}
interface SpeechRecognizer extends EventTarget {
  lang: string;
  continuous: boolean;
  interimResults: boolean;
  onresult: ((event: SpeechResultEvent) => void) | null;
  onerror: ((event: SpeechErrorEvent) => void) | null;
  onend: (() => void) | null;
  start(track?: MediaStreamTrack): void;
  abort(): void;
}
interface SpeechRecognizerClass {
  new (): SpeechRecognizer;
  available?: unknown;
}

function speechRecognizerClass(): SpeechRecognizerClass | null {
  const w = window as unknown as {
    SpeechRecognition?: SpeechRecognizerClass;
    webkitSpeechRecognition?: SpeechRecognizerClass;
  };
  return w.SpeechRecognition ?? w.webkitSpeechRecognition ?? null;
}

type CapturableVideo = HTMLVideoElement & { captureStream?: () => MediaStream };

/**
 * Whether this browser can caption the stream's own audio. Recognising a
 * MediaStreamTrack arrived in the same Web Speech API revision as the static
 * SpeechRecognition.available(); an older implementation would ignore the
 * track and listen to the microphone instead, so it counts as unsupported.
 */
export function liveCaptionsSupported(): boolean {
  if (typeof window === "undefined") return false;
  const Recognizer = speechRecognizerClass();
  return (
    !!Recognizer &&
    typeof Recognizer.available === "function" &&
    typeof (HTMLMediaElement.prototype as CapturableVideo).captureStream === "function"
  );
}

export type LiveCaptionState = "off" | "starting" | "listening" | "unsupported" | "error";

/** Characters of finished speech kept on screen. */
const LIVE_TAIL_CHARS = 110;
/** Finished speech clears after this long without new words. */
const LIVE_CLEAR_MS = 6_000;

export function useLiveCaptions(
  videoRef: RefObject<HTMLVideoElement | null>,
  enabled: boolean,
  lang: string,
  resetKey: unknown,
): { state: LiveCaptionState; text: string } {
  const runKey = `${String(enabled)}|${lang}|${String(resetKey)}`;
  const [run, setRun] = useState<{ key: string; state: LiveCaptionState; text: string }>({
    key: "",
    state: "starting",
    text: "",
  });
  const supported = liveCaptionsSupported();

  useEffect(() => {
    const video = videoRef.current as CapturableVideo | null;
    const Recognizer = speechRecognizerClass();
    if (!enabled || !video || !supported || !Recognizer || !video.captureStream) return;
    const key = runKey;
    const setState = (next: LiveCaptionState | ((s: LiveCaptionState) => LiveCaptionState)) =>
      setRun((r) => {
        const base = r.key === key ? r : { key, state: "starting" as LiveCaptionState, text: "" };
        return { ...base, state: typeof next === "function" ? next(base.state) : next };
      });
    const setText = (text: string) =>
      setRun((r) => (r.key === key ? { ...r, text } : { key, state: "listening", text }));
    let disposed = false;
    let recognizer: SpeechRecognizer | null = null;
    let restartTimer: number | undefined;
    let clearTimer: number | undefined;
    let finished = "";
    let restarts = 0;
    let stream: MediaStream | null = null;

    const show = (interim: string) => {
      const tail = finished.length > LIVE_TAIL_CHARS ? finished.slice(-LIVE_TAIL_CHARS) : finished;
      const clipped = tail.length < finished.length ? `…${tail.replace(/^\S*\s/, "")}` : tail;
      setText(`${clipped} ${interim}`.trim());
      window.clearTimeout(clearTimer);
      clearTimer = window.setTimeout(() => {
        finished = "";
        setText("");
      }, LIVE_CLEAR_MS);
    };

    const start = () => {
      if (disposed) return;
      const track = stream?.getAudioTracks().find((t) => t.readyState === "live");
      if (!track) {
        // No audio yet (still tuning): try again shortly.
        restartTimer = window.setTimeout(start, 1_000);
        return;
      }
      const rec = new Recognizer();
      recognizer = rec;
      rec.lang = lang;
      rec.continuous = true;
      rec.interimResults = true;
      rec.onresult = (event) => {
        let interim = "";
        for (let i = event.resultIndex; i < event.results.length; i++) {
          const result = event.results[i];
          if (!result) continue;
          const words = result[0]?.transcript ?? "";
          if (result.isFinal) finished = `${finished} ${words}`.trim();
          else interim += words;
        }
        restarts = 0;
        setState("listening");
        show(interim);
      };
      rec.onerror = (event) => {
        if (event.error === "no-speech" || event.error === "aborted") return;
        if (
          event.error === "not-allowed" ||
          event.error === "service-not-allowed" ||
          event.error === "language-not-supported" ||
          event.error === "audio-capture"
        ) {
          disposed = true;
          setState("error");
        }
      };
      rec.onend = () => {
        if (disposed) return;
        // Recognition ends after a pause or a network hiccup; keep going,
        // backing off when it keeps ending straight away.
        restarts += 1;
        if (restarts > 8) {
          setState("error");
          return;
        }
        restartTimer = window.setTimeout(start, Math.min(250 * restarts, 3_000));
      };
      try {
        rec.start(track);
        setState((s) => (s === "starting" ? "listening" : s));
      } catch {
        setState("error");
      }
    };

    try {
      stream = video.captureStream();
    } catch {
      stream = null;
    }
    // Deferred so no state changes while the effect itself runs.
    restartTimer = window.setTimeout(stream ? start : () => setState("error"), 0);

    return () => {
      disposed = true;
      window.clearTimeout(restartTimer);
      window.clearTimeout(clearTimer);
      if (recognizer) {
        recognizer.onend = null;
        recognizer.onresult = null;
        recognizer.onerror = null;
        try {
          recognizer.abort();
        } catch {
          // Already stopped.
        }
      }
      // Stop only the capture's copies; the element keeps playing.
      stream?.getTracks().forEach((t) => t.stop());
    };
  }, [videoRef, enabled, lang, resetKey, runKey, supported]);

  if (!enabled) return { state: "off", text: "" };
  if (!supported) return { state: "unsupported", text: "" };
  return run.key === runKey
    ? { state: run.state, text: run.text }
    : { state: "starting", text: "" };
}
