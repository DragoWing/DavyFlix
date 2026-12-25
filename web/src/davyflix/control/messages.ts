import { useCallback } from "react";

import { useAppLanguage } from "@/i18n";

/**
 * DavyFlix Control's text, in Dutch and English. It lives here because
 * `src/locales/` is overwritten on every upstream sync. Dutch is used when the
 * interface is Dutch, English otherwise.
 */
const en = {
  title: "DavyFlix Control",
  subtitle: "See what plays where, and control it from here.",
  devices: "Devices",
  playingNow: "Playing now",
  readyDevices: "Ready to play",
  thisDevice: "This device",
  nothingPlaying: "Nothing is playing right now.",
  noDevices:
    "Open DavyFlix on a TV, phone, tablet or browser with this profile and it shows up here.",
  unavailable: "DavyFlix Control is not available yet. The server needs Redis for it.",
  paused: "Paused",
  playing: "Playing",
  playOn: "Play on",
  playOnHint: "Tick the screens to play on. Playback stops here once you switch off “This device”.",
  allTvs: "Play on all TVs",
  apply: "Done",
  groups: "Device groups",
  saveGroup: "Save as group",
  groupName: "Name, for example Living room and bedroom",
  save: "Save",
  cancel: "Cancel",
  deleteGroup: "Delete group {name}",
  playGroup: "Play on {name}",
  offline: "off",
  remote: "Remote",
  close: "Close",
  back: "Back",
  play: "Play",
  pause: "Pause",
  back10: "Back 10 seconds",
  forward30: "Forward 30 seconds",
  position: "Position",
  volume: "Volume",
  mute: "Mute",
  unmute: "Unmute",
  speed: "Speed",
  quality: "Quality",
  audio: "Audio",
  subtitles: "Subtitles",
  off: "Off",
  stopScreen: "Stop",
  stopAll: "Stop on all screens",
  speedGroup: "Speed is fixed while screens play together.",
  playHere: "Play here",
  chooseScreens: "Choose screens",
  requestTitle: "Play here?",
  requestBody: "{name} wants to continue playing on this device.",
  requestAnother: "Another device",
  requestYes: "Play here",
  requestNo: "No",
  requestRemember: "Remember my choice for this device",
  busy: "{action}…",
  connecting: "Connecting",
  failed: "That did not work",
  "reason.version_unsupported":
    "That screen cannot play this version. Choose another version and try again.",
  "reason.stream_limit_reached": "Your account's limit for simultaneous streams has been reached.",
  "reason.declined": "The other device said no.",
  "reason.timeout": "The other device did not answer.",
  skipped: "Not on: {names}",
  conflict: "Something just changed on that screen. Try again.",
} as const;

export type ControlTextKey = keyof typeof en;

const nl: Record<ControlTextKey, string> = {
  title: "DavyFlix Control",
  subtitle: "Zie wat waar speelt en bedien het hier.",
  devices: "Apparaten",
  playingNow: "Speelt nu",
  readyDevices: "Klaar om af te spelen",
  thisDevice: "Dit apparaat",
  nothingPlaying: "Er speelt nu niets.",
  noDevices:
    "Open DavyFlix op een tv, telefoon, tablet of browser met dit profiel, dan verschijnt hij hier.",
  unavailable: "DavyFlix Control is nog niet beschikbaar. De server heeft er Redis voor nodig.",
  paused: "Gepauzeerd",
  playing: "Speelt af",
  playOn: "Afspelen op",
  playOnHint: "Vink de schermen aan. Hier stopt het afspelen pas als je “Dit apparaat” uitzet.",
  allTvs: "Afspelen op alle tv's",
  apply: "Klaar",
  groups: "Apparaatgroepen",
  saveGroup: "Opslaan als groep",
  groupName: "Naam, bijvoorbeeld Woonkamer en slaapkamer",
  save: "Opslaan",
  cancel: "Annuleren",
  deleteGroup: "Groep {name} verwijderen",
  playGroup: "Afspelen op {name}",
  offline: "uit",
  remote: "Afstandsbediening",
  close: "Sluiten",
  back: "Terug",
  play: "Afspelen",
  pause: "Pauzeren",
  back10: "10 seconden terug",
  forward30: "30 seconden vooruit",
  position: "Positie",
  volume: "Volume",
  mute: "Geluid uit",
  unmute: "Geluid aan",
  speed: "Snelheid",
  quality: "Kwaliteit",
  audio: "Audio",
  subtitles: "Ondertitels",
  off: "Uit",
  stopScreen: "Stoppen",
  stopAll: "Op alle schermen stoppen",
  speedGroup: "De snelheid staat vast zolang schermen samen afspelen.",
  playHere: "Hier afspelen",
  chooseScreens: "Schermen kiezen",
  requestTitle: "Hier afspelen?",
  requestBody: "{name} wil verder afspelen op dit apparaat.",
  requestAnother: "Een ander apparaat",
  requestYes: "Hier afspelen",
  requestNo: "Nee",
  requestRemember: "Onthoud mijn keuze voor dit apparaat",
  busy: "{action}…",
  connecting: "Verbinden",
  failed: "Dat lukte niet",
  "reason.version_unsupported":
    "Dat scherm kan deze versie niet afspelen. Kies een andere versie en probeer het opnieuw.",
  "reason.stream_limit_reached": "Je account zit aan het maximale aantal streams tegelijk.",
  "reason.declined": "Het andere apparaat zei nee.",
  "reason.timeout": "Het andere apparaat gaf geen antwoord.",
  skipped: "Niet op: {names}",
  conflict: "Er veranderde net iets op dat scherm. Probeer het opnieuw.",
};

export type ControlText = (key: ControlTextKey, values?: Record<string, string>) => string;

export function useControlText(): ControlText {
  const dutch = useAppLanguage().toLowerCase().startsWith("nl");
  return useCallback(
    (key, values) =>
      (dutch ? nl : en)[key].replace(
        /\{(\w+)\}/g,
        (whole, name: string) => values?.[name] ?? whole,
      ),
    [dutch],
  );
}
