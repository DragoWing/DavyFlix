import type { RemoteCommand, RemoteControls, RemoteTuning } from "./protocol";

/** What DavyFlix Control needs from the video player that is open in this tab. */
export interface LocalPlayer {
  sessionId: string;
  attemptId: string | null;
  contentId: string | undefined;
  fileId: number;
  audioTrackId?: string;
  subtitleTrackId?: string;
  subtitlesOff: boolean;
  controls: RemoteControls;
  /** A picture is there, so another screen may stop. */
  presented: () => boolean;
  /** Fetching media, playing or not. */
  loading: () => boolean;
  paused: () => boolean;
  /** Seconds in the original file. */
  position: () => number;
  play: () => void;
  pause: () => void;
  seek: (seconds: number) => void;
  /** A temporary speed that keeps this screen with its group; null ends it. */
  nudge: (rate: number | null) => void;
  tune: (tuning: RemoteTuning) => void;
  /** Leaves the player and resolves once the server has the final position. */
  stop: () => Promise<void>;
}

type Listener = () => void;

let player: LocalPlayer | null = null;
const listeners = new Set<Listener>();

export function localPlayer(): LocalPlayer | null {
  return player;
}

/** The player of this tab, or null once it is gone. */
export function setLocalPlayer(next: LocalPlayer | null) {
  if (player === next) return;
  player = next;
  localPlayerChanged();
}

/** Something another screen would want to know: a pause, a seek, a new track. */
export function localPlayerChanged() {
  for (const listener of listeners) listener();
}

export function onLocalPlayer(listener: Listener): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

// A start another screen asked for. The player's session picks it up instead
// of its own resume position and track choices.
let pendingStart: RemoteCommand | null = null;
let failStart: ((attemptId: string) => void) | null = null;

export function offerRemoteStart(command: RemoteCommand | null) {
  pendingStart = command;
}

export function onRemoteStartFailed(handler: ((attemptId: string) => void) | null) {
  failStart = handler;
}

export function remoteStartFailed(attemptId: string) {
  failStart?.(attemptId);
}

/** The remote start for this file, handed out once. */
export function takeRemoteStart(fileId: number | undefined): RemoteCommand | null {
  const start = pendingStart;
  if (!start || fileId === undefined || start.file_id !== String(fileId)) return null;
  pendingStart = null;
  return start;
}
