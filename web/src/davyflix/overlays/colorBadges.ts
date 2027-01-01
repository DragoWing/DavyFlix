import type { CSSProperties } from "react";

import { appLanguage } from "@/lib/appLocale";
import { contrastRatio, readableTextOn } from "@/lib/overlays/style";
import type { OverlayData, OverlayDef, OverlayIconId, OverlayPreset } from "@/lib/overlays/types";

import { genreStyle } from "./genreStyle";

/** DavyFlix's own styles paint each badge by what it shows. */
export function isDavyflixStyle(preset: OverlayPreset): boolean {
  return preset.id === "color" || preset.id === "glass" || preset.id === "clean";
}

/**
 * DavyFlix: the "Color" badge style, and below it "Glass" and "Clean white". Every badge is a gradient that says what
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

/** The "Glass" style: dark badges whose icon sits in a colored square. */
export const GLASS_PRESET: OverlayPreset = {
  ...COLOR_PRESET,
  id: "glass",
  get label() {
    return appLanguage().startsWith("nl") ? "Glas" : "Glass";
  },
  get description() {
    return appLanguage().startsWith("nl")
      ? "Donkere badges onder elkaar, met een gekleurd vlak achter het icoon."
      : "Dark badges below each other, with a colored square behind the icon.";
  },
  fontWeight: 700,
  badgeClass: "rounded-lg px-2 py-1 text-xs font-bold leading-none",
  badgeStyle: () => ({
    background: `linear-gradient(90deg, ${GLASS_GOLD} 0 0.6rem, ${GLASS_FILL} 0)`,
    color: "#ffffff",
    paddingInlineStart: "1rem",
  }),
  paddingInline: 6,
  borderRadius: 8,
  iconSize: 12,
  // The square already ends one padding after the icon.
  iconGap: 6,
};

/** The "Clean white" style: outlined badges of one width, the genre across the bottom. */
export const CLEAN_PRESET: OverlayPreset = {
  ...COLOR_PRESET,
  id: "clean",
  get label() {
    return appLanguage().startsWith("nl") ? "Strak wit" : "Clean white";
  },
  get description() {
    return appLanguage().startsWith("nl")
      ? "Witte badges van dezelfde breedte, met het genre in kleur onderaan de poster."
      : "White badges of one width, with the genre in color along the bottom of the poster.";
  },
  fontWeight: 700,
  badgeClass: "rounded px-2 py-1 text-xs font-bold leading-none",
  badgeStyle: () => ({ background: "#ffffff", color: CLEAN_TEXT }),
  fontSize: 11,
  paddingInline: 6,
  borderRadius: 5,
  boxShadow: undefined,
  iconSize: 11,
  iconGap: 4,
  accentStrategy: "text",
};

/** On a poster a corner holds one badge more than in the other styles. */
export const DAVYFLIX_BADGES_PER_CORNER = 4;

const GLASS_GOLD = "#d9a227";
const GLASS_FILL = "rgba(13, 15, 20, 0.8)";
const CLEAN_TEXT = "#0b0d12";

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
    case "davyflix_unavailable":
      return STATUS_COLORS.Cancelled ?? PLAIN;
    case "show_status":
      return STATUS_COLORS[def.getValueKey?.(data) ?? ""] ?? PLAIN;
    case "request_status":
    case "availability":
      return STATUS_COLORS.Upcoming ?? PLAIN;
    default:
      return PLAIN;
  }
}

/** How a DavyFlix style paints one badge; `chip` colours the square behind a Glass icon. */
export interface BadgeLook {
  fill: CSSProperties;
  chip?: string;
}

/** A colour the viewer picked for the badge (`accent`) replaces the one it would get. */
export function davyflixBadgeLook(
  preset: OverlayPreset,
  def: OverlayDef,
  data: OverlayData,
  accent: string | undefined,
): BadgeLook {
  if (preset.id === "glass") return glassLook(preset, def, data, accent);
  if (preset.id === "clean") return { fill: cleanFill(preset, def, data, accent) };
  return { fill: colorFill(preset, def, data, accent) };
}

// The least contrast at which the text colour a viewer chose for all badges
// stays. Yellow reads on black but not on gold, so there the badge keeps its own.
const TEXT_CONTRAST = 3;

function chosenText(preset: OverlayPreset, behind: readonly string[]): string | undefined {
  const text = preset.valueFillText;
  if (!text) return undefined;
  return behind.every((color) => contrastRatio(text, color) >= TEXT_CONTRAST) ? text : undefined;
}

function colorFill(
  preset: OverlayPreset,
  def: OverlayDef,
  data: OverlayData,
  accent: string | undefined,
): CSSProperties {
  const colors = accent ? [accent, accent] : badgeColors(def, data);
  const lightest = colors[0] ?? "#000000";
  const dark = colors !== SPECTRUM && readableTextOn(lightest) === "#000000" && isBright(lightest);
  const chosen = chosenText(preset, colors === PLAIN ? ["#000000"] : colors);
  return {
    background: gradient(colors),
    color: chosen ?? (dark ? DARK_TEXT : "#ffffff"),
    textShadow: dark ? undefined : "0 1px 2px rgb(0 0 0 / 0.45)",
    ...(colors === PLAIN
      ? { outline: "1px solid rgb(255 255 255 / 0.25)", outlineOffset: -1 }
      : {}),
  };
}

function glassLook(
  preset: OverlayPreset,
  def: OverlayDef,
  data: OverlayData,
  accent: string | undefined,
): BadgeLook {
  return {
    fill: {
      background: GLASS_FILL,
      color: chosenText(preset, ["#0d0f14"]) ?? "#ffffff",
      outline: "1px solid rgb(255 255 255 / 0.16)",
      outlineOffset: -1,
    },
    chip: accent ?? chipColor(def, data),
  };
}

function chipColor(def: OverlayDef, data: OverlayData): string {
  switch (def.id) {
    case "hdr":
      return "#a052f5";
    case "audio":
    case "audio_channels":
    case "multi_audio":
    case "multi_sub":
      return "#2f8cf0";
  }
  const colors = badgeColors(def, data);
  return colors === PLAIN ? "#64748b" : (colors[1] ?? "#64748b");
}

function cleanFill(
  preset: OverlayPreset,
  def: OverlayDef,
  data: OverlayData,
  accent: string | undefined,
): CSSProperties {
  const oneWidth = { minWidth: "4.8em", justifyContent: "center" };
  if (def.id.startsWith("resolution")) {
    const fill = accent ?? "#ffffff";
    return {
      ...oneWidth,
      background: fill,
      color:
        chosenText(preset, [fill]) ?? (readableTextOn(fill) === "#000000" ? CLEAN_TEXT : "#ffffff"),
    };
  }
  const color =
    accent ??
    (def.id === "genre"
      ? genreStyle(data.genre).colors[0]
      : (chosenText(preset, ["#000000"]) ?? "#ffffff"));
  return {
    ...oneWidth,
    background: "rgba(0, 0, 0, 0.55)",
    color,
    outline: `1px solid ${def.id === "genre" ? color : "rgb(255 255 255 / 0.7)"}`,
    outlineOffset: -1,
  };
}

// White text reads better than black on these saturated fills until they get
// as light as the gold and the comedy yellow.
function isBright(hex: string): boolean {
  const channel = (start: number) => Number.parseInt(hex.slice(start, start + 2), 16) || 0;
  return 0.299 * channel(1) + 0.587 * channel(3) + 0.114 * channel(5) > 190;
}

/** The icon a badge leads with: sound, ratings, runtime and genre have one, format marks are text. */
export function davyflixBadgeIcon(
  preset: OverlayPreset,
  def: OverlayDef,
  icon: OverlayIconId | null,
): OverlayIconId | null {
  if (preset.id === "glass") return glassIcon(def, icon);
  if (preset.id === "clean" && def.id !== "genre" && !def.id.startsWith("rating_")) return null;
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

// A Glass badge always has a square, so format marks get an icon too.
function glassIcon(def: OverlayDef, icon: OverlayIconId | null): OverlayIconId {
  switch (def.id) {
    case "resolution":
    case "resolution_hdr":
    case "resolution_hdr_audio":
      return "monitor";
    case "hdr":
      return "sparkles";
    case "audio":
    case "audio_channels":
      return "volume";
    case "video_codec":
    case "container":
    case "release_type":
    case "edition":
      return "film";
    case "year":
      return "calendar";
    default:
      return def.id.startsWith("rating_") ? "star" : (icon ?? "tv");
  }
}
