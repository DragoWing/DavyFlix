// DavyFlix: when the viewer has a preferred subtitle language and the playing
// file has no full subtitle in it, search the subtitle providers (OpenSubtitles
// and the others configured under Admin) in the background, download the best
// match and let the player switch to it. The same search and download as the
// "Search subtitles" dialog, without anyone opening it. Fork-only.
import { useEffect, useRef } from "react";
import { toast } from "sonner";
import type { SubtitleResult } from "@/api/types";
import { canonicalLanguageWireValue } from "@/lib/languageTags";
import type { StoredSubtitle } from "../utils/subtitleSync";
import type { PlayerConfig } from "../context/PlayerConfigContext";
import { playerV2 } from "../player-v2";
import type { PlayerSubtitleInfo } from "../types";
import { subtitleLanguageCode } from "../utils/davyflixPreferredSubtitle";

export const AUTO_SUBTITLE_ADDED = "Ondertitel in je voorkeurstaal automatisch toegevoegd.";
/** Wait for the track inventory to settle before deciding a search is needed. */
const AUTO_SEARCH_DELAY_MS = 3000;

/**
 * True when the file already has a usable full (not forced) track in the
 * language. Only a real language code counts: an unnamed or unknown track
 * ("Subtitle 2", "und") is no reason to skip the search, and neither is a
 * track that failed to load ([failed], by index).
 */
export function hasFullTrackIn(
  tracks: PlayerSubtitleInfo[],
  language: string,
  failed: ReadonlySet<number> = new Set(),
): boolean {
  return tracks.some(
    (track) =>
      !track.live &&
      !track.forced &&
      !failed.has(track.index) &&
      subtitleLanguageCode(track.language) === language,
  );
}

/**
 * Picks the result to download: the language must match; the provider's match
 * score (release name and file hash) decides first, since a subtitle timed for
 * this release is in sync; then a plain track beats one for the hard of
 * hearing, and the download count breaks ties. The Android apps use the same
 * order (`DutchAutoSubtitles.best`).
 */
export function pickBestSubtitleResult(
  results: SubtitleResult[],
  language: string,
): SubtitleResult | null {
  let best: SubtitleResult | null = null;
  for (const result of results) {
    if (subtitleLanguageCode(result.language) !== language) continue;
    if (!best || better(result, best)) best = result;
  }
  return best;
}

function better(a: SubtitleResult, b: SubtitleResult): boolean {
  if (a.score !== b.score) return a.score > b.score;
  if (a.hearing_impaired !== b.hearing_impaired) return !a.hearing_impaired;
  return (a.downloads ?? 0) > (b.downloads ?? 0);
}

interface AutoSubtitleInput {
  playerConfig?: PlayerConfig;
  mediaFileId?: number;
  tracks: PlayerSubtitleInfo[];
  preferredLanguage?: string | null;
  /** False while the inventory is still being discovered or search is off. */
  ready: boolean;
  onDownloaded: (subtitle: StoredSubtitle | undefined) => void;
  /** No provider had a subtitle in the language, or the search failed. */
  onNoMatch?: () => void;
  /** Tracks (by index) that failed to load; they don't count as a subtitle. */
  failedTracks?: ReadonlySet<number>;
}

const NO_FAILED_TRACKS: ReadonlySet<number> = new Set();

/** Runs the background search at most once per file per page load. */
export function useAutoSubtitleFetch({
  playerConfig,
  mediaFileId,
  tracks,
  preferredLanguage,
  ready,
  onDownloaded,
  onNoMatch,
  failedTracks,
}: AutoSubtitleInput) {
  const attempted = useRef(new Set<number>());
  const failed = failedTracks ?? NO_FAILED_TRACKS;
  const latest = useRef({ tracks, onDownloaded, onNoMatch, failed });
  useEffect(() => {
    latest.current = { tracks, onDownloaded, onNoMatch, failed };
  });
  const language = subtitleLanguageCode(preferredLanguage);
  const needed = ready && !!language && !hasFullTrackIn(tracks, language, failed);

  useEffect(() => {
    if (!playerConfig || !mediaFileId || !needed || attempted.current.has(mediaFileId)) return;
    let cancelled = false;
    const timer = window.setTimeout(() => {
      // The inventory may have grown while we waited.
      if (cancelled || hasFullTrackIn(latest.current.tracks, language, latest.current.failed))
        return;
      attempted.current.add(mediaFileId);
      void (async () => {
        try {
          const search = await playerV2(playerConfig, "POST /api/v2/subtitles/search", {
            body: {
              media_file_id: String(mediaFileId),
              languages: [canonicalLanguageWireValue(language) ?? language],
            },
          });
          const best = pickBestSubtitleResult(search?.results ?? [], language);
          if (cancelled) return;
          if (!best) {
            latest.current.onNoMatch?.();
            return;
          }
          const download = await playerV2(playerConfig, "POST /api/v2/subtitles/download", {
            body: {
              media_file_id: String(mediaFileId),
              provider: best.provider,
              subtitle_id: best.id,
              language: best.language,
              release_name: best.release_name,
              score: best.score,
              hearing_impaired: best.hearing_impaired,
            },
          });
          if (cancelled) return;
          latest.current.onDownloaded(download?.subtitle);
          toast.info(AUTO_SUBTITLE_ADDED);
        } catch {
          // Best effort: no provider configured, or the download failed.
          if (!cancelled) latest.current.onNoMatch?.();
        }
      })();
    }, AUTO_SEARCH_DELAY_MS);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [playerConfig, mediaFileId, needed, language]);
}
