import { useSyncExternalStore } from "react";

import { controlClient, type ControlState } from "./controlClient";

/** Which DavyFlix Control screen is open. */
export type ControlView =
  | { name: "overview" }
  /** Pick the screens the title on this device plays on. */
  | { name: "screens"; deviceId: string; back?: boolean }
  | { name: "remote"; deviceId: string };

let view: ControlView | null = null;
const listeners = new Set<() => void>();

export function openControl(next: ControlView | null) {
  view = next;
  for (const listener of listeners) listener();
}

export function useControlView(): ControlView | null {
  return useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    () => view,
    () => null,
  );
}

export function useControl(): ControlState {
  return useSyncExternalStore(controlClient.subscribe, controlClient.get, controlClient.get);
}
