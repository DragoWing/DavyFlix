import { Tv } from "lucide-react";

import { appIntl } from "@/i18n";
import type { UserSettingsNavItem } from "@/lib/userSettingsNav";

import { liveTvText } from "./messages";

/** The settings group the Live TV page is listed in. */
const LIVE_TV_GROUP = "web.settings.nav.group.connections";

/** DavyFlix fork: extra personal-settings pages for a group (Settings → Live TV). */
export function forkSettingsItems(groupLabel: string): UserSettingsNavItem[] {
  if (groupLabel !== LIVE_TV_GROUP) return [];
  const language = appIntl().locale;
  return [
    {
      path: "live-tv",
      label: liveTvText(language, "settings.title"),
      description: liveTvText(language, "settings.description"),
      icon: Tv,
      keywords: [
        "iptv",
        "live",
        "live tv",
        "xtream",
        "m3u",
        "xmltv",
        "epg",
        "tv guide",
        "channels",
        "zenders",
      ],
    },
  ];
}
