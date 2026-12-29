import type { MessageFormatElement } from "react-intl";

/**
 * DavyFlix fork: requests go to the virtual library, which never downloads.
 * A queued request waits until the title is out for home viewing (digital
 * release), then the library adds it by itself. The generated catalogs in
 * `src/locales/` talk about downloads and "the download automation", and are
 * overwritten on every sync, so this replaces those messages when a catalog
 * loads. English and Dutch only; other languages keep the upstream wording.
 * The Android apps use the same words (`davyflix/updater-res` there).
 *
 * Also the text of the Returning Shows row, which lists watched series that are
 * still returning, not ones that just got a season.
 */

type Part = string | { arg: string };

function message(...parts: Part[]): MessageFormatElement[] {
  return parts.map((part) =>
    typeof part === "string" ? { type: 0, value: part } : { type: 1, value: part.arg },
  ) as MessageFormatElement[];
}

const WORDING: Record<string, Record<string, MessageFormatElement[]>> = {
  en: {
    "home.recipe.returningShowsDefault.description": message(
      "Shows you've watched that are coming back.",
    ),
    "web.home.rows.describe.ownReturningShows": message("Shows you watched that are coming back"),
    "web.home.rows.describe.returningShows": message(
      "Shows each viewer watched that are coming back",
    ),
    "web.home.rows.kindSentences.returningShows": message(
      "Shows each viewer watched that are coming back.",
    ),
    "web.requests.status.queued": message("Waiting for release"),
    "web.requests.download.waiting": message("Waiting for release"),
    "web.requests.cancel.description": message(
      'Your request for "',
      { arg: "title" },
      '" will be withdrawn.',
    ),
    "web.requests.hub.statusPending": message(
      "Waiting for an admin. You can cancel it until it is approved.",
    ),
    "web.requests.hub.statusApproved": message(
      "Approved, not yet passed to the library. You can still cancel it.",
    ),
    "web.requests.hub.statusProcessing": message(
      "Waiting until the title is out for home viewing. It then appears in the library by itself.",
    ),
    "web.requests.hub.statusCancelled": message("Withdrawn before it reached the library."),
    "web.requests.hub.statusFailed": message(
      "DavyFlix hit an error. You can remove it if nothing was added.",
    ),
  },
  nl: {
    "home.recipe.returningShowsDefault.description": message(
      "Series die je hebt gekeken en die terugkomen.",
    ),
    "web.home.rows.describe.ownReturningShows": message(
      "Series die je hebt gekeken en die terugkomen",
    ),
    "web.home.rows.describe.returningShows": message(
      "Series die een kijker heeft gekeken en die terugkomen",
    ),
    "web.home.rows.kindSentences.returningShows": message(
      "Series die elke kijker heeft gekeken en die terugkomen.",
    ),
    "web.requests.status.queued": message("Wacht op release"),
    "web.requests.download.waiting": message("Wacht op release"),
    "web.requests.cancel.description": message(
      "Je aanvraag voor “",
      { arg: "title" },
      "” wordt ingetrokken.",
    ),
    "web.requests.hub.statusPending": message(
      "Wacht op een beheerder. Je kunt de aanvraag annuleren tot hij is goedgekeurd.",
    ),
    "web.requests.hub.statusApproved": message(
      "Goedgekeurd, nog niet aan de bibliotheek doorgegeven. Je kunt de aanvraag nog annuleren.",
    ),
    "web.requests.hub.statusProcessing": message(
      "Wacht tot de titel thuis te kijken is. Daarna verschijnt hij vanzelf in de bibliotheek.",
    ),
    "web.requests.hub.statusCancelled": message(
      "Ingetrokken voordat de aanvraag de bibliotheek bereikte.",
    ),
    "web.requests.hub.statusFailed": message(
      "DavyFlix liep tegen een fout aan. Je kunt de aanvraag verwijderen als er niets is toegevoegd.",
    ),
  },
};

/** Puts the DavyFlix request wording into a loaded catalog part, for the keys it already has. */
export function applyDavyFlixRequestWording<
  T extends Partial<Record<string, MessageFormatElement[]>>,
>(tag: string, messages: T): T {
  const wording = WORDING[tag.split("-")[0]!];
  if (!wording) return messages;
  const target = messages as Partial<Record<string, MessageFormatElement[]>>;
  for (const [id, elements] of Object.entries(wording)) {
    if (id in target) target[id] = elements;
  }
  return messages;
}
