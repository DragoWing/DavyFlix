import { useCallback } from "react";

import { useAppLanguage } from "@/i18n";

/**
 * DavyFlix: text for live rows in Playback History, in Dutch and English. It
 * lives here because `src/locales/` is overwritten on every upstream sync.
 */
const en = {
  playing: "Playing",
  paused: "Paused",
  now: "Now",
  silent: "No signal for {minutes} min",
  silentHint: "The player stopped reporting. The device is off or lost its connection.",
  live: "Live",
  liveHint: "This is on a Live channel. The viewer did not pick this title.",
};

const nl: typeof en = {
  playing: "Speelt nu",
  paused: "Gepauzeerd",
  now: "Nu bezig",
  silent: "Al {minutes} min geen signaal",
  silentHint: "De speler meldt zich niet meer. Het apparaat is uit of de verbinding is weg.",
  live: "Live",
  liveHint: "Dit is op een Live-zender. De kijker koos deze titel niet zelf.",
};

export function useHistoryText() {
  const dutch = useAppLanguage().toLowerCase().startsWith("nl");
  return useCallback(
    (key: keyof typeof en, values?: Record<string, number>) =>
      (dutch ? nl : en)[key].replace(/\{(\w+)\}/g, (whole, name: string) =>
        String(values?.[name] ?? whole),
      ),
    [dutch],
  );
}
