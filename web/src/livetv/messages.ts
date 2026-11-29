import { useCallback } from "react";

import { useAppLanguage } from "@/i18n";

/**
 * DavyFlix fork: Live TV text. The shared catalogs in `src/locales/` are
 * generated from Silo's translation repository and overwritten on every sync,
 * so the fork's own feature keeps its text here, in Dutch and English. Dutch
 * is used when the interface language is Dutch, English otherwise.
 */
const en = {
  "nav.liveTv": "Live TV",
  "page.title": "Live TV",
  "page.subtitle": "Your own IPTV channels with the TV guide.",
  "page.search": "Search channels or programmes",
  "page.allCategories": "All categories",
  "page.allRegions": "All",
  "page.channels": "{count} channels",
  "page.noChannels": "No channels match your filters.",
  "page.loadError": "Your channels could not be loaded.",
  "page.retry": "Try again",
  "favorites.filter": "Favourites ({count})",
  "favorites.add": "Add {name} to favourites",
  "favorites.remove": "Remove {name} from favourites",
  "favorites.empty": "No favourites yet. Tap the heart next to a channel to add it.",
  "favorites.failed": "Could not save the favourite",
  "setup.title": "Set up Live TV",
  "setup.body":
    "Add your own IPTV subscription (Xtream Codes or an M3U playlist) to watch live channels here. Every profile uses its own login, so streams are never shared.",
  "setup.action": "Add IPTV provider",
  "player.close": "Close player",
  "player.error": "This channel could not be played.",
  "player.retry": "Retry",
  "player.loading": "Tuning in…",
  "player.reconnecting": "Reconnecting…",
  "player.openExternal": "Open in external player",
  "player.copied": "Stream link copied",
  "guide.noProgrammes": "No programmes",
  "guide.now": "Now",
  "settings.title": "Live TV",
  "settings.description": "Your own IPTV provider for Live TV",
  "settings.subtitle":
    "Connect your own IPTV subscription. The login is stored encrypted and is only used for this profile: other profiles never see your channels or share your connections.",
  "settings.kind": "Provider type",
  "settings.kind.xtream": "Xtream Codes",
  "settings.kind.m3u": "M3U playlist",
  "settings.serverUrl": "Server URL",
  "settings.serverUrl.help": "For example http://provider.example:8080",
  "settings.username": "Username",
  "settings.password": "Password",
  "settings.password.keep": "Leave empty to keep the saved password",
  "settings.m3uUrl": "M3U URL",
  "settings.m3uUrl.keep": "Saved ({host}). Leave empty to keep it.",
  "settings.xmltvUrl": "XMLTV guide URL (optional)",
  "settings.xmltvUrl.help": "Leave empty to use the provider's own guide. Saved: {host}.",
  "settings.xmltvUrl.helpEmpty": "Leave empty to use the provider's own guide.",
  "settings.clearXmltv": "Use the provider's guide",
  "settings.save": "Save",
  "settings.saving": "Saving…",
  "settings.test": "Test connection",
  "settings.testing": "Testing…",
  "settings.remove": "Remove provider",
  "settings.removeConfirm": "Remove your IPTV provider from this profile?",
  "settings.saved": "IPTV provider saved",
  "settings.removed": "IPTV provider removed",
  "settings.saveFailed": "Could not save the IPTV provider",
  "settings.testOk": "Connection works",
  "settings.testSummary": "{channels} live channels in {categories} categories",
  "settings.testFailed": "Connection failed",
  "settings.account.status": "Status: {status}",
  "settings.account.expires": "Expires: {date}",
  "settings.account.connections": "Connections: {active} of {max} in use",
  "settings.goToLiveTv": "Open Live TV",
  "settings.updated": "Last changed {date}",
} as const;

export type LiveTvTextKey = keyof typeof en;

const nl: Record<LiveTvTextKey, string> = {
  "nav.liveTv": "Live TV",
  "page.title": "Live TV",
  "page.subtitle": "Je eigen IPTV-zenders met de tv-gids.",
  "page.search": "Zoek zenders of programma's",
  "page.allCategories": "Alle categorieën",
  "page.allRegions": "Alle",
  "page.channels": "{count} zenders",
  "page.noChannels": "Geen zenders gevonden met deze filters.",
  "page.loadError": "Je zenders konden niet worden geladen.",
  "page.retry": "Opnieuw proberen",
  "favorites.filter": "Favorieten ({count})",
  "favorites.add": "{name} toevoegen aan favorieten",
  "favorites.remove": "{name} verwijderen uit favorieten",
  "favorites.empty":
    "Nog geen favorieten. Tik op het hartje bij een zender om er een toe te voegen.",
  "favorites.failed": "Favoriet opslaan lukt niet",
  "setup.title": "Live TV instellen",
  "setup.body":
    "Voeg je eigen IPTV-abonnement toe (Xtream Codes of een M3U-afspeellijst) om hier live zenders te kijken. Elk profiel gebruikt zijn eigen login, dus streams worden nooit gedeeld.",
  "setup.action": "IPTV-provider toevoegen",
  "player.close": "Speler sluiten",
  "player.error": "Deze zender kon niet worden afgespeeld.",
  "player.retry": "Opnieuw",
  "player.loading": "Afstemmen…",
  "player.reconnecting": "Opnieuw verbinden…",
  "player.openExternal": "Openen in externe speler",
  "player.copied": "Streamlink gekopieerd",
  "guide.noProgrammes": "Geen programma's",
  "guide.now": "Nu",
  "settings.title": "Live TV",
  "settings.description": "Je eigen IPTV-provider voor Live TV",
  "settings.subtitle":
    "Koppel je eigen IPTV-abonnement. De login wordt versleuteld opgeslagen en alleen voor dit profiel gebruikt: andere profielen zien je zenders niet en delen je verbindingen niet.",
  "settings.kind": "Type provider",
  "settings.kind.xtream": "Xtream Codes",
  "settings.kind.m3u": "M3U-afspeellijst",
  "settings.serverUrl": "Server-URL",
  "settings.serverUrl.help": "Bijvoorbeeld http://provider.example:8080",
  "settings.username": "Gebruikersnaam",
  "settings.password": "Wachtwoord",
  "settings.password.keep": "Laat leeg om het opgeslagen wachtwoord te houden",
  "settings.m3uUrl": "M3U-URL",
  "settings.m3uUrl.keep": "Opgeslagen ({host}). Laat leeg om deze te houden.",
  "settings.xmltvUrl": "XMLTV-gids-URL (optioneel)",
  "settings.xmltvUrl.help":
    "Laat leeg om de gids van de provider te gebruiken. Opgeslagen: {host}.",
  "settings.xmltvUrl.helpEmpty": "Laat leeg om de gids van de provider te gebruiken.",
  "settings.clearXmltv": "Gids van de provider gebruiken",
  "settings.save": "Opslaan",
  "settings.saving": "Opslaan…",
  "settings.test": "Verbinding testen",
  "settings.testing": "Testen…",
  "settings.remove": "Provider verwijderen",
  "settings.removeConfirm": "Je IPTV-provider van dit profiel verwijderen?",
  "settings.saved": "IPTV-provider opgeslagen",
  "settings.removed": "IPTV-provider verwijderd",
  "settings.saveFailed": "IPTV-provider kon niet worden opgeslagen",
  "settings.testOk": "Verbinding werkt",
  "settings.testSummary": "{channels} live zenders in {categories} categorieën",
  "settings.testFailed": "Verbinding mislukt",
  "settings.account.status": "Status: {status}",
  "settings.account.expires": "Verloopt: {date}",
  "settings.account.connections": "Verbindingen: {active} van {max} in gebruik",
  "settings.goToLiveTv": "Live TV openen",
  "settings.updated": "Laatst gewijzigd {date}",
};

export type LiveTvText = (key: LiveTvTextKey, values?: Record<string, string | number>) => string;

function format(template: string, values?: Record<string, string | number>): string {
  if (!values) return template;
  return template.replace(/\{(\w+)\}/g, (match, name: string) =>
    name in values ? String(values[name]) : match,
  );
}

/** Live TV text in the interface language; re-renders on a language change. */
export function useLiveTvText(): LiveTvText {
  const language = useAppLanguage();
  const dutch = language.toLowerCase().startsWith("nl");
  return useCallback((key, values) => format((dutch ? nl : en)[key], values), [dutch]);
}

/** The same text outside React (settings navigation is built in plain code). */
export function liveTvText(language: string, key: LiveTvTextKey): string {
  return (language.toLowerCase().startsWith("nl") ? nl : en)[key];
}
