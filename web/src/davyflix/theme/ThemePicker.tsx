import { Check } from "lucide-react";

import { SettingsGroup } from "@/components/settings/SettingsGroup";
import { useAppLanguage } from "@/i18n";
import { cn } from "@/lib/utils";

import {
  HOLIDAY_MOTIONS,
  recommendedHolidayMotion,
  setHolidayMotion,
  useHolidayMotion,
} from "./holidayMotion";
import { DAVYFLIX_HOLIDAYS } from "./holidays";
import { useActiveHoliday } from "./useActiveHoliday";
import { useDavyFlixTheme } from "./useDavyFlixTheme";
import { DAVYFLIX_THEMES } from "./themes";

/**
 * DavyFlix fork: the theme picker at the top of Settings → Interface. One
 * card per theme with a small preview in its own colours; the choice is saved
 * for the active profile and applies at once, on this browser and in the
 * DavyFlix Android apps.
 */
export function ThemePicker() {
  const dutch = useAppLanguage().toLowerCase().startsWith("nl");
  const { theme, setTheme } = useDavyFlixTheme();
  const activeHoliday = useActiveHoliday();
  const holiday = DAVYFLIX_HOLIDAYS.find((info) => info.id === activeHoliday);

  return (
    <SettingsGroup
      title={dutch ? "Thema" : "Theme"}
      description={
        dutch
          ? "Kies de kleuren van DavyFlix voor dit profiel. Geldt ook in de Android- en Android TV-app; de videospeler blijft altijd zwart."
          : "Choose DavyFlix's colours for this profile. Also applies in the Android and Android TV apps; the video player always stays black."
      }
    >
      {holiday ? (
        <p
          className="text-foreground mb-3 flex items-center gap-2.5 rounded-xl border px-3.5 py-2.5 text-[13px] leading-relaxed"
          style={{
            borderColor: `${holiday.accent}66`,
            background: `${holiday.accent}14`,
          }}
        >
          <span
            aria-hidden="true"
            className="size-2.5 shrink-0 rounded-full"
            style={{ background: holiday.accent, boxShadow: `0 0 10px ${holiday.accent}` }}
          />
          {dutch
            ? `Het feestdag-thema ${holiday.name.nl} is nu actief. Daarna gebruikt dit profiel weer het thema dat je hier kiest.`
            : `The ${holiday.name.en} holiday theme is on now. Afterwards this profile goes back to the theme you choose here.`}
        </p>
      ) : null}
      <div
        role="radiogroup"
        aria-label={dutch ? "Thema" : "Theme"}
        className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3"
      >
        {DAVYFLIX_THEMES.map((option) => {
          const selected = option.id === theme;
          return (
            <button
              key={option.id}
              type="button"
              role="radio"
              aria-checked={selected}
              onClick={() => setTheme(option.id)}
              className={cn(
                "group relative flex flex-col overflow-hidden rounded-2xl border text-start transition-[border-color,box-shadow,transform] duration-200",
                "focus-visible:ring-ring focus-visible:ring-offset-background outline-none focus-visible:ring-2 focus-visible:ring-offset-2",
                selected
                  ? "border-transparent"
                  : "border-border hover:border-foreground/25 hover:-translate-y-0.5",
              )}
              style={
                selected
                  ? {
                      boxShadow: `0 0 0 2px ${option.accent}, 0 18px 40px -22px ${option.accent}`,
                    }
                  : undefined
              }
            >
              <ThemePreview
                background={option.background}
                surface={option.surface}
                accent={option.accent}
              />
              <div className="bg-card flex items-start gap-3 px-4 py-3">
                <span
                  aria-hidden="true"
                  className="mt-1 size-3 shrink-0 rounded-full"
                  style={{ background: option.accent, boxShadow: `0 0 10px ${option.accent}` }}
                />
                <span className="min-w-0 flex-1">
                  <span className="text-foreground block text-sm font-semibold">{option.name}</span>
                  <span className="text-muted-foreground block text-xs leading-relaxed">
                    {dutch ? option.description.nl : option.description.en}
                  </span>
                </span>
                {selected ? (
                  <span
                    className="flex size-5 shrink-0 items-center justify-center rounded-full"
                    style={{ background: option.accent }}
                  >
                    <Check className="size-3.5 text-black" strokeWidth={3} />
                  </span>
                ) : null}
              </div>
            </button>
          );
        })}
      </div>
      <HolidayMotionPicker dutch={dutch} />
    </SettingsGroup>
  );
}

/**
 * "Feestdag-animaties" for this device: full, light or off. The holiday
 * colours stay in every mode (see holidayMotion.ts).
 */
function HolidayMotionPicker({ dutch }: { dutch: boolean }) {
  const motion = useHolidayMotion();
  const recommended = HOLIDAY_MOTIONS.find((option) => option.id === recommendedHolidayMotion());
  return (
    <div className="mt-6">
      <h4 className="text-foreground text-sm font-semibold">
        {dutch ? "Feestdag-animaties" : "Holiday animations"}
      </h4>
      <p className="text-muted-foreground mb-3 text-[13px] leading-relaxed">
        {dutch
          ? `Sneeuw, sterretjes, hartjes, paaseitjes en vleermuisjes tijdens de feestdagen. Geldt alleen voor dit apparaat; aanbevolen hier: ${recommended?.label.nl}.`
          : `Snow, stars, hearts, Easter eggs and bats during the holidays. Applies to this device only; recommended here: ${recommended?.label.en}.`}
      </p>
      <div
        role="radiogroup"
        aria-label={dutch ? "Feestdag-animaties" : "Holiday animations"}
        className="grid grid-cols-1 gap-2 sm:grid-cols-3"
      >
        {HOLIDAY_MOTIONS.map((option) => {
          const selected = option.id === motion;
          return (
            <button
              key={option.id}
              type="button"
              role="radio"
              aria-checked={selected}
              onClick={() => setHolidayMotion(option.id)}
              className={cn(
                "rounded-xl border px-3.5 py-2.5 text-start transition-colors",
                "focus-visible:ring-ring focus-visible:ring-offset-background outline-none focus-visible:ring-2 focus-visible:ring-offset-2",
                selected
                  ? "border-primary bg-primary/10"
                  : "border-border hover:border-foreground/25",
              )}
            >
              <span className="text-foreground block text-sm font-medium">
                {dutch ? option.label.nl : option.label.en}
              </span>
              <span className="text-muted-foreground block text-[12px] leading-snug">
                {dutch ? option.description.nl : option.description.en}
              </span>
            </button>
          );
        })}
      </div>
    </div>
  );
}

/** A miniature home screen: a sidebar, a hero fading into the page, and a row of cards. */
function ThemePreview({
  background,
  surface,
  accent,
}: {
  background: string;
  surface: string;
  accent: string;
}) {
  return (
    <div aria-hidden="true" className="relative flex h-24 w-full" style={{ background }}>
      <div className="flex w-8 flex-col items-center gap-1.5 pt-3" style={{ background: surface }}>
        <span className="h-1 w-3.5 rounded-full" style={{ background: accent }} />
        <span className="h-1 w-3.5 rounded-full bg-white/20" />
        <span className="h-1 w-3.5 rounded-full bg-white/20" />
      </div>
      <div className="relative flex-1 overflow-hidden">
        <div
          className="absolute inset-x-0 top-0 h-14"
          style={{
            background: `linear-gradient(120deg, ${surface} 0%, ${accent}33 100%)`,
          }}
        />
        <div
          className="absolute inset-x-0 top-6 h-8"
          style={{ background: `linear-gradient(to top, ${background}, transparent)` }}
        />
        <span
          className="absolute start-3 top-7 h-2.5 w-8 rounded-full"
          style={{ background: accent, boxShadow: `0 4px 12px -2px ${accent}` }}
        />
        <div className="absolute start-3 end-3 bottom-2 flex gap-1.5">
          {[0, 1, 2, 3].map((i) => (
            <span
              key={i}
              className="relative h-7 flex-1 overflow-hidden rounded-md"
              style={{
                background: surface,
                boxShadow:
                  i === 0 ? `0 0 0 1px ${accent}` : "inset 0 0 0 1px rgb(255 255 255 / 0.06)",
              }}
            >
              {i < 2 ? (
                <span
                  className="absolute start-0.5 bottom-0.5 h-0.5 rounded-full"
                  style={{ background: accent, width: i === 0 ? "60%" : "30%" }}
                />
              ) : null}
            </span>
          ))}
        </div>
      </div>
    </div>
  );
}
