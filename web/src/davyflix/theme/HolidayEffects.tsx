import { useEffect, useMemo, useState, type CSSProperties } from "react";
import { useLocation } from "react-router";

import type { DavyFlixHolidayId } from "./holidays";

/**
 * DavyFlix fork: the holiday's light effect, drawn over the pages and menus:
 * six-armed snowflakes falling and turning at Christmas, twinkling gold stars and glitter at New Year,
 * slow rising embers at Halloween.
 *
 * Kept cheap on purpose: a few dozen small elements animated with transform
 * and opacity only (composited by the GPU, no layout or paint per frame, no
 * blur), `pointer-events: none` so nothing is ever in the way of a click or
 * focus, and `aria-hidden`. It is not drawn while video plays (the player and
 * Live TV routes, or anything in fullscreen), for reduced motion, or for a
 * hidden tab.
 */
export function HolidayEffects({ holiday }: { holiday: DavyFlixHolidayId | null }) {
  const { pathname } = useLocation();
  const fullscreen = useFullscreen();
  const reducedMotion = useReducedMotion();
  const videoRoute = pathname.startsWith("/watch") || pathname.startsWith("/live-tv");

  if (!holiday || videoRoute || fullscreen || reducedMotion) return null;
  return <HolidayParticles holiday={holiday} />;
}

function HolidayParticles({ holiday }: { holiday: DavyFlixHolidayId }) {
  const narrow = typeof window !== "undefined" && window.innerWidth < 768;
  const particles = useMemo(() => buildParticles(holiday, narrow), [holiday, narrow]);
  return (
    <div className="davyflix-holiday-fx" data-holiday={holiday} aria-hidden="true">
      {particles.map((style, index) => (
        <span key={index} className="davyflix-holiday-particle" style={style} />
      ))}
    </div>
  );
}

/** A small seeded generator, so the layout is the same on every render. */
function seeded(seed: number) {
  let value = seed;
  return () => {
    value = (value * 1664525 + 1013904223) % 4294967296;
    return value / 4294967296;
  };
}

function buildParticles(holiday: DavyFlixHolidayId, narrow: boolean): CSSProperties[] {
  const random = seeded(holiday.length * 7919);
  const count = { christmas: 36, "new-year": 30, halloween: 18 }[holiday];
  const total = narrow ? Math.round(count / 2) : count;
  return Array.from({ length: total }, () => {
    const size =
      holiday === "christmas"
        ? 7 + random() * 9
        : holiday === "new-year"
          ? 1.5 + random() * 2.5
          : 2 + random() * 3;
    const duration =
      holiday === "christmas"
        ? 14 + random() * 14
        : holiday === "new-year"
          ? 3 + random() * 5
          : 16 + random() * 14;
    return {
      "--x": `${random() * 100}%`,
      "--y": `${random() * 70}%`,
      "--size": `${size.toFixed(1)}px`,
      "--drift": `${((random() - 0.5) * 12).toFixed(1)}vw`,
      "--peak": (0.35 + random() * 0.5).toFixed(2),
      "--spin": `${Math.round((random() < 0.5 ? -1 : 1) * (90 + random() * 180))}deg`,
      animationDuration: `${duration.toFixed(1)}s`,
      // A negative delay starts each particle part-way, so the screen is
      // already filled on the first frame instead of all starting together.
      animationDelay: `-${(random() * duration).toFixed(1)}s`,
    } as CSSProperties;
  });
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
