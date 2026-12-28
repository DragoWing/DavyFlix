import type { AdminSession } from "@/api/types";
import { cn } from "@/lib/utils";

import { useHistoryText } from "./messages";

/**
 * DavyFlix: tells a real pause from a player that is gone. A player reports
 * every few seconds, also while paused, so silence means the device is off or
 * offline, though the session still shows its last state.
 */
export function SilentPlayerNote({
  session,
  className,
}: {
  session: Pick<AdminSession, "silent_seconds">;
  className?: string;
}) {
  const text = useHistoryText();
  if (session.silent_seconds == null) return null;
  return (
    <div title={text("silentHint")} className={cn("text-destructive font-medium", className)}>
      {text("silent", { minutes: Math.floor(session.silent_seconds / 60) })}
    </div>
  );
}
