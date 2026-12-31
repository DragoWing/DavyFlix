import type { AdminSession } from "@/api/types";
import { cn } from "@/lib/utils";

import { useHistoryText } from "./messages";

/** DavyFlix: tells a title that is on a Live channel from one the viewer picked. */
export function LiveChannelPill({
  session,
  className,
}: {
  session: Pick<AdminSession, "davyflix_live">;
  className?: string;
}) {
  const text = useHistoryText();
  if (!session.davyflix_live) return null;
  return (
    <span
      title={text("liveHint")}
      className={cn(
        "border-destructive/30 bg-destructive/10 text-destructive inline-flex shrink-0 rounded border px-1.5 py-0.5 text-[0.625rem] leading-none font-semibold",
        className,
      )}
    >
      {text("live")}
    </span>
  );
}
