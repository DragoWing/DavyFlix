import { useEffect, useMemo, useRef, useState, type RefObject } from "react";
import { AudioLines, Captions, Check, Palette } from "lucide-react";

import {
  computeSubtitleFontScale,
  computeSubtitleStyles,
  type SubtitleAppearance,
} from "@/lib/subtitleAppearance";
import { cn } from "@/lib/utils";

import {
  LIVE_CAPTION_LANGUAGES,
  liveCaptionsSupported,
  type CaptionChoice,
  type CaptionTrack,
  type LiveCaptionState,
} from "./captions";
import { useLiveTvText } from "./messages";

/** DavyFlix fork: caption overlay and CC menu of the Live TV player (see captions.ts). */

// --- Rendering ---------------------------------------------------------------

/** Draws caption text over the video with the profile's subtitle appearance. */
export function CaptionOverlay({
  text,
  appearance,
  containerRef,
  videoRef,
}: {
  text: string;
  appearance: SubtitleAppearance;
  containerRef: RefObject<HTMLElement | null>;
  videoRef: RefObject<HTMLVideoElement | null>;
}) {
  const [size, setSize] = useState({ width: 0, height: 0, aspect: 16 / 9 });
  useEffect(() => {
    const node = containerRef.current;
    const video = videoRef.current;
    if (!node || typeof ResizeObserver === "undefined") return;
    const measure = () => {
      const aspect = video && video.videoHeight > 0 ? video.videoWidth / video.videoHeight : 16 / 9;
      setSize({ width: node.clientWidth, height: node.clientHeight, aspect });
    };
    const observer = new ResizeObserver(measure);
    observer.observe(node);
    video?.addEventListener("resize", measure);
    return () => {
      observer.disconnect();
      video?.removeEventListener("resize", measure);
    };
  }, [containerRef, videoRef]);

  const styles = useMemo(
    () =>
      computeSubtitleStyles(
        appearance,
        computeSubtitleFontScale(size.width, size.height, size.aspect),
      ),
    [appearance, size],
  );

  if (!text) return null;
  return (
    <div
      className="pointer-events-none absolute inset-x-0 z-10 flex justify-center px-[6%] text-center"
      style={styles.containerStyle}
      aria-live="off"
    >
      <span
        className="rounded px-[0.3em] py-[0.05em] leading-snug whitespace-pre-line"
        style={{
          ...styles.cueStyle,
          boxDecorationBreak: "clone",
          WebkitBoxDecorationBreak: "clone",
        }}
      >
        {text}
      </span>
    </div>
  );
}

// --- Menu ----------------------------------------------------------------------

export function CaptionsMenu({
  open,
  onClose,
  choice,
  onChoose,
  tracks,
  usingTs,
  canUseHls,
  onUseHls,
  canUseTs,
  onUseTs,
  liveState,
  liveLanguage,
  onLiveLanguage,
  onStyle,
}: {
  open: boolean;
  onClose: () => void;
  choice: CaptionChoice;
  onChoose: (choice: CaptionChoice) => void;
  tracks: CaptionTrack[];
  usingTs: boolean;
  canUseHls: boolean;
  onUseHls: () => void;
  canUseTs: boolean;
  onUseTs: () => void;
  liveState: LiveCaptionState;
  liveLanguage: string;
  onLiveLanguage: (lang: string) => void;
  onStyle: () => void;
}) {
  const text = useLiveTvText();
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const onPointer = (e: PointerEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) onClose();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    document.addEventListener("pointerdown", onPointer, true);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", onPointer, true);
      document.removeEventListener("keydown", onKey);
    };
  }, [open, onClose]);
  if (!open) return null;

  const supported = liveCaptionsSupported();
  return (
    <div
      ref={ref}
      role="menu"
      aria-label={text("captions.title")}
      className="bg-popover text-popover-foreground absolute end-2 bottom-full z-40 mb-2 max-h-[70vh] w-72 overflow-y-auto rounded-xl border p-1.5 text-sm shadow-xl"
    >
      <p className="text-muted-foreground px-2 pt-1 pb-1.5 text-xs font-semibold tracking-wide uppercase">
        {text("captions.title")}
      </p>
      <MenuItem
        selected={choice.kind === "off"}
        onClick={() => onChoose({ kind: "off" })}
        icon={<Captions className="h-4 w-4" aria-hidden="true" />}
      >
        {text("captions.off")}
      </MenuItem>
      {tracks.map((track) => (
        <MenuItem
          key={track.key}
          selected={choice.kind === "track" && choice.key === track.key}
          onClick={() => onChoose({ kind: "track", key: track.key })}
          icon={<Captions className="h-4 w-4" aria-hidden="true" />}
        >
          {track.label}
        </MenuItem>
      ))}
      {tracks.length === 0 ? (
        <div className="text-muted-foreground px-2 py-1.5 text-xs leading-relaxed">
          {usingTs ? text("captions.noneInTs") : text("captions.none")}
          {usingTs && canUseHls ? (
            <button
              type="button"
              onClick={onUseHls}
              className="text-primary mt-1 block font-medium hover:underline"
            >
              {text("captions.useHls")}
            </button>
          ) : null}
        </div>
      ) : null}
      {!usingTs && canUseTs ? (
        <button
          type="button"
          onClick={onUseTs}
          className="text-muted-foreground hover:text-foreground block px-2 py-1 text-start text-xs hover:underline"
        >
          {text("captions.useTs")}
        </button>
      ) : null}

      <div className="my-1.5 border-t" />
      <MenuItem
        selected={choice.kind === "live"}
        disabled={!supported}
        onClick={() => onChoose({ kind: "live" })}
        icon={<AudioLines className="h-4 w-4" aria-hidden="true" />}
      >
        {text("captions.live")}
      </MenuItem>
      {!supported ? (
        <p className="text-muted-foreground px-2 pb-1.5 text-xs leading-relaxed">
          {text("captions.liveUnsupported")}
        </p>
      ) : choice.kind === "live" ? (
        <div className="space-y-1.5 px-2 pb-1.5">
          <select
            value={liveLanguage}
            onChange={(e) => onLiveLanguage(e.target.value)}
            aria-label={text("captions.liveLanguage")}
            className="border-input bg-background h-8 w-full rounded-lg border px-2 text-xs"
          >
            {LIVE_CAPTION_LANGUAGES.map((lang) => (
              <option key={lang} value={lang}>
                {languageName(lang)}
              </option>
            ))}
          </select>
          <p className="text-muted-foreground text-xs leading-relaxed">
            {liveState === "error" ? text("captions.liveError") : text("captions.liveNote")}
          </p>
        </div>
      ) : null}

      <div className="my-1.5 border-t" />
      <MenuItem onClick={onStyle} icon={<Palette className="h-4 w-4" aria-hidden="true" />}>
        {text("captions.style")}
      </MenuItem>
    </div>
  );
}

function languageName(tag: string): string {
  try {
    const names = new Intl.DisplayNames([navigator.language], { type: "language" });
    return names.of(tag) ?? tag;
  } catch {
    return tag;
  }
}

function MenuItem({
  selected,
  disabled,
  onClick,
  icon,
  children,
}: {
  selected?: boolean;
  disabled?: boolean;
  onClick: () => void;
  icon: React.ReactNode;
  children: React.ReactNode;
}) {
  return (
    <button
      type="button"
      role={selected === undefined ? "menuitem" : "menuitemradio"}
      aria-checked={selected}
      disabled={disabled}
      onClick={onClick}
      className={cn(
        "hover:bg-muted focus-visible:ring-ring flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-start focus-visible:ring-2 focus-visible:outline-none disabled:pointer-events-none disabled:opacity-50",
        selected && "font-medium",
      )}
    >
      <span className="text-muted-foreground">{icon}</span>
      <span className="min-w-0 flex-1 truncate">{children}</span>
      {selected ? <Check className="text-primary h-4 w-4" aria-hidden="true" /> : null}
    </button>
  );
}
