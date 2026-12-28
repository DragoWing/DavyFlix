import { useEffect, useMemo, useRef, useState, type CSSProperties, type RefObject } from "react";
import { useLocation } from "react-router";

import { useHolidayMotion } from "./holidayMotion";
import type { DavyFlixHolidayId } from "./holidays";

/**
 * DavyFlix fork: the holiday's light effect, drawn over the pages and menus:
 * six-armed snowflakes falling and turning at Christmas, four-pointed gold
 * stars twinkling over small falling stars at New Year, beating hearts among
 * hearts floating up on Valentine's Day, swaying painted eggs over hopping
 * bunnies at Easter, bats flapping across over small rising bats at Halloween.
 *
 * Kept cheap on purpose: a few dozen small elements animated with transform
 * and opacity only (composited by the GPU, no layout or paint per frame, no
 * blur), `pointer-events: none` so nothing is ever in the way of a click or
 * focus, and `aria-hidden`. It is not drawn while video plays (the player and
 * Live TV routes, or anything in fullscreen), for reduced motion, or for a
 * hidden tab.
 *
 * How much is drawn follows the per-device "Feestdag-animaties" choice
 * (holidayMotion.ts): full keeps moving while scrolling; light draws fewer of
 * the same figures without glow that pause while the page scrolls or keys are pressed,
 * and while a dialog is open; off draws nothing.
 */
export function HolidayEffects({ holiday }: { holiday: DavyFlixHolidayId | null }) {
  const { pathname } = useLocation();
  const fullscreen = useFullscreen();
  const reducedMotion = useReducedMotion();
  const motion = useHolidayMotion();
  const videoRoute = pathname.startsWith("/watch") || pathname.startsWith("/live-tv");

  if (!holiday || videoRoute || fullscreen || reducedMotion || motion === "off") return null;
  return <HolidayParticles holiday={holiday} light={motion === "light"} />;
}

function HolidayParticles({ holiday, light }: { holiday: DavyFlixHolidayId; light: boolean }) {
  const narrow = typeof window !== "undefined" && window.innerWidth < 768;
  const particles = useMemo(() => buildParticles(holiday, narrow, light), [holiday, narrow, light]);
  const layer = useRef<HTMLDivElement>(null);
  usePauseWhileInput(layer, light);
  return (
    <div
      ref={layer}
      className="davyflix-holiday-fx"
      data-holiday={holiday}
      data-motion={light ? "light" : "full"}
      aria-hidden="true"
    >
      {particles.map(({ kind, style }, index) => (
        <span key={index} className="davyflix-holiday-particle" data-kind={kind} style={style}>
          {kind === "bat" || kind === "bat-rise" ? (
            <span className="davyflix-holiday-wings" />
          ) : kind === "heart" || kind === "bunny" ? (
            <span className="davyflix-holiday-figure" />
          ) : null}
        </span>
      ))}
    </div>
  );
}

type ParticleKind =
  | "snow"
  | "star"
  | "star-fall"
  | "heart"
  | "heart-rise"
  | "egg"
  | "bunny"
  | "bat"
  | "bat-rise";

interface ParticleSpec {
  kind: ParticleKind;
  /** How many, and the size (px) and cycle (s) ranges. */
  count: number;
  size: [number, number];
  duration: [number, number];
}

/**
 * What each holiday draws. Christmas: six-armed snowflakes. New Year:
 * four-pointed gold stars that twinkle and turn, with small stars
 * drifting down. Valentine's Day: hearts that beat in place among hearts
 * floating up. Easter: painted eggs swaying in place over a few bunnies
 * hopping along the bottom. Halloween: a few bats flapping across the screen over
 * small bats rising slowly. Only the holiday's own figure, no dots.
 */
const SPECS: Record<DavyFlixHolidayId, ParticleSpec[]> = {
  christmas: [{ kind: "snow", count: 36, size: [7, 16], duration: [14, 28] }],
  "new-year": [
    { kind: "star", count: 18, size: [10, 20], duration: [3, 7] },
    { kind: "star-fall", count: 16, size: [10, 15], duration: [16, 28] },
  ],
  valentine: [
    { kind: "heart", count: 9, size: [18, 30], duration: [7, 12] },
    { kind: "heart-rise", count: 18, size: [12, 20], duration: [15, 26] },
  ],
  easter: [
    { kind: "egg", count: 20, size: [16, 26], duration: [7, 12] },
    { kind: "bunny", count: 4, size: [36, 50], duration: [18, 28] },
  ],
  halloween: [
    { kind: "bat", count: 6, size: [26, 42], duration: [16, 26] },
    { kind: "bat-rise", count: 14, size: [14, 22], duration: [16, 30] },
  ],
};

/**
 * The light mode: only the moving layer (one cached SVG texture), without
 * turning or glow. Snowflakes and New Year stars fall, hearts float up, Easter
 * eggs bob in place, Halloween bats rise.
 */
const LIGHT_SPECS: Record<DavyFlixHolidayId, ParticleSpec[]> = {
  christmas: [{ kind: "snow", count: 12, size: [8, 14], duration: [16, 28] }],
  "new-year": [{ kind: "star-fall", count: 12, size: [11, 18], duration: [16, 28] }],
  valentine: [{ kind: "heart-rise", count: 12, size: [13, 22], duration: [16, 28] }],
  easter: [{ kind: "egg", count: 12, size: [16, 26], duration: [8, 13] }],
  halloween: [{ kind: "bat-rise", count: 12, size: [14, 24], duration: [16, 30] }],
};

/** A small seeded generator, so the layout is the same on every render. */
function seeded(seed: number) {
  let value = seed;
  return () => {
    value = (value * 1664525 + 1013904223) % 4294967296;
    return value / 4294967296;
  };
}

function buildParticles(
  holiday: DavyFlixHolidayId,
  narrow: boolean,
  light: boolean,
): { kind: ParticleKind; style: CSSProperties }[] {
  const random = seeded(holiday.length * 7919);
  const between = ([low, high]: [number, number]) => low + random() * (high - low);
  return (light ? LIGHT_SPECS : SPECS)[holiday].flatMap((spec) => {
    const total = narrow ? Math.max(1, Math.round(spec.count / 2)) : spec.count;
    return Array.from({ length: total }, () => {
      const duration = between(spec.duration);
      const style = {
        "--x": `${random() * 100}%`,
        "--y": `${random() * (spec.kind === "bat" ? 45 : spec.kind === "egg" ? 84 : 70)}%`,
        "--size": `${between(spec.size).toFixed(1)}px`,
        "--drift": `${((random() - 0.5) * 12).toFixed(1)}vw`,
        "--peak": (0.35 + random() * 0.5).toFixed(2),
        "--spin": light
          ? "0deg"
          : `${Math.round((random() < 0.5 ? -1 : 1) * (90 + random() * 180))}deg`,
        "--tilt": light
          ? "0deg"
          : `${Math.round((random() < 0.5 ? -1 : 1) * (8 + random() * 8))}deg`,
        "--flap": `${(0.28 + random() * 0.18).toFixed(2)}s`,
        "--dir": random() < 0.5 ? "1" : "-1",
        animationDuration: `${duration.toFixed(1)}s`,
        // A negative delay starts each particle part-way, so the screen is
        // already filled on the first frame instead of all starting together.
        animationDelay: `-${(random() * duration).toFixed(1)}s`,
      } as CSSProperties;
      return { kind: spec.kind, style };
    });
  });
}

const RESUME_AFTER_INPUT_MS = 900;

/**
 * Light mode: pauses the CSS animations while the page scrolls or keys are
 * pressed (TV remotes send arrow keys), and resumes once input has been still
 * for a moment. Toggles one attribute on the layer, so React never re-renders.
 */
function usePauseWhileInput(layer: RefObject<HTMLDivElement | null>, enabled: boolean) {
  useEffect(() => {
    const element = layer.current;
    if (!enabled || !element) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const onInput = () => {
      if (!element.hasAttribute("data-paused")) element.setAttribute("data-paused", "");
      clearTimeout(timer);
      timer = setTimeout(() => element.removeAttribute("data-paused"), RESUME_AFTER_INPUT_MS);
    };
    const options = { capture: true, passive: true } as const;
    const events = ["scroll", "wheel", "keydown", "touchmove"] as const;
    events.forEach((name) => window.addEventListener(name, onInput, options));
    return () => {
      clearTimeout(timer);
      events.forEach((name) => window.removeEventListener(name, onInput, options));
      element.removeAttribute("data-paused");
    };
  }, [layer, enabled]);
}

function useFullscreen(): boolean {
  const [fullscreen, setFullscreen] = useState(
    () => typeof document !== "undefined" && document.fullscreenElement != null,
  );
  useEffect(() => {
    const update = () => setFullscreen(document.fullscreenElement != null);
    document.addEventListener("fullscreenchange", update);
    return () => document.removeEventListener("fullscreenchange", update);
  }, []);
  return fullscreen;
}

function useReducedMotion(): boolean {
  const query = "(prefers-reduced-motion: reduce)";
  const [reduced, setReduced] = useState(
    () =>
      typeof window !== "undefined" &&
      typeof matchMedia === "function" &&
      matchMedia(query).matches,
  );
  useEffect(() => {
    if (typeof matchMedia !== "function") return;
    const media = matchMedia(query);
    const update = () => setReduced(media.matches);
    media.addEventListener?.("change", update);
    return () => media.removeEventListener?.("change", update);
  }, []);
  return reduced;
}
