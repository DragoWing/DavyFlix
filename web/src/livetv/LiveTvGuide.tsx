import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { Heart, Loader2, Tv } from "lucide-react";

import { formatLocale } from "@/lib/appLocale";
import { cn } from "@/lib/utils";

import { useIptvGuideRows, type IptvChannel, type IptvProgramme } from "./api";
import { useLiveTvText } from "./messages";
import { formatTime, programmeProgress, useNow } from "./time";

/** Hours of guide shown from the start of the current hour. */
const GUIDE_HOURS = 12;
/** Horizontal scale of the timeline: half an hour is 180px. */
const PX_PER_MINUTE = 6;
const CHANNEL_COLUMN_PX = 248;
const ROW_PX = 56;
/** Rows rendered per step; more follow as the guide scrolls down. */
const ROW_PAGE = 80;
/** Start loading the next rows this far before the bottom. */
const GROW_MARGIN_PX = 900;

/** What the info panel shows: a channel, and optionally one of its programmes. */
export interface GuideSelection {
  channelId: string;
  programme: IptvProgramme | null;
}

interface LiveTvGuideProps {
  channels: IptvChannel[];
  playingId?: string;
  selected: GuideSelection | null;
  onSelect: (channel: IptvChannel, programme: IptvProgramme | null) => void;
  onActivate: (channel: IptvChannel, programme: IptvProgramme | null) => void;
  onToggleFavorite: (channel: IptvChannel) => void;
}

/**
 * The TV guide in the layout of IPTV set-top boxes: a sticky column of
 * channels (number, logo, name, favourite heart) and, to its right, each
 * channel's programmes as bars on one horizontal timeline with a red line at
 * the current time. Hovering or focusing a programme shows it in the info
 * panel above; choosing one that is on now (or the channel) plays it in the
 * preview, and choosing the playing channel again opens full screen.
 *
 * The arrow keys move through the grid like a remote: up and down to the
 * programme at the same time on the next channel, left and right along the
 * row.
 */
export function LiveTvGuide({
  channels,
  playingId,
  selected,
  onSelect,
  onActivate,
  onToggleFavorite,
}: LiveTvGuideProps) {
  const text = useLiveTvText();
  const now = useNow(30_000);
  const scroller = useRef<HTMLDivElement>(null);
  const [paging, setPaging] = useState({ channels, limit: ROW_PAGE });
  const limit = paging.channels === channels ? paging.limit : ROW_PAGE;
  const visible = useMemo(() => channels.slice(0, limit), [channels, limit]);
  const ids = useMemo(() => visible.map((c) => c.id), [visible]);
  const guide = useIptvGuideRows(ids, GUIDE_HOURS);

  const start = guide.start ?? startOfHour(now);
  const end = guide.end ?? start + GUIDE_HOURS * 3_600_000;
  const width = ((end - start) / 60_000) * PX_PER_MINUTE;
  const nowOffset = ((now - start) / 60_000) * PX_PER_MINUTE;

  const ticks = useMemo(() => {
    const out: number[] = [];
    for (let t = start; t < end; t += 30 * 60_000) out.push(t);
    return out;
  }, [start, end]);

  // A new filter starts at the top, scrolled so "now" is near the left edge.
  useLayoutEffect(() => {
    const el = scroller.current;
    if (!el) return;
    el.scrollTop = 0;
    el.scrollLeft = Math.max(0, nowOffset - 90);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- only on a new channel list, not on every clock tick
  }, [channels, start]);

  const grow = () => {
    const el = scroller.current;
    if (!el || limit >= channels.length) return;
    if (el.scrollTop + el.clientHeight > el.scrollHeight - GROW_MARGIN_PX) {
      setPaging({ channels, limit: limit + ROW_PAGE });
    }
  };

  // A short list may not fill the box, so no scroll event would ever grow it.
  useEffect(grow);

  return (
    <div
      ref={scroller}
      onScroll={grow}
      onKeyDown={(e) => moveFocus(e, scroller.current)}
      className="relative h-full overflow-auto overscroll-contain"
      role="grid"
      aria-label={text("guide.title")}
      aria-rowcount={channels.length}
    >
      <div style={{ width: CHANNEL_COLUMN_PX + width }} className="relative">
        {/* Time ruler */}
        <div className="sticky top-0 z-30 flex h-9 border-b border-white/10 bg-[#0d0e12]">
          <div
            style={{ width: CHANNEL_COLUMN_PX }}
            className="sticky start-0 z-10 flex shrink-0 items-center gap-2 border-e border-white/10 bg-[#0d0e12] ps-4 text-xs font-medium text-white/60"
          >
            {new Date(now).toLocaleDateString(formatLocale(), {
              weekday: "short",
              day: "numeric",
              month: "short",
            })}
            {guide.loading ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
            ) : null}
          </div>
          <div className="relative h-full" style={{ width }}>
            {ticks.map((t) => (
              <span
                key={t}
                className="absolute top-0 flex h-full items-center border-s border-white/10 ps-2 text-xs text-white/55 tabular-nums"
                style={{ insetInlineStart: ((t - start) / 60_000) * PX_PER_MINUTE }}
              >
                {formatTime(new Date(t).toISOString())}
              </span>
            ))}
            {nowOffset >= 0 && nowOffset <= width ? (
              <span
                className="absolute top-1.5 z-10 -translate-x-1/2 rounded bg-red-600 px-1.5 py-0.5 text-[10px] font-bold text-white tabular-nums rtl:translate-x-1/2"
                style={{ insetInlineStart: nowOffset }}
              >
                {formatTime(new Date(now).toISOString())}
              </span>
            ) : null}
          </div>
        </div>

        {visible.map((channel, row) => {
          const programmes = guide.rows.get(channel.id) ?? [];
          const isSelectedChannel = selected?.channelId === channel.id;
          return (
            <div key={channel.id} className="flex border-b border-white/[0.06]" role="row">
              <ChannelCell
                channel={channel}
                row={row}
                playing={playingId === channel.id}
                selected={isSelectedChannel && selected?.programme == null}
                onFocus={() => onSelect(channel, null)}
                onActivate={() => onActivate(channel, null)}
                onToggleFavorite={() => onToggleFavorite(channel)}
              />
              <div className="relative" style={{ width, height: ROW_PX }}>
                {programmes.map((p) => (
                  <ProgrammeCell
                    key={p.start}
                    programme={p}
                    row={row}
                    start={start}
                    end={end}
                    now={now}
                    selected={isSelectedChannel && selected?.programme?.start === p.start}
                    playing={playingId === channel.id}
                    onFocus={() => onSelect(channel, p)}
                    onActivate={() => onActivate(channel, p)}
                  />
                ))}
                {programmes.length === 0 ? (
                  <NoGuideCell
                    channel={channel}
                    row={row}
                    loaded={guide.loaded.has(channel.id)}
                    start={start}
                    end={end}
                    width={width}
                    onFocus={() => onSelect(channel, null)}
                    onActivate={() => onActivate(channel, null)}
                  />
                ) : null}
              </div>
            </div>
          );
        })}

        {/* The red line at the current time, under the sticky channel column. */}
        {nowOffset >= 0 && nowOffset <= width ? (
          <div
            className="pointer-events-none absolute top-0 bottom-0 z-[5] w-0.5 bg-red-500 shadow-[0_0_8px_rgba(239,68,68,0.6)]"
            style={{ insetInlineStart: CHANNEL_COLUMN_PX + nowOffset }}
            aria-hidden="true"
          />
        ) : null}
      </div>
      {limit < channels.length ? (
        <div
          className="sticky start-0 flex w-full justify-center py-4"
          style={{ maxWidth: CHANNEL_COLUMN_PX }}
        >
          <Loader2 className="h-4 w-4 animate-spin text-white/50" aria-hidden="true" />
        </div>
      ) : null}
    </div>
  );
}

function startOfHour(t: number): number {
  const d = new Date(t);
  d.setUTCMinutes(0, 0, 0);
  return d.getTime();
}

/**
 * Remote-style focus movement. Every cell carries its row and the time span
 * it covers (the channel cell covers none), so up and down land on the
 * programme airing at the same moment on the neighbouring channel.
 */
function moveFocus(e: React.KeyboardEvent, root: HTMLElement | null) {
  if (!root) return;
  const current = (e.target as HTMLElement).closest<HTMLElement>("[data-guide-cell]");
  if (!current) return;
  const row = Number(current.dataset.row);
  const cellsIn = (r: number) =>
    Array.from(root.querySelectorAll<HTMLElement>(`[data-guide-cell][data-row="${r}"]`));
  let target: HTMLElement | undefined;
  switch (e.key) {
    case "ArrowLeft":
    case "ArrowRight": {
      const cells = cellsIn(row);
      const i = cells.indexOf(current);
      target = cells[i + (e.key === "ArrowRight" ? 1 : -1)];
      break;
    }
    case "ArrowUp":
    case "ArrowDown": {
      const cells = cellsIn(row + (e.key === "ArrowDown" ? 1 : -1));
      if (current.dataset.kind === "channel") {
        target = cells.find((c) => c.dataset.kind === "channel");
      } else {
        const at = (Number(current.dataset.from) + Number(current.dataset.to)) / 2;
        target =
          cells.find(
            (c) =>
              c.dataset.kind !== "channel" &&
              Number(c.dataset.from) <= at &&
              at < Number(c.dataset.to),
          ) ??
          cells.find((c) => c.dataset.kind !== "channel") ??
          cells[0];
      }
      break;
    }
    default:
      return;
  }
  if (target) {
    e.preventDefault();
    target.focus();
    target.scrollIntoView({ block: "nearest", inline: "nearest" });
  }
}

function ChannelCell({
  channel,
  row,
  playing,
  selected,
  onFocus,
  onActivate,
  onToggleFavorite,
}: {
  channel: IptvChannel;
  row: number;
  playing: boolean;
  selected: boolean;
  onFocus: () => void;
  onActivate: () => void;
  onToggleFavorite: () => void;
}) {
  const text = useLiveTvText();
  const favoriteLabel = text(channel.is_favorite ? "favorites.remove" : "favorites.add", {
    name: channel.name,
  });
  return (
    <div
      style={{ width: CHANNEL_COLUMN_PX, height: ROW_PX }}
      className={cn(
        "sticky start-0 z-20 flex shrink-0 items-center border-e border-white/10 bg-[#111216]",
        playing && "bg-[#1a1b21]",
      )}
      role="rowheader"
    >
      {playing ? (
        <span className="absolute inset-y-1 start-0 w-1 rounded-e bg-red-500" aria-hidden="true" />
      ) : null}
      <button
        type="button"
        data-guide-cell=""
        data-kind="channel"
        data-row={row}
        onFocus={onFocus}
        onMouseEnter={onFocus}
        onClick={onActivate}
        aria-current={playing ? "true" : undefined}
        className={cn(
          "flex h-full min-w-0 flex-1 items-center gap-3 ps-3 pe-1 text-start transition-colors outline-none hover:bg-white/[0.06] focus-visible:bg-white/10",
          selected && "bg-white/[0.08]",
        )}
      >
        <span
          className={cn(
            "w-9 shrink-0 text-end text-sm font-semibold tabular-nums",
            playing ? "text-red-400" : "text-white/50",
          )}
        >
          {channel.number || ""}
        </span>
        <span
          className="flex h-9 w-14 shrink-0 items-center justify-center rounded-md bg-white/[0.04] p-1"
          style={channel.color ? { backgroundColor: channel.color } : undefined}
        >
          {channel.logo_url ? (
            <img
              src={channel.logo_url}
              alt=""
              loading="lazy"
              decoding="async"
              className="max-h-full max-w-full object-contain"
              onError={(e) => {
                e.currentTarget.style.display = "none";
              }}
            />
          ) : (
            <Tv
              className={cn("h-4 w-4", channel.color ? "text-white/90" : "text-white/40")}
              aria-hidden="true"
            />
          )}
        </span>
        <span
          className={cn(
            "line-clamp-2 min-w-0 text-[13px] font-medium",
            playing ? "text-white" : "text-white/85",
          )}
        >
          {channel.name}
        </span>
      </button>
      <button
        type="button"
        onClick={onToggleFavorite}
        aria-pressed={channel.is_favorite}
        aria-label={favoriteLabel}
        title={favoriteLabel}
        tabIndex={-1}
        className="flex h-full w-9 shrink-0 items-center justify-center text-white/35 hover:text-white focus-visible:outline-none"
      >
        <Heart
          className={cn("h-4 w-4", channel.is_favorite && "fill-rose-500 text-rose-500")}
          aria-hidden="true"
        />
      </button>
    </div>
  );
}

function ProgrammeCell({
  programme,
  row,
  start,
  end,
  now,
  selected,
  playing,
  onFocus,
  onActivate,
}: {
  programme: IptvProgramme;
  row: number;
  start: number;
  end: number;
  now: number;
  selected: boolean;
  playing: boolean;
  onFocus: () => void;
  onActivate: () => void;
}) {
  const from = Date.parse(programme.start);
  const to = Date.parse(programme.end);
  const a = Math.max(from, start);
  const b = Math.min(to, end);
  if (b <= a) return null;
  const left = ((a - start) / 60_000) * PX_PER_MINUTE;
  const cellWidth = ((b - a) / 60_000) * PX_PER_MINUTE;
  const live = from <= now && now < to;
  const past = to <= now;
  const label = `${formatTime(programme.start)}–${formatTime(programme.end)} ${programme.title}`;
  return (
    <button
      type="button"
      data-guide-cell=""
      data-kind="programme"
      data-row={row}
      data-from={from}
      data-to={to}
      onFocus={onFocus}
      onMouseEnter={onFocus}
      onClick={onActivate}
      aria-label={label}
      className={cn(
        "absolute top-[3px] bottom-[3px] overflow-clip rounded-md text-start transition-colors outline-none",
        live
          ? "bg-white/[0.09] hover:bg-white/[0.14]"
          : past
            ? "bg-white/[0.025] text-white/40 hover:bg-white/[0.06]"
            : "bg-white/[0.045] hover:bg-white/[0.09]",
        live && playing && "bg-red-500/[0.14] hover:bg-red-500/20",
        "focus-visible:bg-white/[0.16] focus-visible:ring-2 focus-visible:ring-white/80",
        selected && "ring-1 ring-white/50",
      )}
      style={{ insetInlineStart: left + 1, width: Math.max(cellWidth - 2, 4) }}
    >
      {live ? (
        <span
          className="absolute inset-y-0 start-0 bg-white/[0.06]"
          style={{ width: `${programmeProgress(programme, now) * 100}%` }}
          aria-hidden="true"
        />
      ) : null}
      {/* Sticky, so a programme that began before the visible part keeps its title in view. */}
      <span
        className="sticky block w-fit max-w-full px-2.5"
        style={{ insetInlineStart: CHANNEL_COLUMN_PX }}
      >
        <span className="block truncate pt-1.5 text-[13px] font-medium">{programme.title}</span>
        <span className="block truncate text-[11px] text-white/45 tabular-nums">
          {formatTime(programme.start)} – {formatTime(programme.end)}
        </span>
      </span>
    </button>
  );
}

/**
 * A row without guide data: the whole window as one block with the channel
 * name, like a set-top box; while its rows load, the now/next the channel
 * list already carries.
 */
function NoGuideCell({
  channel,
  row,
  loaded,
  start,
  end,
  width,
  onFocus,
  onActivate,
}: {
  channel: IptvChannel;
  row: number;
  loaded: boolean;
  start: number;
  end: number;
  width: number;
  onFocus: () => void;
  onActivate: () => void;
}) {
  const text = useLiveTvText();
  const label = loaded ? text("guide.noProgrammes") : (channel.now?.title ?? "");
  return (
    <button
      type="button"
      data-guide-cell=""
      data-kind="programme"
      data-row={row}
      data-from={start}
      data-to={end}
      onFocus={onFocus}
      onMouseEnter={onFocus}
      onClick={onActivate}
      className="absolute start-px top-[3px] bottom-[3px] overflow-clip rounded-md bg-white/[0.03] text-start text-[13px] text-white/40 outline-none hover:bg-white/[0.07] focus-visible:bg-white/[0.12] focus-visible:ring-2 focus-visible:ring-white/80"
      style={{ width: width - 2 }}
    >
      <span className="sticky inline-block px-3" style={{ insetInlineStart: CHANNEL_COLUMN_PX }}>
        {label || channel.name}
      </span>
    </button>
  );
}
