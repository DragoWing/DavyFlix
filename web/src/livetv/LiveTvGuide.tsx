import { useMemo } from "react";
import { Heart, Loader2, Tv } from "lucide-react";

import { cn } from "@/lib/utils";

import { useIptvGuideRows, type IptvChannel, type IptvProgramme } from "./api";
import { useLiveTvText } from "./messages";
import { formatTime, useNow } from "./time";

/** Hours of guide shown from the start of the current hour. */
const GUIDE_HOURS = 8;
/** Horizontal scale of the timeline. */
const PX_PER_MINUTE = 5;
const CHANNEL_COLUMN_PX = 216;
const ROW_PX = 64;

interface LiveTvGuideProps {
  channels: IptvChannel[];
  playingId?: string;
  onPlay: (channel: IptvChannel) => void;
  onToggleFavorite: (channel: IptvChannel) => void;
}

/**
 * Channels and programme guide in one grid: each row is a channel (logo,
 * number, name, favourite heart) followed by its programmes on a shared
 * timeline from the start of the current hour, with a line at the current
 * time. Choosing the channel or the programme on now starts it.
 */
export function LiveTvGuide({ channels, playingId, onPlay, onToggleFavorite }: LiveTvGuideProps) {
  const text = useLiveTvText();
  const now = useNow(30_000);
  const ids = useMemo(() => channels.map((c) => c.id), [channels]);
  const guide = useIptvGuideRows(ids, GUIDE_HOURS);

  const start = guide.start ?? startOfHour(now);
  const end = guide.end ?? start + GUIDE_HOURS * 3_600_000;
  const totalMinutes = (end - start) / 60_000;
  const width = totalMinutes * PX_PER_MINUTE;
  const nowOffset = ((now - start) / 60_000) * PX_PER_MINUTE;

  const ticks = useMemo(() => {
    const out: number[] = [];
    for (let t = start; t < end; t += 30 * 60_000) out.push(t);
    return out;
  }, [start, end]);

  return (
    <div className="surface-panel-subtle relative overflow-hidden rounded-2xl border">
      <div className="overflow-x-auto">
        <div style={{ width: CHANNEL_COLUMN_PX + width }} className="relative">
          {/* Time ruler */}
          <div className="bg-background/95 sticky top-0 z-20 flex border-b backdrop-blur">
            <div
              style={{ width: CHANNEL_COLUMN_PX }}
              className="bg-background/95 text-muted-foreground sticky start-0 z-10 flex shrink-0 items-center border-e ps-3 text-xs"
            >
              {guide.loading ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
              ) : null}
            </div>
            <div className="relative h-9" style={{ width }}>
              {ticks.map((t) => (
                <span
                  key={t}
                  className="text-muted-foreground absolute top-0 flex h-full items-center border-s ps-2 text-xs tabular-nums"
                  style={{ insetInlineStart: ((t - start) / 60_000) * PX_PER_MINUTE }}
                >
                  {formatTime(new Date(t).toISOString())}
                </span>
              ))}
            </div>
          </div>

          {channels.map((channel) => {
            const programmes = guide.rows.get(channel.id) ?? [];
            return (
              <div key={channel.id} className="flex border-b last:border-b-0">
                <ChannelCell
                  channel={channel}
                  active={playingId === channel.id}
                  onPlay={() => onPlay(channel)}
                  onToggleFavorite={() => onToggleFavorite(channel)}
                />
                <div className="relative" style={{ width, height: ROW_PX }}>
                  {programmes.map((p) => (
                    <ProgrammeCell
                      key={p.start}
                      programme={p}
                      start={start}
                      end={end}
                      now={now}
                      onPlay={() => onPlay(channel)}
                    />
                  ))}
                  {programmes.length === 0 ? (
                    <NoGuide
                      channel={channel}
                      loaded={guide.loaded.has(channel.id)}
                      offset={Math.max(nowOffset, 0)}
                      label={text("guide.noProgrammes")}
                    />
                  ) : null}
                </div>
              </div>
            );
          })}

          {/* Current time */}
          {nowOffset >= 0 && nowOffset <= width ? (
            <div
              className="bg-primary pointer-events-none absolute top-0 bottom-0 z-10 w-0.5"
              style={{ insetInlineStart: CHANNEL_COLUMN_PX + nowOffset }}
              aria-hidden="true"
            />
          ) : null}
        </div>
      </div>
    </div>
  );
}

function startOfHour(t: number): number {
  const d = new Date(t);
  d.setUTCMinutes(0, 0, 0);
  return d.getTime();
}

function ChannelCell({
  channel,
  active,
  onPlay,
  onToggleFavorite,
}: {
  channel: IptvChannel;
  active: boolean;
  onPlay: () => void;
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
        "bg-background/95 sticky start-0 z-10 flex shrink-0 items-center border-e",
        active && "bg-primary/10",
      )}
    >
      <button
        type="button"
        onClick={onToggleFavorite}
        aria-pressed={channel.is_favorite}
        aria-label={favoriteLabel}
        title={favoriteLabel}
        className="text-muted-foreground hover:text-foreground focus-visible:ring-ring flex h-full w-9 shrink-0 items-center justify-center focus-visible:ring-2 focus-visible:outline-none focus-visible:ring-inset"
      >
        <Heart
          className={cn("h-4 w-4", channel.is_favorite && "fill-rose-500 text-rose-500")}
          aria-hidden="true"
        />
      </button>
      <button
        type="button"
        onClick={onPlay}
        aria-current={active ? "true" : undefined}
        className={cn(
          "hover:bg-muted focus-visible:ring-ring flex h-full min-w-0 flex-1 items-center gap-2 pe-2 text-start focus-visible:ring-2 focus-visible:outline-none focus-visible:ring-inset",
          active && "text-primary",
        )}
      >
        <span className="flex h-8 w-11 shrink-0 items-center justify-center">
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
            <Tv className="text-muted-foreground h-4 w-4" aria-hidden="true" />
          )}
        </span>
        <span className="min-w-0">
          {channel.number ? (
            <span className="text-muted-foreground block text-[11px] tabular-nums">
              {channel.number}
            </span>
          ) : null}
          <span className="line-clamp-2 text-xs font-medium">{channel.name}</span>
        </span>
      </button>
    </div>
  );
}

/**
 * A row without guide data: while its chunk loads, the now/next the channel
 * list already carries; once loaded, a short note.
 */
function NoGuide({
  channel,
  loaded,
  offset,
  label,
}: {
  channel: IptvChannel;
  loaded: boolean;
  offset: number;
  label: string;
}) {
  const text = loaded ? label : (channel.now?.title ?? "");
  if (!text) return null;
  return (
    <span
      className="text-muted-foreground absolute inset-y-0 flex items-center text-xs"
      style={{ insetInlineStart: offset + 8 }}
    >
      {text}
    </span>
  );
}

function ProgrammeCell({
  programme,
  start,
  end,
  now,
  onPlay,
}: {
  programme: IptvProgramme;
  start: number;
  end: number;
  now: number;
  onPlay: () => void;
}) {
  const text = useLiveTvText();
  const a = Math.max(Date.parse(programme.start), start);
  const b = Math.min(Date.parse(programme.end), end);
  if (b <= a) return null;
  const left = ((a - start) / 60_000) * PX_PER_MINUTE;
  const cellWidth = ((b - a) / 60_000) * PX_PER_MINUTE;
  const live = Date.parse(programme.start) <= now && now < Date.parse(programme.end);
  const past = Date.parse(programme.end) <= now;
  const label = `${formatTime(programme.start)}–${formatTime(programme.end)} ${programme.title}`;
  return (
    <button
      type="button"
      onClick={live ? onPlay : undefined}
      disabled={!live}
      title={programme.description ? `${label}\n\n${programme.description}` : label}
      aria-label={label}
      className={cn(
        "absolute top-1 bottom-1 overflow-hidden rounded-lg border px-2 py-1 text-start transition-colors focus-visible:ring-2 focus-visible:outline-none",
        live
          ? "bg-primary/15 border-primary/40 hover:bg-primary/25 focus-visible:ring-ring cursor-pointer"
          : "bg-muted/40 cursor-default",
        past && "opacity-50",
      )}
      style={{ insetInlineStart: left + 1, width: Math.max(cellWidth - 2, 4) }}
    >
      <span className="block truncate text-xs font-medium">
        {live ? (
          <span className="text-primary me-1 text-[10px] font-bold uppercase">
            {text("guide.now")}
          </span>
        ) : null}
        {programme.title}
      </span>
      <span className="text-muted-foreground block truncate text-[11px] tabular-nums">
        {formatTime(programme.start)}
        {programme.subtitle ? ` · ${programme.subtitle}` : ""}
      </span>
    </button>
  );
}
