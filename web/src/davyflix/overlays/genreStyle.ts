import type { OverlayIconId } from "@/lib/overlays/types";

export interface GenreStyle {
  icon: OverlayIconId;
  /** The gradient's two colours in the Color badge style. */
  colors: readonly [string, string];
}

// Titles carry their genre in the metadata language, so each row matches the
// English and Dutch names. First match wins: "Sci-Fi & Fantasy" is science
// fiction and "Action & Adventure" is action. The Android apps have the same
// table (`DavyFlixColorBadges.kt`); change them together.
const GENRE_STYLES: readonly (readonly [RegExp, GenreStyle])[] = [
  [/sci-?fi|science.?fiction/, { icon: "orbit", colors: ["#35c8ff", "#2d5bff"] }],
  [/horror|griezel/, { icon: "ghost", colors: ["#ff4d5e", "#8d0f2c"] }],
  [/action|actie/, { icon: "zap", colors: ["#ff6a3d", "#c81e1e"] }],
  [/adventure|avontuur/, { icon: "compass", colors: ["#ff9a3d", "#d8501b"] }],
  [/anima/, { icon: "sparkles", colors: ["#ff7ad1", "#a23bff"] }],
  [/comedy|komedie/, { icon: "laugh", colors: ["#ffd54a", "#ff9f1a"] }],
  [/crime|misdaad/, { icon: "search", colors: ["#7c8aa5", "#323c52"] }],
  [/documenta/, { icon: "book-open", colors: ["#3ecf8e", "#0f7a5a"] }],
  [/kids|kinder|family|familie/, { icon: "users", colors: ["#5fdc7a", "#16964a"] }],
  [/fantas/, { icon: "wand", colors: ["#b06cff", "#5a2bd6"] }],
  [/histor|geschiedenis/, { icon: "landmark", colors: ["#d1a673", "#7a5230"] }],
  [/music|muziek/, { icon: "music", colors: ["#ff5fa2", "#c2185b"] }],
  [/myster/, { icon: "puzzle", colors: ["#6d7bff", "#2f2a8f"] }],
  [/roman/, { icon: "heart", colors: ["#ff7a93", "#d81e5b"] }],
  [/thriller/, { icon: "flame", colors: ["#ff5a36", "#6e1423"] }],
  [/\bwar\b|oorlog/, { icon: "swords", colors: ["#9aa36a", "#4d5630"] }],
  [/western/, { icon: "star", colors: ["#e0a04a", "#8f4f1c"] }],
  [/drama|soap/, { icon: "drama", colors: ["#4f8cff", "#5b2bb8"] }],
  [/talk|reality|news|nieuws/, { icon: "tv", colors: ["#2fd3d8", "#0a7ca4"] }],
];

const OTHER_GENRE: GenreStyle = { icon: "film", colors: ["#64748b", "#334155"] };

export function genreStyle(genre: string | undefined): GenreStyle {
  const name = (genre ?? "").toLowerCase();
  return GENRE_STYLES.find(([pattern]) => pattern.test(name))?.[1] ?? OTHER_GENRE;
}
