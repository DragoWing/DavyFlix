import { appLanguage } from "@/lib/appLocale";
import type { OverlayDef } from "@/lib/overlays/types";

const dutch = () => appLanguage().startsWith("nl");

/**
 * DavyFlix: a title no source offers a stream of (internal/davyflixstreams on
 * the server). It takes the place of the quality badges, which the server then
 * leaves out. The Android apps draw the same badge (`OverlayRegistry.kt`).
 */
export const UNAVAILABLE_OVERLAY: OverlayDef = {
  id: "davyflix_unavailable",
  category: "ribbons",
  get label() {
    return dutch() ? "Niet beschikbaar" : "Not available";
  },
  get description() {
    return dutch()
      ? "Er is nergens een stream gevonden om deze titel af te spelen"
      : "No source has a stream to play this title";
  },
  defaultPosition: "top-left",
  defaultEnabled: true,
  iconCapable: false,
  getValue: (d) => (d.davyflix_unavailable ? UNAVAILABLE_OVERLAY.label : null),
};

/** The line on the title page of such a title. */
export function unavailableNote(type: string | undefined): string {
  if (dutch()) {
    return `Niet beschikbaar: er is geen stream van deze ${
      type === "series" ? "serie" : type === "episode" ? "aflevering" : "film"
    } gevonden. DavyFlix blijft af en toe zoeken.`;
  }
  return `Not available: no stream of this ${
    type === "series" ? "show" : type === "episode" ? "episode" : "movie"
  } was found. DavyFlix keeps looking now and then.`;
}
