import {
  getAccessToken,
  getAuthContextVersion,
  getOrCreateDeviceId,
  getProfileToken,
  refreshAuthentication,
} from "@/api/client";
import type { PlayerConfig } from "@/player/context/PlayerConfigContext";
import { storage } from "@/utils/storage";

/** DavyFlix fork: what the shared playback client needs to start a library channel's title. */
export const livePlayerConfig: PlayerConfig = {
  apiBaseUrl: "/api/v2",
  getAccessToken: () => getAccessToken(),
  getProfileId: () => storage.get(storage.KEYS.PROFILE_ID),
  getProfileToken: () => getProfileToken(),
  getDeviceId: () => getOrCreateDeviceId(),
  refreshToken: refreshAuthentication,
  getAuthContext: getAuthContextVersion,
};
