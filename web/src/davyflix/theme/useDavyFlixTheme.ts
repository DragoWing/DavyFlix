import { useCallback, useSyncExternalStore } from "react";
import { toast } from "sonner";

import { useSetSettingValue } from "@/hooks/queries/settingValues";
import { useAppLanguage } from "@/i18n";
import { SETTING_KEYS } from "@/lib/settingsContract";

import { setState, snapshot, state, subscribe, writeCache } from "./themeStore";
import { applyDavyFlixThemeToDOM, type DavyFlixThemeId } from "./themes";

/** The theme on screen and a setter that saves it for the active profile. */
export function useDavyFlixTheme() {
  const current = useSyncExternalStore(subscribe, snapshot, snapshot);
  const dutch = useAppLanguage().toLowerCase().startsWith("nl");
  const { mutate } = useSetSettingValue();

  const setTheme = useCallback(
    (next: DavyFlixThemeId) => {
      const { theme: previous, owner } = state;
      writeCache(owner, next);
      applyDavyFlixThemeToDOM(next);
      setState({ theme: next, optimistic: next });
      if (owner === null) return;
      mutate(
        { key: SETTING_KEYS.UI_DAVYFLIX_THEME, value: next, identity: { scope: "profile" } },
        {
          onError: () => {
            writeCache(owner, previous);
            applyDavyFlixThemeToDOM(previous);
            setState({ theme: previous, optimistic: null });
            toast.error(
              dutch ? "Thema kon niet worden opgeslagen." : "The theme could not be saved.",
            );
          },
        },
      );
    },
    [dutch, mutate],
  );

  return { theme: current.theme, setTheme, canSave: current.owner !== null };
}
