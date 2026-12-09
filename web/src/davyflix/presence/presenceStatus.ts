/**
 * DavyFlix fork: the readable browsing status the web client reports to the
 * server (see DavyFlixPresenceSync and CLAUDE.md, "Live online- en
 * bladerstatus"). Labels are Dutch, like the Android apps', because the admin
 * reads them as is.
 */

export type PresenceActivity =
  | "home"
  | "browse"
  | "detail"
  | "search"
  | "watching"
  | "live_tv"
  | "settings"
  | "profiles"
  | "admin"
  | "other";

export interface PresenceStatus {
  activity: PresenceActivity;
  label: string;
  title?: string;
  itemId?: string;
}

/** What a player reports while it is open: it outranks the route. */
export interface PresenceWatching {
  title: string;
  /** Series context, shown as S01E03. */
  season?: number | null;
  episode?: number | null;
  /** Live TV channel instead of a catalog item. */
  live?: boolean;
  itemId?: string;
}

function pad(n: number): string {
  return String(n).padStart(2, "0");
}

/** "Kijkt nu: American Horror Story S01E03" or "Kijkt nu live: NPO 1". */
export function watchingStatus(w: PresenceWatching): PresenceStatus {
  const title = w.title.trim();
  const episode =
    w.season != null && w.episode != null ? ` S${pad(w.season)}E${pad(w.episode)}` : "";
  const shown = `${title}${episode}`.trim();
  if (w.live) {
    return {
      activity: "live_tv",
      label: shown ? `Kijkt nu live: ${shown}` : "Kijkt Live TV",
      title: shown || undefined,
    };
  }
  return {
    activity: "watching",
    label: shown ? `Kijkt nu: ${shown}` : "Kijkt nu een video",
    title: shown || undefined,
    itemId: w.itemId,
  };
}

const ADMIN_PAGES: Record<string, string> = {
  users: "Gebruikers",
  libraries: "Bibliotheken",
  settings: "Instellingen",
  insights: "Insights",
  logs: "Logs",
  tasks: "Taken",
  history: "Afspeelgeschiedenis",
  devices: "Apparaten",
  plugins: "Plugins",
  requests: "Verzoeken",
  subtitles: "Ondertitels",
  nodes: "Nodes",
};

/**
 * The status for a route. `pageLabel` is the page's own document title
 * (without the server name), which names the item, person, library or search
 * the page shows.
 */
export function presenceFromLocation(
  pathname: string,
  search: string,
  pageLabel: string | null,
): PresenceStatus {
  const segments = pathname.split("/").filter(Boolean);
  const first = segments[0] ?? "";
  const label = pageLabel?.trim() || "";
  const params = new URLSearchParams(search);

  switch (first) {
    case "":
      return { activity: "home", label: "Op het startscherm" };
    case "item":
    case "title":
    case "person":
      return label
        ? {
            activity: "detail",
            label: `Bekijkt details van: ${label}`,
            title: label,
            itemId: first === "item" ? segments[1] : undefined,
          }
        : { activity: "detail", label: "Bekijkt details" };
    case "requests":
      if (segments.length >= 3 && segments[1] !== "discover" && segments[1] !== "browse") {
        return label
          ? { activity: "detail", label: `Bekijkt details van: ${label}`, title: label }
          : { activity: "detail", label: "Bekijkt details" };
      }
      return { activity: "browse", label: "Bladert door Verzoeken" };
    case "catalog":
    case "search": {
      const q = params.get("q")?.trim();
      if (q) return { activity: "search", label: `Zoekt naar: "${q}"`, title: q };
      if (first === "search") return { activity: "search", label: "Zoekt" };
      return {
        activity: "browse",
        label: label ? `Bladert door ${label}` : "Bladert door de catalogus",
        title: label || undefined,
      };
    }
    case "library":
    case "box-sets":
    case "collections":
      return label
        ? { activity: "browse", label: `Bladert door ${label}`, title: label }
        : { activity: "browse", label: "Bladert door de bibliotheek" };
    case "live-tv":
      return { activity: "live_tv", label: "Bladert door Live TV-gids" };
    case "watch":
      return {
        activity: "watching",
        label: label ? `Kijkt nu: ${label}` : "Kijkt nu een video",
        title: label || undefined,
        itemId: segments[1],
      };
    case "calendar":
      return { activity: "browse", label: "Bekijkt de agenda" };
    case "recommendations":
      return { activity: "browse", label: "Bladert door Voor jou" };
    case "favorites":
      return { activity: "browse", label: "Bekijkt favorieten" };
    case "watchlist":
      return { activity: "browse", label: "Bekijkt de kijklijst" };
    case "history":
      return { activity: "browse", label: "Bekijkt de kijkgeschiedenis" };
    case "rooms":
      return { activity: "other", label: "In een Watch Party" };
    case "reader":
      return { activity: "other", label: label ? `Leest: ${label}` : "Leest een boek" };
    case "settings":
      return { activity: "settings", label: "In de instellingen" };
    case "profiles":
    case "household-setup":
      return { activity: "profiles", label: "Kiest een profiel" };
    case "admin": {
      const page = ADMIN_PAGES[segments[1] ?? ""];
      return {
        activity: "admin",
        label: segments[1] ? `In Admin: ${page ?? label ?? segments[1]}` : "In het Admin-dashboard",
      };
    }
    case "notifications":
      return { activity: "other", label: "Bekijkt meldingen" };
    default:
      return { activity: "other", label: label ? `Op de pagina: ${label}` : "Op de website" };
  }
}
