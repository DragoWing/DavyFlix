/**
 * DavyFlix fork: the colour themes a profile can choose. The ids are the enum
 * values of the `ui.davyflix_theme` setting (contracts/settings/v1/manifest.json);
 * the colours live in davyflix-themes.css. Keep both in step with the Android
 * apps (`DavyFlixThemes.kt` in DragoWing/DavyFlix-Android).
 */
export const DAVYFLIX_THEME_IDS = [
  "emerald",
  "midnight-blue",
  "crimson-cinema",
  "royal-amethyst",
  "amber-gold",
  "rose-pink",
] as const;

export type DavyFlixThemeId = (typeof DAVYFLIX_THEME_IDS)[number];

export const DEFAULT_DAVYFLIX_THEME: DavyFlixThemeId = "emerald";

/** The setting key, as the generated contract spells it. */
export const DAVYFLIX_THEME_SETTING = "ui.davyflix_theme" as const;

/** localStorage key for the warm start; themeBoot.js reads the same key. */
export const DAVYFLIX_THEME_CACHE_KEY = "davyflix-ui-theme";

export interface DavyFlixThemeInfo {
  id: DavyFlixThemeId;
  name: string;
  description: { nl: string; en: string };
  /** Page background and accent, for the picker's swatch. */
  background: string;
  surface: string;
  accent: string;
}

export const DAVYFLIX_THEMES: readonly DavyFlixThemeInfo[] = [
  {
    id: "emerald",
    name: "DavyFlix Emerald",
    description: {
      nl: "Diep antraciet met smaragdgroene accenten. De standaard.",
      en: "Deep charcoal with emerald accents. The default.",
    },
    background: "#0A0F0D",
    surface: "#111815",
    accent: "#10B981",
  },
  {
    id: "midnight-blue",
    name: "Midnight Blue",
    description: {
      nl: "Donker leisteen met koele oceaanblauwe accenten.",
      en: "Dark slate with cool ocean-blue accents.",
    },
    background: "#0B1019",
    surface: "#111827",
    accent: "#4C9AFF",
  },
  {
    id: "crimson-cinema",
    name: "Crimson Cinema",
    description: {
      nl: "Diepzwart met warme bioscooprode accenten.",
      en: "Deep black with warm cinema-red accents.",
    },
    background: "#0A0A0B",
    surface: "#141213",
    accent: "#E11D2E",
  },
  {
    id: "royal-amethyst",
    name: "Royal Amethyst",
    description: {
      nl: "Donker violet met zachte paarse accenten.",
      en: "Dark violet with soft purple accents.",
    },
    background: "#0D0B14",
    surface: "#15121F",
    accent: "#A78BFA",
  },
  {
    id: "amber-gold",
    name: "Amber Gold",
    description: {
      nl: "Warm donkerbruin met gouden accenten.",
      en: "Warm dark brown with golden accents.",
    },
    background: "#0E0C08",
    surface: "#17140E",
    accent: "#F5A524",
  },
  {
    id: "rose-pink",
    name: "Rose Pink",
    description: {
      nl: "Donker pruim met zachtroze accenten.",
      en: "Dark plum with soft pink accents.",
    },
    background: "#120A0F",
    surface: "#1B1017",
    accent: "#EC4899",
  },
];

export function parseDavyFlixTheme(value: unknown): DavyFlixThemeId {
  return typeof value === "string" && (DAVYFLIX_THEME_IDS as readonly string[]).includes(value)
    ? (value as DavyFlixThemeId)
    : DEFAULT_DAVYFLIX_THEME;
}

export function applyDavyFlixThemeToDOM(theme: DavyFlixThemeId): void {
  document.documentElement.setAttribute("data-davyflix-theme", theme);
}
