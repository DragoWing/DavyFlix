// DavyFlix: when a film or episode page opens and the profile wants Dutch
// subtitles, make sure the server already holds one before Play is pressed:
// a Dutch subtitle it downloaded earlier, else the best Dutch search result,
// downloaded now. The player then finds it as an existing track and switches
// it on at once. The Android apps do the same (`DutchSubtitlePrefetchEffect`).
// Fork-only.
import { useEffect } from "react";
import { useQueryClient } from "@tanstack/react-query";
import type { VersionSubtitleTrack } from "@/api/types";
import { subtitleKeys } from "@/hooks/queries/keys";
import {
  downloadSubtitle,
  fetchDownloadedSubtitles,
  searchSubtitles,
} from "@/hooks/queries/subtitles";
import { pickBestSubtitleResult } from "@/player/components/davyflixAutoSubtitles";
import { subtitleLanguageCode } from "@/player/utils/davyflixPreferredSubtitle";

const DUTCH = "nl";

/** Files tried in this page load, so a revisit or re-render never repeats it. */
const attempted = new Set<number>();

interface PrefetchInput {
  fileId: number | null | undefined;
  subtitleTracks: VersionSubtitleTrack[] | null | undefined;
  preferredLanguage: string | null | undefined;
  subtitleMode: string | null | undefined;
}

export function useDutchSubtitlePrefetch({
  fileId,
  subtitleTracks,
  preferredLanguage,
  subtitleMode,
}: PrefetchInput) {
  const queryClient = useQueryClient();
  const wantsDutch = subtitleMode !== "off" && subtitleLanguageCode(preferredLanguage) === DUTCH;
  const hasDutch = (subtitleTracks ?? []).some(
    (track) => !track.forced && subtitleLanguageCode(track.language) === DUTCH,
  );

  useEffect(() => {
    if (fileId == null || !wantsDutch || hasDutch || attempted.has(fileId)) return;
    attempted.add(fileId);
    void (async () => {
      try {
        const stored = await fetchDownloadedSubtitles(fileId);
        if (stored.some((subtitle) => subtitleLanguageCode(subtitle.language) === DUTCH)) return;
        const search = await searchSubtitles({ media_file_id: fileId, languages: [DUTCH] });
        const best = pickBestSubtitleResult(search.results ?? [], DUTCH);
        if (!best) return;
        await downloadSubtitle({
          media_file_id: fileId,
          provider: best.provider,
          subtitle_id: best.id,
          language: best.language,
          release_name: best.release_name,
          format: best.format,
          score: best.score,
          hearing_impaired: best.hearing_impaired,
        });
        void queryClient.invalidateQueries({ queryKey: subtitleKeys.downloaded(fileId) });
      } catch {
        // Best effort: no provider, no result, or a switched profile. The
        // player searches again when playback starts.
      }
    })();
  }, [fileId, wantsDutch, hasDutch, queryClient]);
}
