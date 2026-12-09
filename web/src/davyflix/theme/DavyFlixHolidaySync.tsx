import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";

import { v2 } from "@/api/v2/request";
import { themeKeys } from "@/hooks/queries/keys";

import { HolidayEffects } from "./HolidayEffects";
import {
  activeHoliday,
  applyHolidayToDOM,
  parseHolidayMode,
  readHolidayModeCache,
  setActiveHoliday,
  writeHolidayModeCache,
} from "./holidays";

/** The local date as YYYY-M-D; changes once a day. */
function dayKey(): string {
  const now = new Date();
  return `${now.getFullYear()}-${now.getMonth() + 1}-${now.getDate()}`;
}

/** Re-renders when the local date changes, checked once a minute. */
function useToday(): string {
  const [today, setToday] = useState(dayKey);
  useEffect(() => {
    const timer = window.setInterval(() => setToday(dayKey()), 60_000);
    return () => window.clearInterval(timer);
  }, []);
  return today;
}

/**
 * DavyFlix fork: applies the holiday theme (see holidays.ts) on <html> and
 * draws its light effects. Rendered once in App.tsx, next to
 * DavyFlixThemeSync. The mode comes from the public
 * branding response (`davyflix_holiday_mode`), so the login screen follows it too;
 * the date is the viewer's own, so a holiday starts and ends at their
 * midnight. The last mode is cached for themeBoot.js's warm start.
 */
export function DavyFlixHolidaySync() {
  const today = useToday();
  // The mode rides on the public branding response BrandingProvider already
  // loads (same query key and request), so the holiday costs no extra request.
  const { data } = useQuery({
    queryKey: themeKeys.branding(),
    queryFn: () => v2("GET /api/v2/theme/branding"),
    staleTime: 5 * 60_000,
  });
  const mode = data ? parseHolidayMode(data.davyflix_holiday_mode) : readHolidayModeCache();
  // `today` is in the dependency list so the holiday follows the date.
  const holiday = activeHoliday(mode, new Date(today.replace(/-/g, "/")));

  useEffect(() => {
    applyHolidayToDOM(holiday);
    setActiveHoliday(holiday);
  }, [holiday]);

  useEffect(() => {
    if (data) writeHolidayModeCache(mode);
  }, [data, mode]);

  return <HolidayEffects holiday={holiday} />;
}
