import { describe, expect, it } from "vitest";
import { audioFallbackSubtitleLanguage } from "./davyflixAudioFallbackSubtitle";

describe("audioFallbackSubtitleLanguage", () => {
  it.each([
    ["own subtitle language wins", "en", "de", "en", "en"],
    ["no dub: subtitles in the audio language", "", "de", "en", "de"],
    ["dub plays: nothing", "", "ger", "de", null],
    ["unknown audio: nothing", "", "de", "", null],
    ["original preference: nothing", "", "x-silo-original", "en", null],
    ["no preference: nothing", "", "", "en", null],
  ])("%s", (_name, subtitleLanguage, audioPreference, playingAudioLanguage, expected) => {
    expect(
      audioFallbackSubtitleLanguage({ subtitleLanguage, audioPreference, playingAudioLanguage }),
    ).toBe(expected);
  });
});
