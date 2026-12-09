import { useSyncExternalStore } from "react";

import { holidaySnapshot, subscribeHoliday } from "./holidays";

/** DavyFlix fork: the holiday theme on screen, or null (see holidays.ts). */
export function useActiveHoliday() {
  return useSyncExternalStore(subscribeHoliday, holidaySnapshot, holidaySnapshot);
}
