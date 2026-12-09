import { useEffect, useState } from "react";

import { cn } from "@/lib/utils";

import { deviceLine, dutchAgo, type UserPresence } from "./adminPresence";

/** Re-renders every 15 s so "x min geleden" and "sinds" stay current. */
function useNow(): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 15_000);
    return () => window.clearInterval(timer);
  }, []);
  return now;
}

function sinceText(since: string, now: number): string {
  const ago = dutchAgo(since, now);
  if (!ago || ago === "zojuist") return "net begonnen";
  return `sinds ${ago.replace(" geleden", "")}`;
}

export function PresenceDot({ online, className }: { online: boolean; className?: string }) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        "relative inline-flex size-2.5 shrink-0 rounded-full",
        online ? "bg-emerald-500" : "bg-muted-foreground/40",
        className,
      )}
    >
      {online && (
        <span className="absolute inset-0 animate-ping rounded-full bg-emerald-500 opacity-60 motion-reduce:hidden" />
      )}
    </span>
  );
}

/**
 * DavyFlix fork: an account's live status in Admin → Users and on the
 * dashboard: a green dot with every online device and what it shows, or
 * "Laatst gezien … geleden".
 */
export function UserPresenceCell({
  presence,
  lastActiveAt,
  compact = false,
}: {
  presence: UserPresence | undefined;
  /** The account's last_active_at, for accounts with no heartbeat since the server started. */
  lastActiveAt?: string | null;
  compact?: boolean;
}) {
  const now = useNow();
  const online = presence?.online ?? false;
  const onlineDevices = presence?.devices.filter((d) => d.online) ?? [];

  if (online) {
    const shown = compact ? onlineDevices.slice(0, 1) : onlineDevices;
    return (
      <div className="min-w-0 space-y-1">
        {shown.map((device) => (
          <div key={device.device_id} className="min-w-0">
            <div className="flex items-center gap-1.5">
              <PresenceDot online />
              <span className="text-xs font-semibold text-emerald-500">Online</span>
              <span className="text-muted-foreground truncate text-[11px]">
                {deviceLine(device)}
              </span>
            </div>
            <div className="truncate ps-4 text-xs" title={device.label}>
              {device.label || "In de app"}
              {!compact && (
                <span className="text-muted-foreground"> · {sinceText(device.since, now)}</span>
              )}
            </div>
          </div>
        ))}
        {compact && onlineDevices.length > 1 && (
          <div className="text-muted-foreground ps-4 text-[11px]">
            +{onlineDevices.length - 1} ander apparaat
          </div>
        )}
      </div>
    );
  }

  const lastSeen =
    presence?.lastSeen && (!lastActiveAt || presence.lastSeen > lastActiveAt)
      ? presence.lastSeen
      : (lastActiveAt ?? presence?.lastSeen ?? null);
  const last = presence?.devices[0];
  const ago = dutchAgo(lastSeen, now);
  return (
    <div className="min-w-0">
      <div className="flex items-center gap-1.5">
        <PresenceDot online={false} />
        <span className="text-muted-foreground text-xs">
          {ago ? `Laatst gezien ${ago}` : "Nog niet gezien"}
        </span>
      </div>
      {last && !compact && (
        <div className="text-muted-foreground truncate ps-4 text-[11px]">{deviceLine(last)}</div>
      )}
    </div>
  );
}
