import { useCallback, useState } from "react";
import { toast } from "sonner";

import { V2ProblemError } from "@/api/v2/request";

import { controlClient } from "./controlClient";
import { openControl } from "./controlUi";
import { useControlText, type ControlText, type ControlTextKey } from "./messages";
import {
  planRooms,
  playsTogether,
  type RemoteDevice,
  type RemoteOperation,
  type RemoteOperationRequest,
} from "./protocol";

function problemText(text: ControlText, operation: RemoteOperation | undefined): string {
  const key = `reason.${operation?.reason ?? ""}` as ControlTextKey;
  const reason = text(key);
  const names = operation?.skipped ?? [];
  return [reason, names.length > 0 ? text("skipped", { names: names.join(", ") }) : ""]
    .filter(Boolean)
    .join(" ");
}

/** Everything the DavyFlix Control screens can ask of other devices. */
export function useControlActions() {
  const text = useControlText();
  const [busy, setBusy] = useState(false);

  /** Runs one request. False, with a message on screen, when it did not work. */
  const ask = useCallback(
    async (request: Omit<RemoteOperationRequest, "id">, wait = false): Promise<boolean> => {
      try {
        let operation = await controlClient.operate(request);
        if (wait && operation) operation = (await controlClient.settled(operation.id)) ?? operation;
        if (operation?.status === "failed") {
          toast.error(problemText(text, operation) || text("failed"));
          return false;
        }
        if (operation?.skipped?.length) toast.info(problemText(text, operation));
        return true;
      } catch (error) {
        const conflict = error instanceof V2ProblemError && [404, 409].includes(error.status);
        toast.error(text(conflict ? "conflict" : "failed"));
        controlClient.poke();
        return false;
      }
    },
    [text],
  );

  /** Asks a playing device, naming the session the viewer is looking at. */
  const control = useCallback(
    (
      device: RemoteDevice,
      request: Omit<RemoteOperationRequest, "id" | "source_id" | "session_id">,
      wait = false,
    ) => ask({ ...request, source_id: device.id, session_id: device.session_id }, wait),
    [ask],
  );

  /** Makes exactly these devices play what `source` plays. */
  const playOn = useCallback(
    async (source: RemoteDevice, chosen: string[]) => {
      setBusy(true);
      try {
        const devices = controlClient.get().snapshot?.devices ?? [];
        const playing = playsTogether(devices, source).map((device) => device.id);
        for (const step of planRooms(source, playing, chosen)) {
          // A screen that left takes its session along, so each step names a
          // screen that still plays.
          const now = controlClient.get().snapshot?.devices ?? [];
          const from =
            now.find((device) => device.id === source.id && device.session_id) ??
            now.find((device) => chosen.includes(device.id) && device.session_id) ??
            source;
          if (!(await control(from, step, true))) return;
        }
        const self = controlClient.get().snapshot?.self_id;
        const next = chosen.find((id) => id !== self);
        openControl(
          next && (!self || !chosen.includes(self)) ? { name: "remote", deviceId: next } : null,
        );
      } finally {
        setBusy(false);
      }
    },
    [control],
  );

  return { ask, control, playOn, busy, text };
}
