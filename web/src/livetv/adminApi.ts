import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { v2, type V2Body, type V2Result } from "@/api/v2/request";

/**
 * DavyFlix fork: the admin side of DavyFlix Live, the channels built from the
 * library and who sees what. The server checks the admin role on every call.
 */
export type LiveChannel = V2Result<"GET /api/v2/admin/davyflix/live/channels">["items"][number];
export type LiveChannelWrite = V2Body<"POST /api/v2/admin/davyflix/live/channels">;
export type LiveRule = LiveChannelWrite["rule"];
export type LivePreviewBody = V2Body<"POST /api/v2/admin/davyflix/live/preview">;
export type LiveOption = V2Result<"GET /api/v2/admin/davyflix/live/series">["items"][number];
export type LiveProfile = V2Result<"GET /api/v2/admin/davyflix/live/profiles">["items"][number];
export type LiveProfileAccessWrite =
  V2Body<"PUT /api/v2/admin/davyflix/live/profiles/{user_id}/{profile_id}">;

const adminKeys = {
  all: ["livetv-admin"] as const,
  channels: ["livetv-admin", "channels"] as const,
  options: ["livetv-admin", "options"] as const,
  profiles: ["livetv-admin", "profiles"] as const,
};

/** Reading a whole provider lineup for its groups can take a while. */
const PROVIDER_TIMEOUT_MS = 120_000;

export function useLiveChannels() {
  return useQuery({
    queryKey: adminKeys.channels,
    queryFn: ({ signal }) => v2("GET /api/v2/admin/davyflix/live/channels", { signal }),
    select: (data) => data.items,
  });
}

export function useLiveOptions() {
  return useQuery({
    queryKey: adminKeys.options,
    queryFn: ({ signal }) => v2("GET /api/v2/admin/davyflix/live/options", { signal }),
    staleTime: 5 * 60_000,
  });
}

export function useLiveSeriesSearch(q: string) {
  return useQuery({
    queryKey: [...adminKeys.all, "series", q],
    queryFn: ({ signal }) => v2("GET /api/v2/admin/davyflix/live/series", { signal, query: { q } }),
    select: (data) => data.items,
    placeholderData: keepPreviousData,
    staleTime: 60_000,
  });
}

/** Names of the series a channel already uses. */
export function useLiveSeriesByIds(ids: string[]) {
  return useQuery({
    queryKey: [...adminKeys.all, "series-ids", ids],
    queryFn: ({ signal }) =>
      v2("GET /api/v2/admin/davyflix/live/series", { signal, query: { ids } }),
    select: (data) => data.items,
    enabled: ids.length > 0,
    placeholderData: keepPreviousData,
    staleTime: 5 * 60_000,
  });
}

export function useLivePreview(body: LivePreviewBody, enabled: boolean) {
  return useQuery({
    queryKey: [...adminKeys.all, "preview", body],
    queryFn: ({ signal }) => v2("POST /api/v2/admin/davyflix/live/preview", { signal, body }),
    enabled,
    placeholderData: keepPreviousData,
    staleTime: 60_000,
  });
}

export function useLiveProfiles() {
  return useQuery({
    queryKey: adminKeys.profiles,
    queryFn: ({ signal }) => v2("GET /api/v2/admin/davyflix/live/profiles", { signal }),
    select: (data) => data.items,
  });
}

export function useLiveProfileGroups(profile: LiveProfile, enabled: boolean) {
  return useQuery({
    queryKey: [...adminKeys.profiles, profile.user_id, profile.profile_id],
    queryFn: ({ signal }) =>
      v2("GET /api/v2/admin/davyflix/live/profiles/{user_id}/{profile_id}", {
        signal,
        path: { user_id: profile.user_id, profile_id: profile.profile_id },
        timeoutMs: PROVIDER_TIMEOUT_MS,
      }),
    enabled,
    // The edited switches are copied from this once; keep it from moving.
    staleTime: Number.POSITIVE_INFINITY,
    gcTime: 0,
  });
}

/** Every change moves the lineup of some profile, this one's included. */
function useRefreshLive() {
  const queryClient = useQueryClient();
  return () => {
    void queryClient.invalidateQueries({ queryKey: adminKeys.all });
    void queryClient.invalidateQueries({ queryKey: ["livetv"] });
  };
}

export function useSaveLiveChannel() {
  const refresh = useRefreshLive();
  return useMutation({
    mutationFn: ({ id, body }: { id: string | null; body: LiveChannelWrite }) =>
      id
        ? v2("PUT /api/v2/admin/davyflix/live/channels/{channel_id}", {
            path: { channel_id: id },
            body,
          })
        : v2("POST /api/v2/admin/davyflix/live/channels", { body }),
    onSuccess: refresh,
  });
}

export function useDeleteLiveChannel() {
  const refresh = useRefreshLive();
  return useMutation({
    mutationFn: (id: string) =>
      v2("DELETE /api/v2/admin/davyflix/live/channels/{channel_id}", { path: { channel_id: id } }),
    onSuccess: refresh,
  });
}

export function useSaveLiveProfileAccess() {
  const refresh = useRefreshLive();
  return useMutation({
    mutationFn: ({ profile, body }: { profile: LiveProfile; body: LiveProfileAccessWrite }) =>
      v2("PUT /api/v2/admin/davyflix/live/profiles/{user_id}/{profile_id}", {
        path: { user_id: profile.user_id, profile_id: profile.profile_id },
        body,
      }),
    onSuccess: refresh,
  });
}
