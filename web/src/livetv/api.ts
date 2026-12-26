import { useMemo } from "react";
import { useMutation, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";

import { v2, V2ProblemError, type V2Body, type V2Result } from "@/api/v2/request";
import { useCurrentProfile } from "@/hooks/useCurrentProfile";

/** DavyFlix fork: Live TV data, always scoped to the acting profile. */
export type IptvSource = V2Result<"GET /api/v2/iptv/source">;
export type IptvSourceUpdate = V2Body<"PUT /api/v2/iptv/source">;
export type IptvTestResult = V2Result<"POST /api/v2/iptv/source/test">;
export type IptvChannel = V2Result<"GET /api/v2/iptv/channels">["items"][number];
export type IptvProgramme = NonNullable<IptvChannel["now"]>;
type IptvGuide = V2Result<"GET /api/v2/iptv/guide">;
export type IptvStream = V2Result<"GET /api/v2/iptv/channels/{channel_id}/stream">;

/** What a DavyFlix Live channel plays now: the title's file and how far in it is. */
export type LiveOnAir = V2Result<"GET /api/v2/iptv/channels/{channel_id}/on-air">;

/** Lineups and guides change slowly; the server caches them for an hour or more. */
const LINEUP_STALE_MS = 5 * 60_000;
/** Now/next moves on; refetch the channel list every minute while open. */
const NOW_NEXT_REFRESH_MS = 60_000;
/** The first lineup or guide build can take a while on large providers. */
const BUILD_TIMEOUT_MS = 180_000;

function useProfileKey(): string {
  return useCurrentProfile().profile?.id ?? "";
}

const liveTvKeys = {
  all: (profile: string) => ["livetv", profile] as const,
  source: (profile: string) => ["livetv", profile, "source"] as const,
  categories: (profile: string) => ["livetv", profile, "categories"] as const,
  channels: (profile: string) => ["livetv", profile, "channels"] as const,
  recents: (profile: string) => ["livetv", profile, "recents"] as const,
  guide: (profile: string, ids: string, hours: number) =>
    ["livetv", profile, "guide", ids, hours] as const,
};

/** A problem saying no provider is set up for this profile. */
export function isNotConfigured(error: unknown): boolean {
  return error instanceof V2ProblemError && error.problemType === "capability_not_configured";
}

export function useIptvSource() {
  const profile = useProfileKey();
  return useQuery({
    queryKey: liveTvKeys.source(profile),
    queryFn: ({ signal }) => v2("GET /api/v2/iptv/source", { signal }),
    enabled: profile !== "",
  });
}

export function useIptvCategories(enabled: boolean) {
  const profile = useProfileKey();
  return useQuery({
    queryKey: liveTvKeys.categories(profile),
    queryFn: ({ signal }) =>
      v2("GET /api/v2/iptv/categories", { signal, timeoutMs: BUILD_TIMEOUT_MS }),
    enabled: enabled && profile !== "",
    staleTime: LINEUP_STALE_MS,
    retry: (count, error) => !isNotConfigured(error) && count < 1,
  });
}

/**
 * Every live channel with now/next. Filtering happens in the browser so
 * switching category or typing in the search box is instant.
 */
export function useIptvChannels(enabled: boolean) {
  const profile = useProfileKey();
  return useQuery({
    queryKey: liveTvKeys.channels(profile),
    queryFn: ({ signal }) =>
      v2("GET /api/v2/iptv/channels", { signal, timeoutMs: BUILD_TIMEOUT_MS }),
    enabled: enabled && profile !== "",
    staleTime: NOW_NEXT_REFRESH_MS,
    refetchInterval: NOW_NEXT_REFRESH_MS,
    retry: (count, error) => !isNotConfigured(error) && count < 1,
  });
}

/** The guide endpoint takes at most 300 channels; smaller chunks load and cache independently. */
const GUIDE_CHUNK = 100;

interface IptvGuideRows {
  /** Programmes per channel id, for the chunks that have loaded. */
  rows: Map<string, IptvProgramme[]>;
  /** Channel ids whose guide has loaded (possibly empty). */
  loaded: Set<string>;
  start: number | null;
  end: number | null;
  loading: boolean;
}

/**
 * Guide rows for the given channels, fetched in chunks of 100 so the page can
 * grow as the viewer scrolls without refetching what it already has.
 */
export function useIptvGuideRows(channelIds: string[], hours: number): IptvGuideRows {
  const profile = useProfileKey();
  const chunks = useMemo(() => {
    const out: string[] = [];
    for (let i = 0; i < channelIds.length; i += GUIDE_CHUNK) {
      out.push(channelIds.slice(i, i + GUIDE_CHUNK).join(","));
    }
    return out;
  }, [channelIds]);
  return useQueries({
    queries: chunks.map((ids) => ({
      queryKey: liveTvKeys.guide(profile, ids, hours),
      queryFn: ({ signal }: { signal: AbortSignal }) =>
        v2("GET /api/v2/iptv/guide", {
          signal,
          timeoutMs: BUILD_TIMEOUT_MS,
          query: { channel_ids: ids, hours },
        }),
      enabled: profile !== "",
      staleTime: 5 * 60_000,
    })),
    combine: (results) => {
      const rows = new Map<string, IptvProgramme[]>();
      const loaded = new Set<string>();
      let start: number | null = null;
      let end: number | null = null;
      for (const result of results) {
        const data = result.data as IptvGuide | undefined;
        if (!data) continue;
        start ??= Date.parse(data.start);
        end ??= Date.parse(data.end);
        for (const row of data.items) {
          rows.set(row.channel_id, row.programmes);
          loaded.add(row.channel_id);
        }
      }
      return { rows, loaded, start, end, loading: results.some((r) => r.isLoading) };
    },
  });
}

/** Fetches fresh play URLs for a channel; they expire after a few hours. */
export function fetchIptvStream(channelId: string, signal?: AbortSignal): Promise<IptvStream> {
  return v2("GET /api/v2/iptv/channels/{channel_id}/stream", {
    signal,
    path: { channel_id: channelId },
    timeoutMs: BUILD_TIMEOUT_MS,
  });
}

/**
 * Asks what a DavyFlix Live (library) channel plays at this moment, or with
 * `upcoming` what it plays next, as if that had just started.
 */
export function fetchLiveOnAir(channelId: string, upcoming = false): Promise<LiveOnAir> {
  return v2("GET /api/v2/iptv/channels/{channel_id}/on-air", {
    path: { channel_id: channelId },
    ...(upcoming ? { query: { upcoming: true } } : {}),
    timeoutMs: 30_000,
  });
}

type IptvChannelList = V2Result<"GET /api/v2/iptv/channels">;

/**
 * Marks or unmarks a favourite channel. Favourites live on the server per
 * profile, so the Android apps see the same list. The channel list updates
 * at once and rolls back when the server refuses.
 */
export function useSetIptvFavorite() {
  const queryClient = useQueryClient();
  const profile = useProfileKey();
  const key = liveTvKeys.channels(profile);
  return useMutation({
    mutationFn: ({ channelId, favorite }: { channelId: string; favorite: boolean }) =>
      favorite
        ? v2("PUT /api/v2/iptv/favorites/{channel_id}", { path: { channel_id: channelId } })
        : v2("DELETE /api/v2/iptv/favorites/{channel_id}", { path: { channel_id: channelId } }),
    onMutate: async ({ channelId, favorite }) => {
      await queryClient.cancelQueries({ queryKey: key });
      const previous = queryClient.getQueryData<IptvChannelList>(key);
      if (previous) {
        queryClient.setQueryData<IptvChannelList>(key, {
          ...previous,
          items: previous.items.map((ch) =>
            ch.id === channelId ? { ...ch, is_favorite: favorite } : ch,
          ),
        });
      }
      return { previous };
    },
    onError: (_error, _vars, context) => {
      if (context?.previous) queryClient.setQueryData(key, context.previous);
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: key });
    },
  });
}

/** The channels this profile watched last, newest first (shared with Android). */
export function useIptvRecents(enabled: boolean) {
  const profile = useProfileKey();
  return useQuery({
    queryKey: liveTvKeys.recents(profile),
    queryFn: ({ signal }) => v2("GET /api/v2/iptv/recent", { signal }),
    enabled: enabled && profile !== "",
    staleTime: 60_000,
    select: (data) => data.items.map((r) => r.channel_id),
  });
}

/**
 * Records a channel as watched once it has played a few seconds. The list
 * updates at once; a failure is ignored, since it is only history.
 */
export function useMarkIptvWatched() {
  const queryClient = useQueryClient();
  const profile = useProfileKey();
  const key = liveTvKeys.recents(profile);
  return useMutation({
    mutationFn: (channelId: string) =>
      v2("PUT /api/v2/iptv/recent/{channel_id}", { path: { channel_id: channelId } }),
    onMutate: (channelId) => {
      const previous = queryClient.getQueryData<V2Result<"GET /api/v2/iptv/recent">>(key);
      if (previous) {
        queryClient.setQueryData<V2Result<"GET /api/v2/iptv/recent">>(key, {
          ...previous,
          items: [
            { channel_id: channelId },
            ...previous.items.filter((r) => r.channel_id !== channelId),
          ],
        });
      }
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: key });
    },
  });
}

/** Empties this profile's "Recently watched" list (web and Android). */
export function useClearIptvRecents() {
  const queryClient = useQueryClient();
  const profile = useProfileKey();
  const key = liveTvKeys.recents(profile);
  return useMutation({
    mutationFn: () => v2("DELETE /api/v2/iptv/recent"),
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: key });
    },
  });
}

export function useSaveIptvSource() {
  const queryClient = useQueryClient();
  const profile = useProfileKey();
  return useMutation({
    mutationFn: (body: IptvSourceUpdate) => v2("PUT /api/v2/iptv/source", { body }),
    onSuccess: (source) => {
      queryClient.setQueryData(liveTvKeys.source(profile), source);
      void queryClient.invalidateQueries({ queryKey: liveTvKeys.all(profile) });
    },
  });
}

export function useDeleteIptvSource() {
  const queryClient = useQueryClient();
  const profile = useProfileKey();
  return useMutation({
    mutationFn: () => v2("DELETE /api/v2/iptv/source"),
    onSuccess: () => {
      queryClient.removeQueries({ queryKey: liveTvKeys.all(profile) });
    },
  });
}

export function useTestIptvSource() {
  return useMutation({
    mutationFn: (body: IptvSourceUpdate | undefined) =>
      body
        ? v2("POST /api/v2/iptv/source/test", { body, timeoutMs: BUILD_TIMEOUT_MS })
        : v2("POST /api/v2/iptv/source/test", { timeoutMs: BUILD_TIMEOUT_MS }),
  });
}
