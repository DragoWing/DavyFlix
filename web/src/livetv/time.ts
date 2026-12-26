import { useEffect, useState } from "react";

import { formatLocale } from "@/lib/appLocale";

import type { IptvChannel, IptvProgramme } from "./api";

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

/** The current time, refreshed every intervalMs while mounted. */
export function useNow(intervalMs: number): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), intervalMs);
    return () => window.clearInterval(id);
  }, [intervalMs]);
  return now;
}

/** Share of a programme that has aired at nowMs, from 0 to 1. */
export function programmeProgress(p: IptvProgramme, nowMs: number): number {
  const start = Date.parse(p.start);
  const end = Date.parse(p.end);
  if (end <= start) return 0;
  return Math.min(1, Math.max(0, (nowMs - start) / (end - start)));
}

/**
 * Now and next as of nowMs: the list's "now" may have ended since it loaded,
 * in which case "next" is on now.
 */
export function currentProgrammes(
  channel: Pick<IptvChannel, "now" | "next">,
  nowMs: number,
): { now: IptvProgramme | null; next: IptvProgramme | null } {
  const cur = channel.now ?? null;
  const following = channel.next ?? null;
  if (cur && Date.parse(cur.end) > nowMs) return { now: cur, next: following };
  if (following && Date.parse(following.start) <= nowMs && nowMs < Date.parse(following.end)) {
    return { now: following, next: null };
  }
  return { now: null, next: following && Date.parse(following.start) > nowMs ? following : null };
}

/** Whole minutes left of a programme at nowMs. */
export function minutesLeft(p: IptvProgramme, nowMs: number): number {
  return Math.max(0, Math.ceil((Date.parse(p.end) - nowMs) / 60_000));
}

/** One step of the rewind and forward buttons. */
export const SHIFT_STEP_SECONDS = 30;

/** "-12:05" for a picture that runs behind the channel. */
export function formatBehind(seconds: number): string {
  const total = Math.max(0, Math.round(seconds));
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = String(total % 60).padStart(2, "0");
  return h > 0 ? `-${h}:${String(m).padStart(2, "0")}:${s}` : `-${m}:${s}`;
}
