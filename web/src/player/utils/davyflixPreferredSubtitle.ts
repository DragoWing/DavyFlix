// DavyFlix: when a subtitle in the viewer's preferred language arrives after
// playback started (an external or downloaded track that lands a few seconds
// later, or an inventory that grows when a virtual stream resolves), switch to
// it unless the viewer picked a subtitle themselves. Fork-only.
import type { PlayerSubtitleInfo } from "../types";
import { canonicalLanguageTag, normalizeLanguageCode } from "@/lib/languageTags";
import { trackPriority } from "./subtitleSort";

/** Language names that tracks and addons use instead of an ISO code. */
const LANGUAGE_NAMES: Record<string, string> = {
  dutch: "nl",
  nederlands: "nl",
  flemish: "nl",
  vlaams: "nl",
};

/** Base ISO 639-1 code of a track or preference language, or "" when unknown. */
export function subtitleLanguageCode(value: string | null | undefined): string {
  const raw = (value ?? "").trim().toLowerCase();
  if (!raw || raw === "und" || raw === "original") return "";
  const named = LANGUAGE_NAMES[raw] ?? LANGUAGE_NAMES[raw.split(/[\s(-]/)[0] ?? ""];
  if (named) return named;
  return normalizeLanguageCode(canonicalLanguageTag(raw) ?? "");
}

export interface PreferredSubtitleUpgradeInput {
  tracks: PlayerSubtitleInfo[];
  activeIndex: number | null;
  preferredLanguage: string | null | undefined;
  /** Normalized subtitle mode: "off", "auto" or "always". */
  mode: string;
  audioLanguage: string | null | undefined;
  /** The viewer chose a subtitle (or Off) themselves. */
  viewerChose: boolean;
}

/**
 * Returns the track to switch to, or null to keep the current selection. A
 * full (not forced) track in the preferred language wins over any other
 * language; among those the usual source priority decides. Audio already in
 * the preferred language needs no full subtitles in Auto, as elsewhere.
 */
export function preferredSubtitleUpgrade(input: PreferredSubtitleUpgradeInput): number | null {
  if (input.viewerChose || input.mode === "off") return null;
  const preferred = subtitleLanguageCode(input.preferredLanguage);
  if (!preferred) return null;
  if (input.mode === "auto" && subtitleLanguageCode(input.audioLanguage) === preferred) return null;

  const active = input.tracks.find((track) => track.index === input.activeIndex);
  if (active?.live) return null;
  if (active && !active.forced && subtitleLanguageCode(active.language) === preferred) return null;

  let best: PlayerSubtitleInfo | null = null;
  for (const track of input.tracks) {
    if (track.live || track.forced || subtitleLanguageCode(track.language) !== preferred) continue;
    if (!best || trackPriority(track) < trackPriority(best)) best = track;
  }
  return best ? best.index : null;
}
