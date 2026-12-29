import { useAppLanguage } from "@/i18n";

/** DavyFlix fork: the settings page that starts with the avatar picker. */
export const AVATAR_PAGE_ROUTE = "/settings/interface";

export function useAvatarMenuLabel() {
  return useAppLanguage().toLowerCase().startsWith("nl") ? "Avatar kiezen" : "Choose avatar";
}
