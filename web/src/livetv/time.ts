import { useEffect, useState } from "react";

import { formatLocale } from "@/lib/appLocale";

/** "20:30" in the interface's format locale and the viewer's time zone. */
export function formatTime(iso: string): string {
  return new Date(iso).toLocaleTimeString(formatLocale(), { hour: "2-digit", minute: "2-digit" });
}

/** "29 nov. 2026" for subscription dates. */
export function formatDate(iso: string): string {
  return new Date(iso).toLocaleDateString(formatLocale(), {
    day: "numeric",
    month: "short",
    year: "numeric",
  });
}

/** How far a programme has progressed, 0–1. */
export function progressOf(start: string, end: string, now: number): number {
  const a = Date.parse(start);
  const b = Date.parse(end);
  if (!(b > a)) return 0;
  return Math.min(1, Math.max(0, (now - a) / (b - a)));
}

/** The current time, refreshed every intervalMs while mounted. */
export function useNow(intervalMs: number): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), intervalMs);
    return () => window.clearInterval(id);
  }, [intervalMs]);
  return now;
}
