import { adminDefaultServerKey } from "@/lib/settingsAdminDefaults";
import { SETTING_KEYS } from "@/lib/settingsContract";

/** DavyFlix: the server-wide default for "Lower quality when buffering". */
export const BUFFERING_DEFAULT_KEY = adminDefaultServerKey(
  SETTING_KEYS.PLAYBACK_BUFFERING_QUALITY_MODE,
);
