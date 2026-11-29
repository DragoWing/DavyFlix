import { useMemo } from "react";
import { Loader2, Tv } from "lucide-react";

import { cn } from "@/lib/utils";

import { useIptvGuide, type IptvChannel, type IptvProgramme } from "./api";
import { useLiveTvText } from "./messages";
import { formatTime, useNow } from "./time";

/** Hours of guide shown from the start of the current hour. */
const GUIDE_HOURS = 6;
/** Horizontal scale of the timeline. */
const PX_PER_MINUTE = 5;
const CHANNEL_COLUMN_PX = 176;
const ROW_PX = 64;
/** The guide endpoint takes at most 300 channels per request. */
const MAX_GUIDE_CHANNELS = 300;

interface LiveTvGuideProps {
  channels: IptvChannel[];
  playingId?: string;
  onPlay: (channel: IptvChannel) => void;
}

/**
 * The programme guide: one row per channel on a shared timeline from the
 * start of the current hour, with a line at the current time. Choosing a
 * programme that is on now, or the channel itself, starts the channel.
 */
export function LiveTvGuide({ channels, playingId, onPlay }: LiveTvGuideProps) {
  const text = useLiveTvText();
  const now = useNow(30_000);
  const ids = useMemo(() => channels.slice(0, MAX_GUIDE_CHANNELS).map((c) => c.id), [channels]);
  const guide = useIptvGuide(ids, GUIDE_HOURS);
  const rows = useMemo(
    () => new Map((guide.data?.items ?? []).map((row) => [row.channel_id, row.programmes])),
    [guide.data],
  );

  const start = guide.data ? Date.parse(guide.data.start) : startOfHour(now);
  const end = guide.data ? Date.parse(guide.data.end) : start + GUIDE_HOURS * 3_600_000;
  const totalMinutes = (end - start) / 60_000;
  const width = totalMinutes * PX_PER_MINUTE;
  const nowOffset = ((now - start) / 60_000) * PX_PER_MINUTE;

  const hours = useMemo(() => {
    const out: number[] = [];
    for (let t = start; t < end; t += 30 * 60_000) out.push(t);
    return out;
  }, [start, end]);

  return (
    <div className="surface-panel-subtle relative overflow-hidden rounded-2xl border">
      {guide.isLoading ? (
        <div className="bg-background/60 absolute inset-0 z-30 flex items-center justify-center">
          <Loader2 className="text-muted-foreground h-5 w-5 animate-spin" aria-hidden="true" />
        </div>
      ) : null}
      <div className="overflow-x-auto">
        <div style={{ width: CHANNEL_COLUMN_PX + width }} className="relative">
          {/* Time ruler */}
          <div className="bg-background/95 sticky top-0 z-20 flex border-b backdrop-blur">
            <div
              style={{ width: CHANNEL_COLUMN_PX }}
              className="bg-background/95 sticky start-0 z-10 shrink-0 border-e"
            />
            <div className="relative h-9" style={{ width }}>
              {hours.map((t) => (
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

          {channels.map((channel) => (
            <div key={channel.id} className="flex border-b last:border-b-0">
              <button
                type="button"
                onClick={() => onPlay(channel)}
                style={{ width: CHANNEL_COLUMN_PX, height: ROW_PX }}
                className={cn(
                  "bg-background/95 hover:bg-muted focus-visible:ring-ring sticky start-0 z-10 flex shrink-0 items-center gap-2 border-e px-2 text-start focus-visible:ring-2 focus-visible:outline-none focus-visible:ring-inset",
                  playingId === channel.id && "text-primary",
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
                    />
                  ) : (
                    <Tv className="text-muted-foreground h-4 w-4" aria-hidden="true" />
                  )}
                </span>
                <span className="line-clamp-2 text-xs font-medium">{channel.name}</span>
              </button>
              <div className="relative" style={{ width, height: ROW_PX }}>
                {(rows.get(channel.id) ?? []).map((p) => (
                  <ProgrammeCell
                    key={p.start}
                    programme={p}
                    start={start}
                    end={end}
                    now={now}
                    onPlay={() => onPlay(channel)}
                  />
                ))}
                {guide.data && (rows.get(channel.id)?.length ?? 0) === 0 ? (
                  <span className="text-muted-foreground absolute inset-y-0 start-2 flex items-center text-xs">
                    {text("guide.noProgrammes")}
                  </span>
                ) : null}
              </div>
            </div>
          ))}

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
