import {
  FastForward,
  MonitorSmartphone,
  Pause,
  Play,
  Rewind,
  Square,
  Volume2,
  VolumeX,
} from "lucide-react";
import { useEffect, useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { Slider } from "@/components/ui/slider";
import { formatTime } from "@/player/utils/formatTime";
import { formatPlaybackSpeed } from "@/player/utils/playbackSpeed";

import { controlClient } from "./controlClient";
import { useServerNow, useTitleOf } from "./ControlPanel";
import { openControl } from "./controlUi";
import {
  livePosition,
  playsTogether,
  type RemoteControls,
  type RemoteDevice,
  type RemoteSnapshot,
  type RemoteTuning,
} from "./protocol";
import { useControlActions } from "./useControlActions";

const HOLD_MS = 4_000;
const VOLUME_EVERY_MS = 200;

/** Shows what the viewer just chose until the device reports it back. */
function useHeld<T>(actual: T): [T, (value: T) => void] {
  const [held, setHeld] = useState<{ value: T; until: number } | null>(null);
  useEffect(() => {
    if (!held) return;
    const wait = held.value === actual ? 0 : Math.max(0, held.until - Date.now());
    const timer = window.setTimeout(() => setHeld(null), wait);
    return () => window.clearTimeout(timer);
  }, [held, actual]);
  return [held ? held.value : actual, (value) => setHeld({ value, until: Date.now() + HOLD_MS })];
}

type Choices = NonNullable<RemoteControls["audio"]>;

function Choice({
  label,
  options,
  value,
  onChange,
  disabled,
}: {
  label: string;
  options: readonly { id: string; label: string }[];
  value: string;
  onChange: (id: string) => void;
  disabled?: boolean;
}) {
  const [shown, hold] = useHeld(value);
  return (
    <label className="block min-w-0">
      <span className="text-muted-foreground mb-1 block text-xs">{label}</span>
      <select
        className="bg-accent text-foreground border-border h-11 w-full rounded-xl border px-3 text-sm disabled:opacity-50"
        value={shown}
        disabled={disabled}
        onChange={(event) => {
          hold(event.target.value);
          onChange(event.target.value);
        }}
      >
        {options.map((option) => (
          <option key={option.id} value={option.id}>
            {option.label}
          </option>
        ))}
      </select>
    </label>
  );
}

const selectedId = (options: Choices | undefined) =>
  options?.find((option) => option.selected)?.id ?? "";

/** The full-screen remote for one device. Closing it leaves playback alone. */
export function RemoteScreen({
  device,
  snapshot,
}: {
  device: RemoteDevice;
  snapshot: RemoteSnapshot;
}) {
  const { control, text } = useControlActions();
  const title = useTitleOf(device);
  const now = useServerNow();
  const controls = device.controls ?? {};
  const duration = controls.duration ?? 0;
  const position = livePosition(device, snapshot.server_ms, now);
  const [scrub, setScrub] = useState<number | null>(null);
  const [target, setTarget] = useState<{ position: number; until: number } | null>(null);
  const shown =
    scrub ??
    (target && now < target.until && Math.abs(position - target.position) > 3
      ? target.position
      : position);
  const [paused, holdPaused] = useHeld(device.paused);
  const [volume, holdVolume] = useHeld(controls.volume ?? 0);
  const [muted, holdMuted] = useHeld(controls.muted ?? false);
  const together = playsTogether(snapshot.devices, device);
  const grouped = together.length > 1;

  const tune = (tuning: RemoteTuning) => void control(device, { action: "tune", tuning });
  const seek = (seconds: number) => {
    const to = Math.max(0, duration ? Math.min(duration - 1, seconds) : seconds);
    setTarget({ position: to, until: controlClient.now() + HOLD_MS });
    void control(device, { action: "seek", position: to });
  };

  // A dragged slider sends a value now and then, and always the last one.
  const volumeTimer = useRef<number | null>(null);
  const wantedVolume = useRef(0);
  const changeVolume = (value: number) => {
    holdVolume(value);
    wantedVolume.current = value;
    volumeTimer.current ??= window.setTimeout(() => {
      volumeTimer.current = null;
      tune({ volume: wantedVolume.current });
    }, VOLUME_EVERY_MS);
  };
  useEffect(
    () => () => {
      if (volumeTimer.current !== null) window.clearTimeout(volumeTimer.current);
    },
    [],
  );

  return (
    <div className="relative">
      {title.backdrop && (
        <img
          src={title.backdrop}
          alt=""
          className="pointer-events-none fixed inset-0 h-full w-full object-cover opacity-20 blur-2xl"
        />
      )}
      <div className="relative mx-auto flex max-w-2xl flex-col items-center gap-5 px-5 pb-[max(1.5rem,env(safe-area-inset-bottom))]">
        {title.poster && (
          <img
            src={title.poster}
            alt=""
            className="max-h-[34dvh] rounded-2xl object-contain shadow-2xl"
          />
        )}
        <div className="w-full text-center">
          <h2 className="truncate text-xl font-semibold">{title.title || "…"}</h2>
          {title.detail && <p className="text-muted-foreground truncate text-sm">{title.detail}</p>}
          {grouped && (
            <p className="text-muted-foreground mt-1 truncate text-xs">
              {together.map((other) => other.name).join(", ")}
            </p>
          )}
        </div>
        <div className="w-full">
          <Slider
            min={0}
            max={Math.max(1, duration)}
            step={1}
            disabled={!duration}
            value={[Math.min(shown, duration || shown)]}
            thumbLabels={[text("position")]}
            onValueChange={([value]) => setScrub(value ?? null)}
            onValueCommit={([value]) => {
              setScrub(null);
              if (value !== undefined) seek(value);
            }}
          />
          <div className="text-muted-foreground mt-2 flex justify-between text-xs tabular-nums">
            <span>{formatTime(shown)}</span>
            <span>{duration ? formatTime(duration) : ""}</span>
          </div>
        </div>
        <div className="flex items-center gap-5">
          <Button
            size="icon"
            variant="ghost"
            className="h-14 w-14 rounded-full"
            aria-label={text("back10")}
            onClick={() => seek(shown - 10)}
          >
            <Rewind className="h-6 w-6" />
          </Button>
          <Button
            size="icon"
            className="h-18 w-18 rounded-full"
            aria-label={text(paused ? "play" : "pause")}
            onClick={() => {
              holdPaused(!paused);
              void control(device, { action: paused ? "play" : "pause" });
            }}
          >
            {paused ? <Play className="h-8 w-8" /> : <Pause className="h-8 w-8" />}
          </Button>
          <Button
            size="icon"
            variant="ghost"
            className="h-14 w-14 rounded-full"
            aria-label={text("forward30")}
            onClick={() => seek(shown + 30)}
          >
            <FastForward className="h-6 w-6" />
          </Button>
        </div>
        {controls.volume !== undefined && (
          <div className="flex w-full items-center gap-3">
            <Button
              size="icon"
              variant="ghost"
              aria-label={text(muted ? "unmute" : "mute")}
              onClick={() => {
                holdMuted(!muted);
                tune({ muted: !muted });
              }}
            >
              {muted ? <VolumeX className="h-5 w-5" /> : <Volume2 className="h-5 w-5" />}
            </Button>
            <Slider
              min={0}
              max={100}
              step={1}
              value={[volume]}
              thumbLabels={[text("volume")]}
              onValueChange={([value]) => value !== undefined && changeVolume(value)}
            />
            <span className="text-muted-foreground w-9 text-end text-xs tabular-nums">
              {volume}
            </span>
          </div>
        )}
        <div className="grid w-full grid-cols-2 gap-3">
          {(controls.speeds?.length ?? 0) > 0 && (
            <Choice
              label={text("speed")}
              options={(controls.speeds ?? []).map((speed) => ({
                id: String(speed),
                label: formatPlaybackSpeed(speed),
              }))}
              value={String(controls.speed ?? 1)}
              disabled={grouped}
              onChange={(id) => tune({ speed: Number(id) })}
            />
          )}
          {(controls.qualities?.length ?? 0) > 0 && (
            <Choice
              label={text("quality")}
              options={controls.qualities ?? []}
              value={selectedId(controls.qualities)}
              onChange={(id) => tune({ quality_id: id })}
            />
          )}
          {(controls.audio?.length ?? 0) > 0 && (
            <Choice
              label={text("audio")}
              options={controls.audio ?? []}
              value={selectedId(controls.audio)}
              onChange={(id) => tune({ audio_id: id })}
            />
          )}
          {(controls.subtitles?.length ?? 0) > 0 && (
            <Choice
              label={text("subtitles")}
              options={[{ id: "", label: text("off") }, ...(controls.subtitles ?? [])]}
              value={selectedId(controls.subtitles)}
              onChange={(id) => tune(id ? { subtitle_id: id } : { subtitles_off: true })}
            />
          )}
        </div>
        {grouped && <p className="text-muted-foreground text-xs">{text("speedGroup")}</p>}
        <div className="flex w-full flex-wrap justify-center gap-2">
          <Button
            variant="secondary"
            onClick={() => openControl({ name: "screens", deviceId: device.id })}
          >
            <MonitorSmartphone className="h-4 w-4" /> {text("chooseScreens")}
          </Button>
          <Button
            variant="ghost"
            onClick={() => {
              void control(device, { action: "stop_all" }).then((ok) => {
                if (ok) openControl({ name: "overview" });
              });
            }}
          >
            <Square className="h-4 w-4" /> {text(grouped ? "stopAll" : "stopScreen")}
          </Button>
        </div>
      </div>
    </div>
  );
}
