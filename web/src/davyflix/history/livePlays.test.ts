import { expect, it } from "vitest";

import type { AdminPlaybackHistoryItem, AdminSession } from "@/api/types";

import { mergeLivePlays } from "./livePlays";

const row = (over: Partial<AdminPlaybackHistoryItem>) =>
  ({
    session_id: "first",
    user_id: 1,
    profile_id: "p1",
    media_item_id: "film",
    play_method: "transcode",
    started_at: "2026-12-28T15:40:00Z",
    ended_at: "2026-12-28T16:05:00Z",
    completed: false,
    ...over,
  }) as AdminPlaybackHistoryItem;
const session = (over: Partial<AdminSession>) =>
  ({
    session_id: "second",
    user_id: 1,
    profile_id: "p1",
    media_item_id: "film",
    play_method: "direct",
    started_at: "2026-12-28T16:09:00Z",
    updated_at: "2026-12-28T18:40:00Z",
    position_seconds: 9964,
    file_duration: 10607,
    ...over,
  }) as AdminSession;
const all = { completed: "all" };

it("shows a play that continues after a stopped attempt once, as it plays now", () => {
  const other = row({ session_id: "other", media_item_id: "else" });
  const merged = mergeLivePlays([other, row({})], [session({})], all);
  expect(merged.map((entry) => entry.session_id)).toEqual(["second", "other"]);
  expect(merged[0]).toMatchObject({
    play_method: "direct",
    watched_seconds: 9964,
    started_at: "2026-12-28T15:40:00Z",
  });
});

it("keeps another profile's play and one from the day before apart", () => {
  const rows = [
    row({ profile_id: "p2" }),
    row({ session_id: "old", ended_at: "2026-12-27T16:05:00Z" }),
  ];
  expect(mergeLivePlays(rows, [session({})], all)).toHaveLength(3);
});

it("follows the page's filters", () => {
  const rows = [row({})];
  expect(mergeLivePlays(rows, [session({})], { completed: "false" })).toBe(rows);
  expect(mergeLivePlays(rows, [session({})], { ...all, userId: 2 })).toBe(rows);
});

it("leaves a DavyFlix Live channel out of the history", () => {
  const stopped = row({});
  const merged = mergeLivePlays([stopped], [session({ davyflix_live: true })], all);
  expect(merged).toEqual([stopped]);
});
