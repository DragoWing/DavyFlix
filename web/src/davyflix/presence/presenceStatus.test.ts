import { describe, expect, it } from "vitest";

import { presenceFromLocation, watchingStatus } from "./presenceStatus";

describe("presence status", () => {
  it("names the page the viewer is on", () => {
    expect(presenceFromLocation("/", "", null).label).toBe("Op het startscherm");
    expect(presenceFromLocation("/item/abc", "", "American Horror Story")).toMatchObject({
      activity: "detail",
      label: "Bekijkt details van: American Horror Story",
      itemId: "abc",
    });
    expect(presenceFromLocation("/catalog", "?q=dune", "Results")).toMatchObject({
      activity: "search",
      label: 'Zoekt naar: "dune"',
    });
    expect(presenceFromLocation("/library/3", "", "Series").label).toBe("Bladert door Series");
    expect(presenceFromLocation("/live-tv", "", null).label).toBe("Bladert door Live TV-gids");
  });

  it("shows the episode while a player is open", () => {
    expect(watchingStatus({ title: "American Horror Story", season: 1, episode: 3 }).label).toBe(
      "Kijkt nu: American Horror Story S01E03",
    );
    expect(watchingStatus({ title: "NPO 1", live: true })).toMatchObject({
      activity: "live_tv",
      label: "Kijkt nu live: NPO 1",
    });
  });
});
