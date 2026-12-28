/**
 * DavyFlix fork: holiday themes. An administrator picks the mode in Admin →
 * Appearance (`branding.davyflix_holiday_theme`): `auto` follows the calendar
 * below, `off` never shows a holiday, and a holiday id forces it on to try it
 * out. While a holiday is active it replaces every profile's own theme; when
 * it ends, each profile is back on its own `ui.davyflix_theme`.
 *
 * Keep the windows in step with internal/branding/davyflix_holiday.go and the
 * Android apps (davyflix/kotlin-shared/.../theme/DavyFlixHoliday.kt).
 */
export const DAVYFLIX_HOLIDAY_IDS = [
  "christmas",
  "new-year",
  "valentine",
  "easter",
  "halloween",
] as const;
export type DavyFlixHolidayId = (typeof DAVYFLIX_HOLIDAY_IDS)[number];

export const DAVYFLIX_HOLIDAY_MODES = ["auto", "off", ...DAVYFLIX_HOLIDAY_IDS] as const;
export type DavyFlixHolidayMode = (typeof DAVYFLIX_HOLIDAY_MODES)[number];

/** The server setting the mode lives in. */
export const DAVYFLIX_HOLIDAY_SETTING = "branding.davyflix_holiday_theme";

/** localStorage key for the warm start; themeBoot.js reads the same key. */
export const DAVYFLIX_HOLIDAY_CACHE_KEY = "davyflix-holiday-mode";

export interface DavyFlixHolidayInfo {
  id: DavyFlixHolidayId;
  name: { nl: string; en: string };
  /** When auto mode shows it, for Admin. */
  window: { nl: string; en: string };
  background: string;
  accent: string;
}

export const DAVYFLIX_HOLIDAYS: readonly DavyFlixHolidayInfo[] = [
  {
    id: "christmas",
    name: { nl: "Winter / Kerst", en: "Winter / Christmas" },
    window: { nl: "6 t/m 27 december", en: "6 to 27 December" },
    background: "#07130f",
    accent: "#d9363e",
  },
  {
    id: "new-year",
    name: { nl: "Oud & Nieuw", en: "New Year" },
    window: { nl: "28 december t/m 2 januari", en: "28 December to 2 January" },
    background: "#07070a",
    accent: "#e3c27a",
  },
  {
    id: "valentine",
    name: { nl: "Valentijnsdag", en: "Valentine's Day" },
    window: { nl: "7 t/m 14 februari", en: "7 to 14 February" },
    background: "#16060d",
    accent: "#f0437a",
  },
  {
    id: "easter",
    name: { nl: "Pasen", en: "Easter" },
    window: {
      nl: "Palmzondag t/m tweede paasdag",
      en: "Palm Sunday to Easter Monday",
    },
    background: "#0b1009",
    accent: "#a8d672",
  },
  {
    id: "halloween",
    name: { nl: "Halloween", en: "Halloween" },
    window: { nl: "25 oktober t/m 1 november", en: "25 October to 1 November" },
    background: "#0e0816",
    accent: "#f97316",
  },
];

export function parseHolidayMode(value: unknown): DavyFlixHolidayMode {
  return typeof value === "string" &&
    (DAVYFLIX_HOLIDAY_MODES as readonly string[]).includes(value.trim().toLowerCase())
    ? (value.trim().toLowerCase() as DavyFlixHolidayMode)
    : "auto";
}

/** The holiday a mode shows on a date (local time), or null for none. */
export function activeHoliday(mode: DavyFlixHolidayMode, on: Date): DavyFlixHolidayId | null {
  if (mode === "off") return null;
  if (mode !== "auto") return mode;
  const month = on.getMonth() + 1;
  const day = on.getDate();
  if ((month === 10 && day >= 25) || (month === 11 && day <= 1)) return "halloween";
  if (month === 12 && day >= 6 && day <= 27) return "christmas";
  if ((month === 12 && day >= 28) || (month === 1 && day <= 2)) return "new-year";
  if (month === 2 && day >= 7 && day <= 14) return "valentine";
  // Palm Sunday (a week before Easter) to Easter Monday.
  const year = on.getFullYear();
  const easter = easterSunday(year);
  const fromEaster =
    (Date.UTC(year, month - 1, day) - Date.UTC(year, easter.month - 1, easter.day)) / 86_400_000;
  if (fromEaster >= -7 && fromEaster <= 1) return "easter";
  return null;
}

/** Western (Gregorian) Easter Sunday, by the anonymous Gregorian algorithm. */
function easterSunday(year: number): { month: number; day: number } {
  const div = (value: number, by: number) => Math.floor(value / by);
  const a = year % 19;
  const b = div(year, 100);
  const c = year % 100;
  const h = (19 * a + b - div(b, 4) - div(b - div(b + 8, 25) + 1, 3) + 15) % 30;
  const l = (32 + 2 * (b % 4) + 2 * div(c, 4) - h - (c % 4)) % 7;
  const n = h + l - 7 * div(a + 11 * h + 22 * l, 451) + 114;
  return { month: div(n, 31), day: (n % 31) + 1 };
}

export function applyHolidayToDOM(holiday: DavyFlixHolidayId | null): void {
  const root = document.documentElement;
  if (holiday) root.setAttribute("data-davyflix-holiday", holiday);
  else root.removeAttribute("data-davyflix-holiday");
}

export function readHolidayModeCache(): DavyFlixHolidayMode {
  try {
    return parseHolidayMode(localStorage.getItem(DAVYFLIX_HOLIDAY_CACHE_KEY));
  } catch {
    return "auto";
  }
}

export function writeHolidayModeCache(mode: DavyFlixHolidayMode): void {
  try {
    localStorage.setItem(DAVYFLIX_HOLIDAY_CACHE_KEY, mode);
  } catch {
    // Storage blocked: the holiday still applies for this session.
  }
}

/* The active holiday, for the theme picker's notice and the effects layer. */
let current: DavyFlixHolidayId | null = null;
const listeners = new Set<() => void>();

export function setActiveHoliday(next: DavyFlixHolidayId | null): void {
  if (current === next) return;
  current = next;
  listeners.forEach((listener) => listener());
}

export function subscribeHoliday(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function holidaySnapshot(): DavyFlixHolidayId | null {
  return current;
}
