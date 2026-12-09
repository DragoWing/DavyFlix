import { useQuery } from "@tanstack/react-query";

import { v2, type V2Result } from "@/api/v2/request";
import { useAuth } from "@/hooks/useAuth";

/** DavyFlix fork: who is online and what they do, per device (Admin). */
export type AdminPresenceList = V2Result<"GET /api/v2/admin/davyflix/presence">;
export type AdminPresenceEntry = AdminPresenceList["items"][number];

/** Admin texts (Dutch, like the statuses the clients send). */
export const PRESENCE_TEXT = {
  online: "Online",
  column: "Online",
  now: "Nu",
  onlineCount: (count: number) => `${count} online`,
};

/** Refetched this often while an admin page shows it, so it reads live. */
export const ADMIN_PRESENCE_REFRESH_MS = 5_000;

export interface UserPresence {
  online: boolean;
  /** Online devices first, then the rest, most recently seen first. */
  devices: AdminPresenceEntry[];
  lastSeen: string | null;
}

export function useAdminPresence() {
  const { user } = useAuth();
  return useQuery({
    queryKey: ["davyflix", "admin-presence", user?.id ?? 0],
    queryFn: ({ signal }) => v2("GET /api/v2/admin/davyflix/presence", { signal }),
    enabled: Boolean(user),
    refetchInterval: ADMIN_PRESENCE_REFRESH_MS,
    refetchIntervalInBackground: false,
    staleTime: ADMIN_PRESENCE_REFRESH_MS,
    retry: 1,
  });
}

/** Groups the device list by account. */
export function presenceByUser(list: AdminPresenceList | undefined): Map<number, UserPresence> {
  const out = new Map<number, UserPresence>();
  for (const entry of list?.items ?? []) {
    const id = Number(entry.user_id);
    const current = out.get(id) ?? { online: false, devices: [], lastSeen: null };
    current.devices.push(entry);
    current.online ||= entry.online;
    if (!current.lastSeen || entry.last_seen > current.lastSeen) current.lastSeen = entry.last_seen;
    out.set(id, current);
  }
  for (const presence of out.values()) {
    presence.devices.sort((a, b) =>
      a.online !== b.online ? (a.online ? -1 : 1) : b.last_seen.localeCompare(a.last_seen),
    );
  }
  return out;
}

/** "zojuist", "3 min geleden", "2 uur geleden", "4 dagen geleden". */
export function dutchAgo(iso: string | null | undefined, now = Date.now()): string | null {
  if (!iso) return null;
  const at = Date.parse(iso);
  if (Number.isNaN(at)) return null;
  const seconds = Math.max(0, Math.floor((now - at) / 1000));
  if (seconds < 60) return "zojuist";
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes} min geleden`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours} uur geleden`;
  const days = Math.floor(hours / 24);
  if (days < 31) return days === 1 ? "1 dag geleden" : `${days} dagen geleden`;
  const months = Math.floor(days / 30);
  return months <= 1 ? "1 maand geleden" : `${months} maanden geleden`;
}

/** "DavyFlix Android TV · SHIELD · Davy". */
export function deviceLine(entry: AdminPresenceEntry): string {
  const parts = [entry.client || entry.device_platform || "Onbekende app"];
  if (entry.device_name && entry.device_name !== entry.client) parts.push(entry.device_name);
  if (entry.profile_name) parts.push(entry.profile_name);
  return parts.join(" · ");
}
