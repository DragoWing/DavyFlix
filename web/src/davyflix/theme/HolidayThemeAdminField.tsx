import { useEffect, useRef } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { SettingField } from "@/pages/admin-settings/SettingField";
import { themeKeys } from "@/hooks/queries/keys";
import { useAppLanguage } from "@/i18n";

import { DAVYFLIX_HOLIDAY_SETTING, DAVYFLIX_HOLIDAYS, parseHolidayMode } from "./holidays";

interface HolidayForm {
  getValue: (key: string) => string;
  setValue: (key: string, value: string) => void;
  isDirty: (key: string) => boolean;
}

/**
 * DavyFlix fork: Admin → Appearance → holiday themes. Auto follows the
 * calendar, Off never shows one, and choosing a holiday forces it on for
 * everyone right away, to try it out. Staged like the page's other fields
 * and saved by its SaveBar; after a save every open client picks it up on its
 * next check (this browser at once).
 */
export function HolidayThemeAdminField({ form }: { form: HolidayForm }) {
  const dutch = useAppLanguage().toLowerCase().startsWith("nl");
  const queryClient = useQueryClient();
  const dirty = form.isDirty(DAVYFLIX_HOLIDAY_SETTING);
  const value = parseHolidayMode(form.getValue(DAVYFLIX_HOLIDAY_SETTING));

  // Once a change is saved, refresh the holiday on this browser straight away.
  const saved = useRef(value);
  useEffect(() => {
    if (dirty || saved.current === value) return;
    saved.current = value;
    void queryClient.invalidateQueries({ queryKey: themeKeys.branding() });
  }, [dirty, value, queryClient]);

  const windows = DAVYFLIX_HOLIDAYS.map(
    (info) => `${dutch ? info.name.nl : info.name.en} ${dutch ? info.window.nl : info.window.en}`,
  ).join("; ");

  return (
    <SettingField
      label={dutch ? "Feestdag-thema's" : "Holiday themes"}
      dirty={dirty}
      type="select"
      description={
        dutch
          ? `Automatisch zet voor iedereen het feestdag-thema aan op de datum (${windows}) en gaat daarna terug naar het eigen thema van elk profiel. Kies een feestdag om hem nu te testen.`
          : `Automatic turns the holiday theme on for everyone by date (${windows}), then goes back to each profile's own theme. Choose a holiday to try it now.`
      }
      options={[
        { value: "auto", label: dutch ? "Automatisch (op datum)" : "Automatic (by date)" },
        { value: "off", label: dutch ? "Uit" : "Off" },
        ...DAVYFLIX_HOLIDAYS.map((info) => ({
          value: info.id,
          label: `${dutch ? "Nu forceren" : "Force now"}: ${dutch ? info.name.nl : info.name.en}`,
        })),
      ]}
      value={value}
      onChange={(next) => form.setValue(DAVYFLIX_HOLIDAY_SETTING, next)}
    />
  );
}
