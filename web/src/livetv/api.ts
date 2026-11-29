import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { v2, V2ProblemError, type V2Body, type V2Result } from "@/api/v2/request";
import { useCurrentProfile } from "@/hooks/useCurrentProfile";

/** DavyFlix fork: Live TV data, always scoped to the acting profile. */
export type IptvSource = V2Result<"GET /api/v2/iptv/source">;
export type IptvSourceUpdate = V2Body<"PUT /api/v2/iptv/source">;
export type IptvTestResult = V2Result<"POST /api/v2/iptv/source/test">;
export type IptvCategories = V2Result<"GET /api/v2/iptv/categories">;
export type IptvChannel = V2Result<"GET /api/v2/iptv/channels">["items"][number];
export type IptvProgramme = NonNullable<IptvChannel["now"]>;
export type IptvGuide = V2Result<"GET /api/v2/iptv/guide">;
export type IptvStream = V2Result<"GET /api/v2/iptv/channels/{channel_id}/stream">;

/** Lineups and guides change slowly; the server caches them for an hour or more. */
const LINEUP_STALE_MS = 5 * 60_000;
/** Now/next moves on; refetch the channel list every minute while open. */
const NOW_NEXT_REFRESH_MS = 60_000;
/** The first lineup or guide build can take a while on large providers. */
const BUILD_TIMEOUT_MS = 180_000;

function useProfileKey(): string {
  return useCurrentProfile().profile?.id ?? "";
}

export const liveTvKeys = {
  all: (profile: string) => ["livetv", profile] as const,
  source: (profile: string) => ["livetv", profile, "source"] as const,
  categories: (profile: string) => ["livetv", profile, "categories"] as const,
  channels: (profile: string) => ["livetv", profile, "channels"] as const,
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

export function useIptvGuide(channelIds: string[], hours: number) {
  const profile = useProfileKey();
  const ids = channelIds.join(",");
  return useQuery({
    queryKey: liveTvKeys.guide(profile, ids, hours),
    queryFn: ({ signal }) =>
      v2("GET /api/v2/iptv/guide", {
        signal,
        timeoutMs: BUILD_TIMEOUT_MS,
        query: { channel_ids: ids, hours },
      }),
    enabled: profile !== "" && ids !== "",
    staleTime: 5 * 60_000,
    placeholderData: (previous) => previous,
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
