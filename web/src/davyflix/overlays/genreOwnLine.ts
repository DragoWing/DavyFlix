import type { ResolvedBadge } from "@/components/overlays/overlayBadgeGeometry";

const GENRE_ID = "genre";

/** Where the genre sits among a band strip's marks; the first mark never drops, so 0 needs nothing. */
export function genreMarkIndex(badges: readonly Pick<ResolvedBadge, "def">[]): number {
  return badges.findIndex((badge) => badge.def.id === GENRE_ID);
}

/** Undo {@link putGenreOnOwnLine} before the strip measures its marks again. */
export function resetGenreLine(row: HTMLElement, genre: HTMLElement | undefined) {
  row.style.flexWrap = "";
  row.style.justifyContent = "";
  if (!genre) return;
  genre.style.order = "";
  genre.style.flex = "";
  genre.style.minWidth = "";
  genre.style.justifyContent = "";
  const divider = genre.querySelector<HTMLElement>("[aria-hidden]");
  if (divider) divider.style.display = "";
}

/**
 * DavyFlix: a band strip drops the marks that don't fit, but every poster shows
 * its genre. One that doesn't fit gets a line of its own on the poster side of
 * the strip: above the bottom strip, below the top one. The Android apps do the
 * same (`BandStrip` in `CardOverlays.kt`).
 */
export function putGenreOnOwnLine(row: HTMLElement, genre: HTMLElement, edge: "top" | "bottom") {
  row.style.flexWrap = edge === "bottom" ? "wrap-reverse" : "wrap";
  genre.style.display = "";
  genre.style.order = "1";
  genre.style.flex = "1 1 100%";
  genre.style.minWidth = "0";
  if (edge === "bottom") {
    row.style.justifyContent = "center";
    genre.style.justifyContent = "center";
  }
  const divider = genre.querySelector<HTMLElement>("[aria-hidden]");
  if (divider) divider.style.display = "none";
}
