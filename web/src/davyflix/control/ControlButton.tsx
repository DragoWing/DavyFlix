import { MonitorSmartphone } from "lucide-react";

import { openControl, useControl } from "./controlUi";
import { useControlText } from "./messages";
import { isPlaying } from "./protocol";

function usePlayingElsewhere(): boolean {
  const { snapshot } = useControl();
  return Boolean(snapshot?.devices.some((d) => isPlaying(d) && d.id !== snapshot.self_id));
}

const dot = "bg-primary absolute h-2 w-2 rounded-full";

/** DavyFlix Control in the phone and tablet header. */
export function ControlHeaderButton() {
  const { available } = useControl();
  const text = useControlText();
  const active = usePlayingElsewhere();
  if (!available) return null;
  return (
    <button
      type="button"
      onClick={() => openControl({ name: "overview" })}
      aria-label={text("title")}
      title={text("title")}
      className="text-muted-foreground hover:text-foreground hover:bg-accent/60 relative flex h-10 w-10 items-center justify-center rounded-xl transition-all active:scale-[0.98]"
    >
      <MonitorSmartphone className="h-5 w-5" />
      {active && <span aria-hidden="true" className={`${dot} end-1.5 top-1.5`} />}
    </button>
  );
}

/** DavyFlix Control as the sidebar row under Search. */
export function ControlSidebarRow({
  className,
  showLabels,
  onNavigate,
}: {
  className: string;
  showLabels: boolean;
  onNavigate?: () => void;
}) {
  const { available } = useControl();
  const text = useControlText();
  const active = usePlayingElsewhere();
  if (!available) return null;
  return (
    <li>
      <button
        type="button"
        onClick={() => {
          onNavigate?.();
          openControl({ name: "overview" });
        }}
        className={`${className} w-full text-start`}
      >
        <span className="relative shrink-0">
          <MonitorSmartphone className="h-[18px] w-[18px]" />
          {active && <span aria-hidden="true" className={`${dot} -end-1 -top-1`} />}
        </span>
        <span
          className={`sidebar-fade max-w-[180px] truncate ${showLabels ? "opacity-100" : "opacity-0"}`}
        >
          {text("title")}
        </span>
      </button>
    </li>
  );
}
