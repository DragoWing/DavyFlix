import { describe, expect, it } from "vitest";
import { liveSessionPosition } from "./davyflixLiveSessions";

const received = Date.parse("2026-12-09T10:00:10Z");
const base = {
  position_seconds: 100,
  is_paused: false,
  updated_at: "2026-12-09T10:00:08Z",
  file_duration: 3000,
};

describe("liveSessionPosition", () => {
  it("runs a playing session on from its last sync", () => {
    // 2 s between the sync and receiving the row, then 5 s on the page.
    expect(liveSessionPosition(base, received, received + 5_000)).toBe(107);
  });

  it("stands still while paused", () => {
    expect(liveSessionPosition({ ...base, is_paused: true }, received, received + 5_000)).toBe(100);
  });

  it("stops at the end of the file and after the extrapolation limit", () => {
    expect(
      liveSessionPosition({ ...base, position_seconds: 2998 }, received, received + 10_000),
    ).toBe(3000);
    expect(liveSessionPosition(base, received, received + 600_000)).toBe(130);
  });

  it("ignores a server clock that runs ahead of the browser", () => {
    expect(
      liveSessionPosition({ ...base, updated_at: "2026-12-09T10:05:00Z" }, received, received),
    ).toBe(100);
  });
});
