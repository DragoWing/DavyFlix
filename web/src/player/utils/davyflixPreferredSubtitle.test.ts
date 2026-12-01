import { describe, expect, it } from "vitest";
import type { SubtitleResult } from "@/api/types";
import type { PlayerSubtitleInfo } from "../types";
import { hasFullTrackIn, pickBestSubtitleResult } from "../components/davyflixAutoSubtitles";
import { preferredSubtitleUpgrade, subtitleLanguageCode } from "./davyflixPreferredSubtitle";

function track(
  index: number,
  language: string,
  extra: Partial<PlayerSubtitleInfo> = {},
): PlayerSubtitleInfo {
  return { index, language, label: language, url: `/s/${index}`, ...extra } as PlayerSubtitleInfo;
}

const base = {
  preferredLanguage: "nl",
  mode: "always",
  audioLanguage: "en",
  viewerChose: false,
};

describe("subtitleLanguageCode", () => {
  it.each([
    ["nl", "nl"],
    ["dut", "nl"],
    ["nld", "nl"],
    ["Dutch", "nl"],
    ["Nederlands", "nl"],
    ["nl-BE", "nl"],
    ["en", "en"],
    ["und", ""],
    ["", ""],
  ])("%s → %s", (input, want) => {
    expect(subtitleLanguageCode(input)).toBe(want);
  });
});

describe("preferredSubtitleUpgrade", () => {
  it("switches to a Dutch track that arrives after an English auto pick", () => {
    const tracks = [
      track(0, "en", { source: "embedded" }),
      track(5, "Dutch", { source: "external" }),
    ];
    expect(preferredSubtitleUpgrade({ ...base, tracks, activeIndex: 0 })).toBe(5);
  });

  it("selects a Dutch track when nothing was on", () => {
    const tracks = [track(0, "en"), track(3, "dut", { source: "downloaded" })];
    expect(preferredSubtitleUpgrade({ ...base, tracks, activeIndex: null })).toBe(3);
  });

  it("keeps an active full Dutch track", () => {
    const tracks = [track(1, "nl", { source: "embedded" }), track(2, "nl", { source: "external" })];
    expect(preferredSubtitleUpgrade({ ...base, tracks, activeIndex: 1 })).toBeNull();
  });

  it("leaves a track the viewer chose", () => {
    const tracks = [track(0, "en"), track(5, "nl")];
    expect(
      preferredSubtitleUpgrade({ ...base, tracks, activeIndex: 0, viewerChose: true }),
    ).toBeNull();
  });

  it("skips forced tracks and respects Off", () => {
    const tracks = [track(0, "en"), track(5, "nl", { forced: true })];
    expect(preferredSubtitleUpgrade({ ...base, tracks, activeIndex: 0 })).toBeNull();
    expect(
      preferredSubtitleUpgrade({
        ...base,
        tracks: [track(5, "nl")],
        activeIndex: null,
        mode: "off",
      }),
    ).toBeNull();
  });

  it("needs no subtitles in Auto when the audio is already Dutch", () => {
    const tracks = [track(5, "nl")];
    expect(
      preferredSubtitleUpgrade({
        ...base,
        tracks,
        activeIndex: null,
        mode: "auto",
        audioLanguage: "nld",
      }),
    ).toBeNull();
  });
});

function result(id: string, extra: Partial<SubtitleResult> = {}): SubtitleResult {
  return {
    id,
    provider: "opensubtitles",
    language: "nl",
    release_name: id,
    format: "srt",
    score: 0,
    downloads: 0,
    hearing_impaired: false,
    ...extra,
  };
}

describe("pickBestSubtitleResult", () => {
  it("prefers the release match, then downloads, and skips other languages", () => {
    const results = [
      result("popular", { downloads: 9000 }),
      result("match", { score: 90, downloads: 10 }),
      result("english", { language: "en", score: 100 }),
    ];
    expect(pickBestSubtitleResult(results, "nl")?.id).toBe("match");
    expect(
      pickBestSubtitleResult(results.slice(0, 1).concat(result("few", { downloads: 3 })), "nl")?.id,
    ).toBe("popular");
  });

  it("puts hearing-impaired tracks last and returns null without a match", () => {
    const results = [result("sdh", { hearing_impaired: true, score: 99 }), result("plain")];
    expect(pickBestSubtitleResult(results, "nl")?.id).toBe("plain");
    expect(pickBestSubtitleResult([result("x", { language: "en" })], "nl")).toBeNull();
  });
});

describe("hasFullTrackIn", () => {
  it("ignores forced tracks", () => {
    expect(hasFullTrackIn([track(1, "nl", { forced: true })], "nl")).toBe(false);
    expect(hasFullTrackIn([track(1, "Nederlands")], "nl")).toBe(true);
  });
});
