import { useMemo } from "react";
import { Tv } from "lucide-react";

import { cn } from "@/lib/utils";

import type { IptvChannel } from "./api";
import { useLiveTvText } from "./messages";
import { currentProgrammes, minutesLeft, programmeProgress, useNow } from "./time";

/** Enough to choose from without loading artwork for a whole provider. */
const MAX_CARDS = 24;

/**
 * DavyFlix fork: "On now", what the viewer's own channels play at this
 * moment: the DavyFlix Live channels first, then the favourites and the
 * recently watched channels, then the rest of the lineup.
 */
export function LiveTvOnNow({
  channels,
  recents,
  playingId,
  onActivate,
}: {
  channels: IptvChannel[];
  recents: IptvChannel[];
  playingId: string | null;
  onActivate: (channel: IptvChannel) => void;
}) {
  const text = useLiveTvText();
  const nowMs = useNow(30_000);
  const cards = useMemo(() => {
    const ordered = [
      ...channels.filter((ch) => ch.kind === "library"),
      ...channels.filter((ch) => ch.is_favorite),
      ...recents,
      ...channels,
    ];
    const seen = new Set<string>();
    const out: { channel: IptvChannel; now: NonNullable<IptvChannel["now"]> }[] = [];
    for (const channel of ordered) {
      if (out.length >= MAX_CARDS) break;
      if (seen.has(channel.id)) continue;
      seen.add(channel.id);
      const { now } = currentProgrammes(channel, nowMs);
      if (now) out.push({ channel, now });
    }
    return out;
  }, [channels, recents, nowMs]);
  if (cards.length === 0) return null;

  return (
    <section aria-label={text("onNow.title")} className="mb-5">
      <h2 className="mb-2.5 text-lg font-semibold">{text("onNow.title")}</h2>
      <ul className="flex gap-3 overflow-x-auto pb-2">
        {cards.map(({ channel, now }) => {
          const playing = channel.id === playingId;
          return (
            <li key={channel.id} className="w-56 shrink-0">
              <button
                type="button"
                onClick={() => onActivate(channel)}
                aria-current={playing ? "true" : undefined}
                className={cn(
                  "surface-panel focus-visible:ring-ring block w-full overflow-hidden rounded-xl border text-start transition-colors focus-visible:ring-2 focus-visible:outline-none",
                  playing ? "border-red-500" : "hover:border-primary/60",
                )}
              >
                <span
                  className="relative flex aspect-video items-center justify-center bg-black/60"
                  style={
                    channel.color
                      ? { backgroundImage: `linear-gradient(135deg, ${channel.color}66, #0b0c10)` }
                      : undefined
                  }
                >
                  {now.image_url ? (
                    <img
                      src={now.image_url}
                      alt=""
                      loading="lazy"
                      className="h-full w-full object-cover"
                    />
                  ) : channel.logo_url ? (
                    <img
                      src={channel.logo_url}
                      alt=""
                      loading="lazy"
                      className="max-h-[60%] max-w-[60%] object-contain"
                    />
                  ) : (
                    <Tv className="h-8 w-8 text-white/50" aria-hidden="true" />
                  )}
                  <span className="absolute start-2 top-2 max-w-[90%] truncate rounded bg-black/75 px-1.5 py-0.5 text-[11px] font-medium text-white">
                    {channel.name}
                  </span>
                  <span className="absolute inset-x-0 bottom-0 h-1 bg-white/20">
                    <span
                      className="block h-full bg-red-500"
                      style={{ width: `${programmeProgress(now, nowMs) * 100}%` }}
                    />
                  </span>
                </span>
                <span className="block px-3 py-2">
                  <span className="block truncate text-sm font-medium">{now.title}</span>
                  <span className="text-muted-foreground block truncate text-xs">
                    {now.subtitle ? `${now.subtitle} · ` : ""}
                    {text("info.minutesLeft", { count: minutesLeft(now, nowMs) })}
                  </span>
                </span>
              </button>
            </li>
          );
        })}
      </ul>
    </section>
  );
}
