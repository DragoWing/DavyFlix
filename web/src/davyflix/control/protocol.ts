import type { components } from "@/api/v2/schema";

/**
 * DavyFlix Control: the shapes of `/api/v2/playback/remote/*` and the small
 * decisions both the connection and the screens make about them. The protocol
 * is described in docs/playback-api.md (Remote devices).
 */
type Schemas = components["schemas"];
export type RemoteSnapshot = Schemas["RemoteSnapshot"];
export type RemoteDevice = Schemas["RemoteDevice"];
export type RemoteGroup = Schemas["RemoteGroup"];
export type RemoteCommand = Schemas["RemoteCommand"];
export type RemoteOperation = Schemas["RemoteOperation"];
export type RemoteOperationRequest = Schemas["RemoteOperationRequest"];
export type RemoteResponse = Schemas["RemoteResponseRequest"];
export type RemoteControls = Schemas["RemoteControls"];
export type RemoteTuning = Schemas["RemoteTuning"];

export const REMOTE_FEATURES = [
  "remote_devices_v1",
  "playback_move_v1",
  "playback_group_v1",
] as const;

export function isTv(device: Pick<RemoteDevice, "platform">): boolean {
  return (
    device.platform === "android_tv" || device.platform === "tvos" || device.platform === "roku"
  );
}

export function isPlaying(
  device: RemoteDevice | undefined,
): device is RemoteDevice & { session_id: string } {
  return Boolean(device?.session_id);
}

/** Every screen that plays with this one, itself included and the leader first. */
export function playsTogether(devices: readonly RemoteDevice[], device: RemoteDevice) {
  if (!device.group_id) return [device];
  return devices
    .filter((other) => other.group_id === device.group_id && isPlaying(other))
    .sort((a, b) => Number(b.leader) - Number(a.leader));
}

/** One entry per thing that plays: a group counts once, by its leader. */
export function playingNow(devices: readonly RemoteDevice[]): RemoteDevice[] {
  const seen = new Set<string>();
  return devices.filter((device) => {
    if (!isPlaying(device)) return false;
    if (!device.group_id) return true;
    if (seen.has(device.group_id)) return false;
    const [first] = playsTogether(devices, device);
    if (first && first.id !== device.id) return false;
    seen.add(device.group_id);
    return true;
  });
}

/**
 * The step that makes `chosen` the screens a title plays on. Screens are added
 * before others leave, so playback never stops in between. Moving to one TV is
 * a real move: this screen stops only once the TV has taken over.
 */
export function planRooms(
  source: RemoteDevice,
  playing: readonly string[],
  chosen: readonly string[],
): Pick<RemoteOperationRequest, "action" | "target_ids">[] {
  const add = chosen.filter((id) => !playing.includes(id));
  const remove = playing.filter((id) => !chosen.includes(id));
  if (chosen.length === 0) return [{ action: "stop_all" }];
  if (add.length === 1 && remove.length === 1 && playing.length === 1 && remove[0] === source.id)
    return [{ action: "move", target_ids: add }];
  const steps: Pick<RemoteOperationRequest, "action" | "target_ids">[] = [];
  if (add.length > 0) steps.push({ action: "add", target_ids: add });
  if (remove.length > 0) steps.push({ action: "remove", target_ids: remove });
  return steps;
}

/** Where a device is now, from its position when the snapshot was made. */
export function livePosition(device: RemoteDevice, serverMs: number, nowServerMs: number): number {
  const position = device.paused
    ? device.position
    : device.position + Math.max(0, nowServerMs - serverMs) / 1000;
  const duration = device.controls?.duration;
  return duration ? Math.min(duration, position) : position;
}

export type Drift = { kind: "none" } | { kind: "rate"; rate: number } | { kind: "seek" };

/**
 * How a follower gets back to its leader. Under 60 ms nobody hears it, up to
 * two seconds a slightly different speed closes the gap, and beyond that only
 * a seek does.
 */
export function correctDrift(behindSeconds: number): Drift {
  const off = Math.abs(behindSeconds);
  if (off < 0.06) return { kind: "none" };
  if (off > 2) return { kind: "seek" };
  const step = Math.min(0.06, Math.max(0.02, off / 10));
  return { kind: "rate", rate: 1 + Math.sign(behindSeconds) * step };
}
