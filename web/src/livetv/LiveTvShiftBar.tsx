import { useEffect, useState, type RefObject } from "react";
import { Pause, Play, RotateCcw, RotateCw, SkipBack, Volume2, VolumeX } from "lucide-react";

import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

import { useLiveTvText } from "./messages";
import { formatBehind, SHIFT_STEP_SECONDS } from "./time";

/**
 * DavyFlix fork: pause, rewind and back-to-live controls under the Live
 * player. The slider runs from the oldest moment still available (left) to
 * the channel's own time (right).
 */
export function LiveTvShiftBar({
  videoRef,
  behind,
  max,
  live,
  onGoTo,
  onFromStart,
  volume = false,
}: {
  videoRef: RefObject<HTMLVideoElement | null>;
  /** Seconds behind the channel. */
  behind: number;
  /** How far back the viewer can go, in seconds. */
  max: number;
  live: boolean;
  onGoTo: (behind: number) => void;
  /** Library channels: play the running programme from its beginning. */
  onFromStart?: () => void;
  /** Own volume controls, for a picture without the browser's own bar. */
  volume?: boolean;
}) {
  const text = useLiveTvText();
  const [media, setMedia] = useState({ paused: false, muted: false, volume: 1 });
  // While the thumb is dragged it follows the pointer, not the clock.
  const [dragged, setDragged] = useState<number | null>(null);
  useEffect(() => {
    const video = videoRef.current;
    if (!video) return;
    const read = () => setMedia({ paused: video.paused, muted: video.muted, volume: video.volume });
    read();
    const events = ["play", "pause", "volumechange", "emptied"] as const;
    events.forEach((name) => video.addEventListener(name, read));
    return () => events.forEach((name) => video.removeEventListener(name, read));
  }, [videoRef]);

  const range = Math.max(max, behind, 1);
  const shown = dragged ?? (live ? 0 : behind);
  const commit = () => {
    if (dragged === null) return;
    onGoTo(dragged);
    setDragged(null);
  };
  const togglePlay = () => {
    const video = videoRef.current;
    if (!video) return;
    if (video.paused) void video.play().catch(() => undefined);
    else video.pause();
  };

  return (
    <div className="flex items-center gap-1 border-b px-2 py-1" dir="ltr">
      <Button
        size="sm"
        variant="ghost"
        onClick={togglePlay}
        title={text(media.paused ? "shift.play" : "shift.pause")}
        aria-label={text(media.paused ? "shift.play" : "shift.pause")}
      >
        {media.paused ? (
          <Play className="h-4 w-4" aria-hidden="true" />
        ) : (
          <Pause className="h-4 w-4" aria-hidden="true" />
        )}
      </Button>
      {onFromStart ? (
        <Button
          size="sm"
          variant="ghost"
          onClick={onFromStart}
          title={text("shift.fromStart")}
          aria-label={text("shift.fromStart")}
        >
          <SkipBack className="h-4 w-4" aria-hidden="true" />
        </Button>
      ) : null}
      <Button
        size="sm"
        variant="ghost"
        disabled={max < SHIFT_STEP_SECONDS}
        onClick={() => onGoTo(Math.min(behind + SHIFT_STEP_SECONDS, max))}
        title={text("shift.back")}
        aria-label={text("shift.back")}
      >
        <RotateCcw className="h-4 w-4" aria-hidden="true" />
      </Button>
      <input
        type="range"
        min={-range}
        max={0}
        step={1}
        value={-shown}
        onChange={(e) => setDragged(-Number(e.target.value))}
        onPointerUp={commit}
        onKeyUp={commit}
        onBlur={commit}
        aria-label={text("shift.slider")}
        aria-valuetext={shown < 1 ? "Live" : formatBehind(shown)}
        className="accent-primary h-1 min-w-0 flex-1 cursor-pointer"
      />
      <Button
        size="sm"
        variant="ghost"
        disabled={live}
        onClick={() => onGoTo(Math.max(0, behind - SHIFT_STEP_SECONDS))}
        title={text("shift.forward")}
        aria-label={text("shift.forward")}
      >
        <RotateCw className="h-4 w-4" aria-hidden="true" />
      </Button>
      <button
        type="button"
        onClick={() => onGoTo(0)}
        disabled={live && dragged === null}
        title={text("shift.toLive")}
        aria-label={text("shift.toLive")}
        className={cn(
          "focus-visible:ring-ring min-w-14 rounded px-1.5 py-0.5 text-[11px] font-bold tracking-wide tabular-nums focus-visible:ring-2 focus-visible:outline-none",
          live && dragged === null
            ? "bg-red-600 text-white"
            : "bg-muted text-muted-foreground hover:text-foreground",
        )}
      >
        {live && dragged === null ? "LIVE" : formatBehind(shown)}
      </button>
      {volume ? (
        <>
          <Button
            size="sm"
            variant="ghost"
            onClick={() => {
              const video = videoRef.current;
              if (video) video.muted = !video.muted;
            }}
            title={text(media.muted ? "shift.unmute" : "shift.mute")}
            aria-label={text(media.muted ? "shift.unmute" : "shift.mute")}
          >
            {media.muted ? (
              <VolumeX className="h-4 w-4" aria-hidden="true" />
            ) : (
              <Volume2 className="h-4 w-4" aria-hidden="true" />
            )}
          </Button>
          <input
            type="range"
            min={0}
            max={1}
            step={0.05}
            value={media.muted ? 0 : media.volume}
            onChange={(e) => {
              const video = videoRef.current;
              if (!video) return;
              video.volume = Number(e.target.value);
              video.muted = video.volume === 0;
            }}
            aria-label={text("shift.volume")}
            className="accent-primary hidden h-1 w-16 cursor-pointer sm:block"
          />
        </>
      ) : null}
    </div>
  );
}
