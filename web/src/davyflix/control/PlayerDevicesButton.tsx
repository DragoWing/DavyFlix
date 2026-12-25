import { MonitorSmartphone } from "lucide-react";

import { openControl, useControl } from "./controlUi";
import { useControlText } from "./messages";

/** The Apparaten button in the video player's top corner. */
export function PlayerDevicesButton({
  visible,
  disabled,
}: {
  visible: boolean;
  disabled: boolean;
}) {
  const { available, snapshot } = useControl();
  const text = useControlText();
  if (!available || !snapshot) return null;
  return (
    <button
      type="button"
      disabled={disabled}
      onClick={(event) => {
        event.stopPropagation();
        openControl({ name: "screens", deviceId: snapshot.self_id });
      }}
      className={`absolute top-[max(1rem,env(safe-area-inset-top))] right-[max(1rem,env(safe-area-inset-right))] z-50 flex h-11 items-center gap-2 rounded-full bg-black/60 px-4 text-sm text-white transition-opacity duration-300 hover:bg-black/80 ${
        visible ? "opacity-100" : "pointer-events-none opacity-0"
      }`}
    >
      <MonitorSmartphone className="h-5 w-5" aria-hidden="true" />
      {text("devices")}
    </button>
  );
}
