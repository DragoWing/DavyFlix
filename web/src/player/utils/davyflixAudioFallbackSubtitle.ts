// DavyFlix: no stream in the profile's audio language? Then the subtitles
// carry it. When the profile sets no subtitle language of its own and the
// playing audio is known to be in another language than the preferred audio
// language, the automatic subtitle chain (davyflixAutoSubtitles, and for
// Dutch the AI safety net) runs for the preferred audio language. The server
// already picks a stream in that language when one exists
// (stream.PreferredAudioLanguageRank), so this only happens without a dub.
import { subtitleLanguageCode } from "./davyflixPreferredSubtitle";

const ORIGINAL_LANGUAGE_TAG = "x-silo-original";

export function audioFallbackSubtitleLanguage(input: {
  subtitleLanguage: string | null | undefined;
  audioPreference: string | null | undefined;
  playingAudioLanguage: string | null | undefined;
}): string | null {
  const own = (input.subtitleLanguage ?? "").trim();
  if (own) return own;
  const raw = (input.audioPreference ?? "").trim();
  if (!raw || raw.toLowerCase() === ORIGINAL_LANGUAGE_TAG) return null;
  const preferred = subtitleLanguageCode(raw);
  const playing = subtitleLanguageCode(input.playingAudioLanguage);
  // Unknown audio is no evidence that the dub is missing.
  if (!preferred || !playing || preferred === playing) return null;
  return preferred;
}
