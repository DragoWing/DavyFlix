// DavyFlix: when a subtitle in the viewer's preferred language arrives after
// playback started (an external or downloaded track that lands a few seconds
// later, or an inventory that grows when a virtual stream resolves), switch to
// it unless the viewer picked a subtitle themselves. Fork-only.
import type { PlayerFileVersion, PlayerSubtitleInfo } from "../types";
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

/**
 * Release name of the playing version, for matching subtitle names. A local
 * file's name is its release; a virtual (AIOStreams) version's file name is
 * only an id, so it uses the resolved release in edition_raw. The Android apps
 * do the same (`DutchAutoSubtitles.playingRelease`).
 */
export function playingReleaseName(version: PlayerFileVersion | null | undefined): string | null {
  if (!version) return null;
  const release = version.release_name?.trim();
  if (release) return release;
  const edition = version.edition_raw?.trim() || null;
  if (/^virtual:\/\//i.test(version.file_path?.trim() ?? "")) return edition;
  return version.file_name?.trim() || edition;
}

const SOURCE_TAGS: [RegExp, string][] = [
  [/\bremux\b/, "remux"],
  [/\b(blu-?ray|bdrip|brrip|bdremux|bd)\b/, "bluray"],
  [/\bweb-?dl\b/, "webdl"],
  [/\bweb-?rip\b/, "webrip"],
  [/\bweb\b/, "webdl"],
  [/\b(hdtv|pdtv)\b/, "hdtv"],
  [/\b(dvdrip|dvd)\b/, "dvd"],
];

interface ReleaseTags {
  source: string;
  group: string;
  resolution: string;
}

/** Reads source, release group and resolution from a release or file name. */
function releaseTags(name: string | null | undefined): ReleaseTags {
  const raw = (name ?? "").trim();
  const base = raw
    .replace(/^.*[\\/]/, "")
    .replace(/\.(srt|vtt|ass|ssa|sub|mkv|mp4|avi|m4v|ts)$/i, "");
  const lower = base.toLowerCase().replace(/[._ ]+/g, " ");
  const source = SOURCE_TAGS.find(([pattern]) => pattern.test(lower))?.[1] ?? "";
  const resolution = /\b(2160p|1080p|720p|576p|480p)\b/.exec(lower)?.[1] ?? "";
  const group = /-([a-z0-9]+)(\[[^\]]*\])?$/i.exec(base)?.[1]?.toLowerCase() ?? "";
  return { source, group, resolution };
}

/**
 * How well a subtitle's name matches the playing release: the release group
 * outweighs the source (WEB-DL, BluRay…), which outweighs the resolution.
 * Subtitles timed for the same release are in sync; 0 means no evidence.
 */
export function releaseMatchScore(
  subtitleName: string | null | undefined,
  playingRelease: string | null | undefined,
): number {
  const sub = releaseTags(subtitleName);
  const play = releaseTags(playingRelease);
  let score = 0;
  if (sub.group && sub.group === play.group) score += 4;
  if (sub.source && sub.source === play.source) score += 2;
  if (sub.resolution && sub.resolution === play.resolution) score += 1;
  return score;
}

/** Orders full tracks: source priority first, then the release match. */
function betterTrack(
  a: PlayerSubtitleInfo,
  b: PlayerSubtitleInfo,
  playingRelease: string | null | undefined,
): boolean {
  const pa = trackPriority(a);
  const pb = trackPriority(b);
  if (pa !== pb) return pa < pb;
  return releaseMatchScore(a.label, playingRelease) > releaseMatchScore(b.label, playingRelease);
}

/**
 * Drops an automatic pick that has no real language (an unnamed "Subtitle 2",
 * `und`, no tag): the player never switches such a track on by itself, not
 * even from a remembered series choice. Subtitles stay off until a track in
 * the profile's language is there; the viewer can still pick any track.
 */
export function namedLanguagePick(
  match: number | null,
  tracks: PlayerSubtitleInfo[],
): number | null {
  if (match === null) return null;
  const picked = tracks.find((track) => track.index === match);
  if (!picked) return match;
  return subtitleLanguageCode(picked.language) ? match : null;
}

/**
 * Refines the player's automatic pick among equivalent tracks: when several
 * full tracks share the picked track's language, source and priority (two
 * OpenSubtitles files, say), the one whose name matches the playing release
 * wins. Any other pick is returned unchanged.
 */
export function refinePreferredMatch(
  match: number | null,
  tracks: PlayerSubtitleInfo[],
  playingRelease: string | null | undefined,
): number | null {
  if (match === null || !playingRelease) return match;
  const picked = tracks.find((track) => track.index === match);
  if (!picked || picked.live || picked.forced) return match;
  const language = subtitleLanguageCode(picked.language);
  if (!language) return match;
  let best = picked;
  for (const track of tracks) {
    if (
      track.live ||
      track.forced ||
      track.source !== picked.source ||
      subtitleLanguageCode(track.language) !== language
    ) {
      continue;
    }
    if (betterTrack(track, best, playingRelease)) best = track;
  }
  return best.index;
}

interface PreferredSubtitleUpgradeInput {
  tracks: PlayerSubtitleInfo[];
  activeIndex: number | null;
  preferredLanguage: string | null | undefined;
  /** Normalized subtitle mode: "off", "auto" or "always". */
  mode: string;
  audioLanguage: string | null | undefined;
  /** The viewer chose a subtitle (or Off) themselves. */
  viewerChose: boolean;
  /** Release name of the playing version, to prefer a subtitle timed for it. */
  playingRelease?: string | null;
}

/**
 * Returns the track to switch to, or null to keep the current selection. A
 * full (not forced) track in the preferred language wins over any other
 * language; among those the usual source priority decides (embedded first),
 * then the match with the playing release. Audio already in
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
    if (!best || betterTrack(track, best, input.playingRelease)) best = track;
  }
  return best ? best.index : null;
}
