import { useSyncExternalStore } from "react";

/**
 * DavyFlix fork: how much holiday animation this browser draws (Settings →
 * Interface → "Feestdag-animaties"). Stored per device in localStorage, not
 * per profile, because it is about what the hardware can handle. The holiday
 * colours stay in every mode. Same modes as the Android apps.
 */
export type HolidayMotion = "full" | "light" | "off";

export const HOLIDAY_MOTIONS: {
  id: HolidayMotion;
  label: { nl: string; en: string };
  description: { nl: string; en: string };
}[] = [
  {
    id: "full",
    label: { nl: "Volledig", en: "Full" },
    description: {
      nl: "Alle vlokjes, sterretjes en vleermuisjes, ook tijdens het scrollen.",
      en: "All snowflakes, stars, hearts, eggs and bats, also while scrolling.",
    },
  },
  {
    id: "light",
    label: { nl: "Licht", en: "Light" },
    description: {
      nl: "Een paar sneeuwvlokjes, sterretjes, hartjes, paaseitjes of vleermuisjes die even stilstaan tijdens het scrollen. Voor tv's en lichtere apparaten.",
      en: "A few snowflakes, stars, hearts, eggs or bats that pause while scrolling. For TVs and lighter devices.",
    },
  },
  {
    id: "off",
    label: { nl: "Uit", en: "Off" },
    description: {
      nl: "Geen animaties. De feestdagkleuren blijven.",
      en: "No animations. The holiday colours stay.",
    },
  },
];

const STORAGE_KEY = "davyflix-holiday-motion";
const listeners = new Set<() => void>();

function readChoice(): HolidayMotion | null {
  try {
    const value = localStorage.getItem(STORAGE_KEY);
    return value === "full" || value === "light" || value === "off" ? value : null;
  } catch {
    return null;
  }
}

let chosen: HolidayMotion | null = typeof window === "undefined" ? null : readChoice();

/** Light on TV browsers and low-end hardware, otherwise full. */
export function recommendedHolidayMotion(): HolidayMotion {
  if (typeof navigator === "undefined") return "full";
  const memory = (navigator as Navigator & { deviceMemory?: number }).deviceMemory;
  if (memory !== undefined && memory <= 2) return "light";
  if (navigator.hardwareConcurrency !== undefined && navigator.hardwareConcurrency <= 2)
    return "light";
  if (
    /SMART-TV|SmartTV|Tizen|Web0S|webOS|NetCast|BRAVIA|AFT[A-Z]|Android TV|\bTV\b/i.test(
      navigator.userAgent,
    )
  ) {
    return "light";
  }
  return "full";
}

export function holidayMotionSnapshot(): HolidayMotion {
  return chosen ?? recommendedHolidayMotion();
}

export function subscribeHolidayMotion(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function setHolidayMotion(motion: HolidayMotion) {
  chosen = motion;
  try {
    localStorage.setItem(STORAGE_KEY, motion);
  } catch {
    // Private mode: the choice lasts for this page load.
  }
  listeners.forEach((listener) => listener());
}

export function useHolidayMotion(): HolidayMotion {
  return useSyncExternalStore(subscribeHolidayMotion, holidayMotionSnapshot, holidayMotionSnapshot);
}
