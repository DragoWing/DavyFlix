import { t } from "@/i18n";
import { appLanguage } from "@/lib/appLocale";
import type { OverlayDef } from "@/lib/overlays/types";

import { genreStyle } from "./genreStyle";

/**
 * DavyFlix: the title's main genre as a badge on every poster, next to the
 * resolution and HDR badges. On by default; Admin → Appearance and Settings →
 * Interface switch it off or move it. The Android apps draw the same badge
 * (`OverlayRegistry.kt`). The server and web UI ship together, so it needs no
 * manifest revision of its own.
 */
export const GENRE_OVERLAY: OverlayDef = {
  id: "genre",
  category: "metadata",
  get label() {
    return t("web.collections.builder.fieldGenre");
  },
  get description() {
    return appLanguage().startsWith("nl")
      ? "Het belangrijkste genre van de film of serie (Actie, Komedie, Horror, enz.)"
      : "Main genre of the movie or show (Action, Comedy, Horror, etc.)";
  },
  defaultPosition: "bottom-right",
  defaultEnabled: true,
  iconId: "film",
  getIcon: (d) => genreStyle(d.genre).icon,
  iconCapable: true,
  getValue: (d) => d.genre ?? null,
  getValueKey: (d) => d.genre || null,
};
