import { describe, expect, it } from "vitest";
import type { PlayerSubtitleInfo } from "../types";
import { planDutchAiSubtitles, type DutchAiPlan } from "./davyflixAiSubtitles";

const track = (
  index: number,
  language: string,
  extra: Partial<PlayerSubtitleInfo> = {},
): PlayerSubtitleInfo => ({
  index,
  language,
  label: language,
  url: "",
  codec: "subrip",
  source: "embedded",
  ...extra,
});

describe("planDutchAiSubtitles", () => {
  const on = { translateEnabled: true, transcribeEnabled: true };
  it.each([
    [
      "selects an existing Dutch track",
      { tracks: [track(1, "eng"), track(2, "dut")], ...on },
      { kind: "existing", index: 2 },
    ],
    [
      "translates the embedded English track before an English download",
      {
        tracks: [track(1, "en", { source: "downloaded" }), track(4, "eng")],
        ...on,
      },
      { kind: "translate", sourceIndex: 4 },
    ],
    [
      "replaces an out-of-sync Dutch download with a translation of the embedded track",
      {
        tracks: [track(1, "nl", { source: "downloaded" }), track(4, "eng")],
        ...on,
        replaceExisting: true,
      },
      { kind: "translate", sourceIndex: 4 },
    ],
    [
      "ignores a forced Dutch track",
      { tracks: [track(1, "nl", { forced: true }), track(3, "en")], ...on },
      { kind: "translate", sourceIndex: 3 },
    ],
    [
      "ignores a live Dutch track",
      { tracks: [track(2, "nl", { live: true }), track(3, "en")], ...on },
      { kind: "translate", sourceIndex: 3 },
    ],
    [
      "prefers a full English track over a forced one",
      { tracks: [track(1, "en", { forced: true }), track(2, "fr"), track(3, "en")], ...on },
      { kind: "translate", sourceIndex: 3 },
    ],
    [
      "skips bitmap tracks and falls back to audio",
      { tracks: [track(1, "en", { codec: "hdmv_pgs_subtitle" })], ...on },
      { kind: "transcribe", audioIndex: 0 },
    ],
    [
      "transcribes the English audio track",
      {
        tracks: [],
        audioTracks: [
          { index: 0, language: "ger", default: true },
          { index: 1, language: "eng" },
        ],
        ...on,
      },
      { kind: "transcribe", audioIndex: 1 },
    ],
    [
      "uses audio when translation is off",
      { tracks: [track(1, "en")], translateEnabled: false, transcribeEnabled: true },
      { kind: "transcribe", audioIndex: 0 },
    ],
    [
      "reports unavailable when both features are off",
      { tracks: [track(1, "en")], translateEnabled: false, transcribeEnabled: false },
      { kind: "unavailable" },
    ],
  ] as [string, Parameters<typeof planDutchAiSubtitles>[0], DutchAiPlan][])(
    "%s",
    (_name, input, want) => {
      expect(planDutchAiSubtitles(input)).toEqual(want);
    },
  );
});
