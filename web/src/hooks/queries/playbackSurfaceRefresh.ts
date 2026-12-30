import type { QueryClient } from "@tanstack/react-query";
import {
  catalogKeys,
  historyKeys,
  isTitlePageRecapKey,
  personKeys,
  progressKeys,
  recKeys,
  sectionKeys,
  watchCompanionKeys,
} from "./keys";
import { isTerminalItemDetailNotFound } from "./mediaSurfaceRefresh";

/**
 * Marks playback-derived surfaces stale so the next mounted screen revalidates
 * continue-watching and related rows without a full app refresh.
 */
export async function invalidatePlaybackSurfaceQueries(queryClient: QueryClient) {
  await Promise.all([
    queryClient.invalidateQueries({
      queryKey: catalogKeys.all,
      predicate: (query) => !isTerminalItemDetailNotFound(query),
    }),
    queryClient.invalidateQueries({ queryKey: progressKeys.all }),
    queryClient.invalidateQueries({ queryKey: historyKeys.all }),
    queryClient.invalidateQueries({ queryKey: recKeys.all }),
    queryClient.invalidateQueries({ queryKey: personKeys.all }),
    queryClient.invalidateQueries({ queryKey: sectionKeys.homeItemsRoot() }),
    queryClient.invalidateQueries({ queryKey: sectionKeys.libraryRoot() }),
    queryClient.invalidateQueries({
      queryKey: watchCompanionKeys.reads(),
      predicate: (query) => isTitlePageRecapKey(query.queryKey),
    }),
  ]);
}
