import type { CSSProperties } from "react";

import { appLanguage } from "@/lib/appLocale";
import { readableTextOn } from "@/lib/overlays/style";
import type { OverlayData, OverlayDef, OverlayIconId, OverlayPreset } from "@/lib/overlays/types";

import { genreStyle } from "./genreStyle";

/**
 * DavyFlix: the "Color" badge style. Every badge is a gradient that says what
 * it stands for: gold for the resolution, a spectrum for HDR, violet for Dolby
 * Vision, and a colour and icon per genre. Badges stack below each other. The
 * Android apps draw the same (`DavyFlixColorBadges.kt`); change them together.
 */
export const COLOR_PRESET: OverlayPreset = {
  id: "color",
  get label() {
    return appLanguage().startsWith("nl") ? "Kleur" : "Color";
  },
  get description() {
    return appLanguage().startsWith("nl")
      ? "Gekleurde badges onder elkaar. Elk genre heeft zijn eigen kleur en icoon."
      : "Colorful badges below each other. Every genre has its own color and icon.";
  },
  layout: "stack",
  sourceChips: false,
  valueFill: true,
  fontWeight: 800,
  uppercase: false,
  badgeClass: "rounded-md px-2 py-1 text-xs font-extrabold leading-none",
  // The settings picker draws its sample from this alone: the resolution's gold.
  badgeStyle: () => ({ background: gradient(GOLD), color: DARK_TEXT }),
  fontSize: 12,
  paddingInline: 8,
  paddingBlock: 5,
  borderRadius: 7,
  boxShadow: { x: 0, y: 2, blur: 6, spread: 0, color: "rgb(0 0 0 / 0.4)" },
  iconSize: 13,
  iconGap: 5,
  preferIcon: true,
  gapClass: "gap-1",
  stackGap: 5,
  accentStrategy: "bg",
};

/** On a poster a corner holds one badge more than in the other styles. */
export const COLOR_BADGES_PER_CORNER = 4;

const DARK_TEXT = "#241900";
const GOLD = ["#ffe9a3", "#d9a227"];
const SPECTRUM = ["#ff4f6d", "#f08a12", "#1fa95a", "#2d8bff"];
const VIOLET = ["#b06cff", "#4b2bd6"];
const SLATE = ["#4d5a70", "#1f2735"];
const PLAIN = ["rgba(0,0,0,0.75)", "rgba(0,0,0,0.75)"];

const STATUS_COLORS: Record<string, readonly string[]> = {
  Returning: ["#34c77b", "#0f7a4a"],
  Upcoming: ["#4f8cff", "#2343c4"],
  Cancelled: ["#ff5a5f", "#a11228"],
};

function gradient(colors: readonly string[]): string {
  return `linear-gradient(110deg, ${colors.join(", ")})`;
}

function badgeColors(def: OverlayDef, data: OverlayData): readonly string[] {
  switch (def.id) {
    case "resolution":
    case "resolution_hdr":
    case "resolution_hdr_audio":
    case "rating_imdb":
      return GOLD;
    case "hdr":
      return data.hdr?.startsWith("DV") ? VIOLET : SPECTRUM;
    case "audio":
    case "audio_channels":
    case "multi_audio":
    case "multi_sub":
      return SLATE;
    case "rating_tmdb":
      return ["#22b8c4", "#0a78b4"];
    case "rating_rt":
    case "rt_certified_fresh":
      return ["#ff5a3c", "#c41508"];
    case "rating_rt_audience":
      return ["#ff8a3c", "#cf4a00"];
    case "genre":
      return genreStyle(data.genre).colors;
    case "show_status":
      return STATUS_COLORS[def.getValueKey?.(data) ?? ""] ?? PLAIN;
    case "request_status":
    case "availability":
      return STATUS_COLORS.Upcoming ?? PLAIN;
    default:
      return PLAIN;
  }
}

/** The colours one badge is painted with. A colour the viewer picked for it fills it instead. */
export function colorBadgeFill(
  def: OverlayDef,
  data: OverlayData,
  accent: string | undefined,
): CSSProperties {
  const colors = accent ? [accent, accent] : badgeColors(def, data);
  const lightest = colors[0] ?? "#000000";
  const dark = colors !== SPECTRUM && readableTextOn(lightest) === "#000000" && isBright(lightest);
  return {
    background: gradient(colors),
    color: dark ? DARK_TEXT : "#ffffff",
    textShadow: dark ? undefined : "0 1px 2px rgb(0 0 0 / 0.45)",
    ...(colors === PLAIN
      ? { outline: "1px solid rgb(255 255 255 / 0.25)", outlineOffset: -1 }
      : {}),
  };
}

// White text reads better than black on these saturated fills until they get
// as light as the gold and the comedy yellow.
function isBright(hex: string): boolean {
  const channel = (start: number) => Number.parseInt(hex.slice(start, start + 2), 16) || 0;
  return 0.299 * channel(1) + 0.587 * channel(3) + 0.114 * channel(5) > 190;
}

/** The icon a badge leads with: sound, ratings, runtime and genre have one, format marks are text. */
export function colorBadgeIcon(def: OverlayDef, icon: OverlayIconId | null): OverlayIconId | null {
  switch (def.id) {
    case "audio":
    case "audio_channels":
      return "volume";
    case "rating_imdb":
    case "rating_tmdb":
    case "rating_rt":
    case "rating_rt_audience":
      return "star";
    case "genre":
    case "runtime":
    case "multi_audio":
    case "multi_sub":
    case "request_status":
    case "imdb_top_250":
    case "rt_certified_fresh":
      return icon;
    default:
      return null;
  }
}
