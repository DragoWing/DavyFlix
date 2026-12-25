import {
  ArrowLeft,
  Laptop,
  Pause,
  Play,
  Smartphone,
  Square,
  Trash2,
  Tv,
  Users,
  X,
} from "lucide-react";
import { Dialog as DialogPrimitive } from "radix-ui";
import { useEffect, useMemo, useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { useCatalogItemDetail } from "@/hooks/queries/catalogRead";
import { cn } from "@/lib/utils";
import { formatTime } from "@/player/utils/formatTime";

import { controlClient } from "./controlClient";
import { openControl, useControl, useControlView } from "./controlUi";
import { useControlText } from "./messages";
import {
  isPlaying,
  isTv,
  livePosition,
  playingNow,
  playsTogether,
  type RemoteDevice,
  type RemoteGroup,
  type RemoteSnapshot,
} from "./protocol";
import { RemoteScreen } from "./RemoteScreen";
import { useControlActions } from "./useControlActions";

/** Re-renders every second, so positions run along between reports. */
export function useServerNow(): number {
  const [now, setNow] = useState(() => controlClient.now());
  useEffect(() => {
    const timer = window.setInterval(() => setNow(controlClient.now()), 500);
    return () => window.clearInterval(timer);
  }, []);
  return now;
}

/** The browser's fullscreen element covers everything outside it. */
function useFullscreenElement(): Element | null {
  const [element, setElement] = useState(() => document.fullscreenElement);
  useEffect(() => {
    const update = () => setElement(document.fullscreenElement);
    document.addEventListener("fullscreenchange", update);
    return () => document.removeEventListener("fullscreenchange", update);
  }, []);
  return element;
}

export function DeviceIcon({ device, className }: { device: RemoteDevice; className?: string }) {
  const Icon = isTv(device) ? Tv : device.platform === "web" ? Laptop : Smartphone;
  return <Icon aria-hidden="true" className={cn("h-5 w-5 shrink-0", className)} />;
}

export function useTitleOf(device: RemoteDevice | undefined) {
  const { data } = useCatalogItemDetail(device?.content_id);
  if (!data) return { title: "", detail: "", poster: undefined, backdrop: undefined };
  const episode =
    data.season_number != null && data.episode_number != null
      ? `S${data.season_number} · E${data.episode_number}`
      : "";
  return {
    title: data.series_title || data.title,
    detail: data.series_title
      ? [episode, data.title].filter(Boolean).join(" · ")
      : data.year
        ? String(data.year)
        : "",
    poster: data.poster_url || undefined,
    backdrop: data.backdrop_url || undefined,
  };
}

function deviceName(snapshot: RemoteSnapshot, device: RemoteDevice, here: string): string {
  return device.id === snapshot.self_id ? `${device.name} (${here})` : device.name;
}

function PlayingCard({ device, snapshot }: { device: RemoteDevice; snapshot: RemoteSnapshot }) {
  const { control, text } = useControlActions();
  const title = useTitleOf(device);
  const now = useServerNow();
  const position = livePosition(device, snapshot.server_ms, now);
  const duration = device.controls?.duration ?? 0;
  const names = playsTogether(snapshot.devices, device)
    .map((d) => deviceName(snapshot, d, text("thisDevice").toLowerCase()))
    .join(", ");
  return (
    <div className="bg-accent/40 flex items-center gap-3 rounded-2xl p-3">
      <button
        type="button"
        onClick={() => openControl({ name: "remote", deviceId: device.id })}
        className="flex min-w-0 flex-1 items-center gap-3 text-start"
      >
        {title.poster ? (
          <img src={title.poster} alt="" className="h-20 w-14 shrink-0 rounded-lg object-cover" />
        ) : (
          <span className="bg-muted flex h-20 w-14 shrink-0 items-center justify-center rounded-lg">
            <DeviceIcon device={device} />
          </span>
        )}
        <span className="min-w-0 flex-1">
          <span className="block truncate font-semibold">{title.title || "…"}</span>
          {title.detail && (
            <span className="text-muted-foreground block truncate text-sm">{title.detail}</span>
          )}
          <span className="text-muted-foreground mt-1 flex items-center gap-1.5 text-xs">
            <DeviceIcon device={device} className="h-3.5 w-3.5" />
            <span className="truncate">{names}</span>
          </span>
          <span className="bg-muted mt-2 block h-1 overflow-hidden rounded-full">
            <span
              className="bg-primary block h-full"
              style={{ width: duration ? `${Math.min(100, (position / duration) * 100)}%` : 0 }}
            />
          </span>
          <span className="text-muted-foreground mt-1 block text-xs tabular-nums">
            {device.paused ? `${text("paused")} · ` : ""}
            {formatTime(position)}
            {duration ? ` / ${formatTime(duration)}` : ""}
          </span>
        </span>
      </button>
      <Button
        size="icon"
        variant="secondary"
        aria-label={text(device.paused ? "play" : "pause")}
        onClick={() => void control(device, { action: device.paused ? "play" : "pause" })}
      >
        {device.paused ? <Play className="h-4 w-4" /> : <Pause className="h-4 w-4" />}
      </Button>
      <Button
        size="icon"
        variant="ghost"
        aria-label={text("stopAll")}
        onClick={() => void control(device, { action: "stop_all" })}
      >
        <Square className="h-4 w-4" />
      </Button>
    </div>
  );
}

function SectionTitle({ children }: { children: ReactNode }) {
  return <h3 className="text-muted-foreground mt-5 mb-2 text-sm font-medium">{children}</h3>;
}

function Overview({ snapshot }: { snapshot: RemoteSnapshot }) {
  const text = useControlText();
  const { ask } = useControlActions();
  const playing = playingNow(snapshot.devices);
  const idle = snapshot.devices.filter((device) => !isPlaying(device));
  const others = snapshot.devices.some((device) => device.id !== snapshot.self_id);
  return (
    <>
      <SectionTitle>{text("playingNow")}</SectionTitle>
      <div className="space-y-2">
        {playing.map((device) => (
          <PlayingCard key={device.id} device={device} snapshot={snapshot} />
        ))}
        {playing.length === 0 && (
          <p className="text-muted-foreground text-sm">{text("nothingPlaying")}</p>
        )}
      </div>
      {idle.length > 0 && <SectionTitle>{text("readyDevices")}</SectionTitle>}
      <ul className="space-y-1">
        {idle.map((device) => (
          <li key={device.id} className="flex items-center gap-3 rounded-xl px-2 py-2">
            <DeviceIcon device={device} className="text-muted-foreground" />
            <span className="min-w-0 flex-1 truncate">
              {deviceName(snapshot, device, text("thisDevice").toLowerCase())}
            </span>
          </li>
        ))}
      </ul>
      {!others && <p className="text-muted-foreground mt-3 text-sm">{text("noDevices")}</p>}
      {snapshot.groups.length > 0 && <SectionTitle>{text("groups")}</SectionTitle>}
      <ul className="space-y-1">
        {snapshot.groups.map((group) => (
          <li key={group.id} className="flex items-center gap-3 rounded-xl px-2 py-1">
            <Users className="text-muted-foreground h-5 w-5 shrink-0" aria-hidden="true" />
            <span className="min-w-0 flex-1 truncate">{group.name}</span>
            <Button
              size="icon"
              variant="ghost"
              aria-label={text("deleteGroup", { name: group.name })}
              onClick={() => void ask({ action: "delete_group", group_id: group.id })}
            >
              <Trash2 className="h-4 w-4" />
            </Button>
          </li>
        ))}
      </ul>
    </>
  );
}

function SaveGroup({ deviceIds }: { deviceIds: string[] }) {
  const { ask, text } = useControlActions();
  const [name, setName] = useState<string | null>(null);
  if (name === null)
    return (
      <Button variant="ghost" size="sm" onClick={() => setName("")}>
        <Users className="h-4 w-4" /> {text("saveGroup")}
      </Button>
    );
  return (
    <form
      className="flex w-full items-center gap-2"
      onSubmit={(event) => {
        event.preventDefault();
        if (!name.trim()) return;
        void ask({ action: "save_group", name: name.trim(), target_ids: deviceIds }).then((ok) => {
          if (ok) setName(null);
        });
      }}
    >
      <Input
        autoFocus
        maxLength={60}
        value={name}
        placeholder={text("groupName")}
        aria-label={text("groupName")}
        onChange={(event) => setName(event.target.value)}
      />
      <Button type="submit" size="sm" disabled={!name.trim()}>
        {text("save")}
      </Button>
      <Button type="button" size="sm" variant="ghost" onClick={() => setName(null)}>
        {text("cancel")}
      </Button>
    </form>
  );
}

function Screens({ source, snapshot }: { source: RemoteDevice; snapshot: RemoteSnapshot }) {
  const { playOn, busy, text } = useControlActions();
  const title = useTitleOf(source);
  const current = playsTogether(snapshot.devices, source).map((device) => device.id);
  const [picked, setPicked] = useState<string[] | null>(null);
  // Only a screen that plays this, or nothing, can join.
  const choices = snapshot.devices.filter(
    (device) => current.includes(device.id) || !isPlaying(device),
  );
  const chosen = (picked ?? current).filter((id) => choices.some((device) => device.id === id));
  const toggle = (id: string) =>
    setPicked(chosen.includes(id) ? chosen.filter((other) => other !== id) : [...chosen, id]);
  const tvs = choices.filter(isTv).map((device) => device.id);
  const available = (group: RemoteGroup) =>
    group.device_ids.filter((id) => choices.some((device) => device.id === id));
  // The device you hold comes first.
  const sorted = [...choices].sort(
    (a, b) => Number(b.id === snapshot.self_id) - Number(a.id === snapshot.self_id),
  );
  return (
    <>
      {title.title && (
        <p className="text-muted-foreground mt-1 truncate text-sm">
          {[title.title, title.detail].filter(Boolean).join(" · ")}
        </p>
      )}
      <p className="text-muted-foreground mt-2 text-sm">{text("playOnHint")}</p>
      {tvs.length > 1 && (
        <Button className="mt-4 w-full" disabled={busy} onClick={() => void playOn(source, tvs)}>
          <Tv className="h-4 w-4" /> {text("allTvs")}
        </Button>
      )}
      {snapshot.groups.map((group) => (
        <Button
          key={group.id}
          variant="secondary"
          className="mt-2 w-full"
          disabled={busy || available(group).length === 0}
          onClick={() => void playOn(source, available(group))}
        >
          <Users className="h-4 w-4" />
          <span className="truncate">{text("playGroup", { name: group.name })}</span>
        </Button>
      ))}
      <ul className="mt-4 space-y-1">
        {sorted.map((device) => (
          <li key={device.id}>
            <label className="hover:bg-accent/50 flex min-h-12 cursor-pointer items-center gap-3 rounded-xl px-3 py-2">
              <DeviceIcon device={device} className="text-muted-foreground" />
              <span className="min-w-0 flex-1">
                <span className="block truncate">
                  {device.id === snapshot.self_id ? text("thisDevice") : device.name}
                </span>
                {current.includes(device.id) && (
                  <span className="text-primary block text-xs">
                    {text(device.paused ? "paused" : "playing")}
                  </span>
                )}
              </span>
              <Checkbox
                checked={chosen.includes(device.id)}
                disabled={busy}
                onCheckedChange={() => toggle(device.id)}
              />
            </label>
          </li>
        ))}
      </ul>
      {sorted.length < 2 && (
        <p className="text-muted-foreground mt-3 text-sm">{text("noDevices")}</p>
      )}
      <div className="mt-4 flex flex-wrap items-center justify-between gap-2">
        {chosen.length > 1 ? <SaveGroup deviceIds={chosen} /> : <span />}
        <Button disabled={busy} onClick={() => void playOn(source, chosen)}>
          {busy ? `${text("connecting")}…` : text("apply")}
        </Button>
      </div>
    </>
  );
}

/** The DavyFlix Control dialog: overview, screen picker and remote. */
export function ControlPanel() {
  const view = useControlView();
  const text = useControlText();
  const { available, snapshot } = useControl();
  const container = useFullscreenElement() as HTMLElement | null;
  const device = useMemo(
    () =>
      view && view.name !== "overview"
        ? snapshot?.devices.find((candidate) => candidate.id === view.deviceId)
        : undefined,
    [snapshot, view],
  );
  if (!view) return null;
  const playing = isPlaying(device);
  const remote = view.name === "remote" && playing && snapshot;
  const screens = view.name === "screens" && playing && snapshot;
  return (
    <DialogPrimitive.Root open onOpenChange={(open) => !open && openControl(null)}>
      <DialogPrimitive.Portal container={container ?? undefined}>
        <DialogPrimitive.Overlay className="fixed inset-0 z-[70] bg-black/60" />
        <DialogPrimitive.Content
          aria-describedby={undefined}
          onClick={(event) => event.stopPropagation()}
          className={cn(
            "bg-background text-foreground fixed z-[70] overflow-y-auto outline-none",
            remote
              ? "inset-0"
              : "border-border inset-x-0 bottom-0 max-h-[88dvh] rounded-t-3xl border p-5 pb-[max(1.25rem,env(safe-area-inset-bottom))] sm:inset-auto sm:top-1/2 sm:left-1/2 sm:w-full sm:max-w-lg sm:-translate-x-1/2 sm:-translate-y-1/2 sm:rounded-3xl",
          )}
        >
          <div
            className={cn(
              "flex items-center gap-2",
              remote &&
                "relative z-10 mx-auto max-w-2xl p-4 pt-[max(1rem,env(safe-area-inset-top))]",
            )}
          >
            {view.name !== "overview" && (
              <Button
                size="icon"
                variant="ghost"
                aria-label={text("back")}
                onClick={() => openControl({ name: "overview" })}
              >
                <ArrowLeft className="h-5 w-5" />
              </Button>
            )}
            <DialogPrimitive.Title className="min-w-0 flex-1 truncate text-lg font-semibold">
              {remote ? device?.name : screens ? text("playOn") : text("title")}
            </DialogPrimitive.Title>
            <DialogPrimitive.Close asChild>
              <Button size="icon" variant="ghost" aria-label={text("close")}>
                <X className="h-5 w-5" />
              </Button>
            </DialogPrimitive.Close>
          </div>
          {remote ? (
            <RemoteScreen key={view.deviceId} device={device} snapshot={snapshot} />
          ) : screens ? (
            <Screens key={view.deviceId} source={device} snapshot={snapshot} />
          ) : available && snapshot ? (
            <>
              <p className="text-muted-foreground text-sm">{text("subtitle")}</p>
              <Overview snapshot={snapshot} />
            </>
          ) : (
            <p className="text-muted-foreground mt-3 text-sm">{text("unavailable")}</p>
          )}
        </DialogPrimitive.Content>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  );
}

/** Another device wants to continue here. */
export function PlayHereRequest() {
  const { request } = useControl();
  const text = useControlText();
  const container = useFullscreenElement() as HTMLElement | null;
  const [remember, setRemember] = useState(false);
  const title = useTitleOf(
    request
      ? ({ id: "", name: "", platform: "", content_id: request.content_id } as RemoteDevice)
      : undefined,
  );
  if (!request) return null;
  const answer = (ready: boolean) => {
    controlClient.answerRequest(ready, remember);
    setRemember(false);
  };
  return (
    <DialogPrimitive.Root open onOpenChange={(open) => !open && answer(false)}>
      <DialogPrimitive.Portal container={container ?? undefined}>
        <DialogPrimitive.Overlay className="fixed inset-0 z-[80] bg-black/60" />
        <DialogPrimitive.Content className="bg-background border-border fixed top-1/2 left-1/2 z-[80] w-[calc(100%-2rem)] max-w-md -translate-x-1/2 -translate-y-1/2 rounded-3xl border p-6 outline-none">
          <DialogPrimitive.Title className="text-lg font-semibold">
            {text("requestTitle")}
          </DialogPrimitive.Title>
          <DialogPrimitive.Description className="text-muted-foreground mt-2 text-sm">
            {text("requestBody", {
              name: request.requested_by_name || request.source_name || text("requestAnother"),
            })}
          </DialogPrimitive.Description>
          {title.title && (
            <p className="mt-3 font-medium">
              {[title.title, title.detail].filter(Boolean).join(" · ")}
            </p>
          )}
          {request.requested_by && (
            <label className="mt-4 flex cursor-pointer items-center gap-2 text-sm">
              <Checkbox
                checked={remember}
                onCheckedChange={(checked) => setRemember(checked === true)}
              />
              {text("requestRemember")}
            </label>
          )}
          <div className="mt-5 flex justify-end gap-2">
            <Button variant="ghost" onClick={() => answer(false)}>
              {text("requestNo")}
            </Button>
            <Button autoFocus onClick={() => answer(true)}>
              {text("requestYes")}
            </Button>
          </div>
        </DialogPrimitive.Content>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  );
}
