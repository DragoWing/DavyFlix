import { useDeferredValue, useId, useState, type ReactNode } from "react";
import { X } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { cn } from "@/lib/utils";

import {
  useLivePreview,
  useLiveSeriesByIds,
  useLiveSeriesSearch,
  type LiveOption,
  type LivePreviewBody,
  type LiveRule,
} from "./adminApi";
import { namesSomething } from "./channelRule";
import { useLiveTvText } from "./messages";
import { formatTime } from "./time";

/** What the channel would play, and how it could begin. */
export function ChannelPreview({ body }: { body: LivePreviewBody }) {
  const text = useLiveTvText();
  // The deferred rule may still be the one from before anything was picked.
  const counted = useDeferredValue(body);
  const preview = useLivePreview(counted, namesSomething(counted));
  if (preview.isError) return null;
  const data = preview.data;
  const hours = Math.round((data?.length_seconds ?? 0) / 3600);
  return (
    <div role="status" className="bg-muted/50 space-y-1 rounded-xl px-4 py-3 text-sm">
      {!data ? (
        <p className="text-muted-foreground">{text("build.previewLoading")}</p>
      ) : data.movies + data.episodes === 0 ? (
        <p>{text("build.previewEmpty")}</p>
      ) : (
        <>
          <p>
            {text("build.preview", {
              movies: data.movies,
              series: data.series,
              episodes: data.episodes,
              length:
                hours >= 48
                  ? text("build.days", { count: Math.round(hours / 24) })
                  : text("build.hours", { count: Math.max(1, hours) }),
            })}
          </p>
          <p className="text-muted-foreground line-clamp-2 text-xs">{data.titles.join(", ")}</p>
          <p className="pt-2 text-xs font-medium">{text("build.upcoming")}</p>
          <ol className="text-muted-foreground space-y-0.5 text-xs">
            {data.upcoming.map((slot) => (
              <li key={slot.start} className="flex gap-3">
                <span className="shrink-0 tabular-nums">{formatTime(slot.start)}</span>
                <span className="min-w-0 truncate">
                  <span className="text-foreground">{slot.title}</span>
                  {slot.subtitle ? ` · ${slot.subtitle}` : ""}
                </span>
              </li>
            ))}
          </ol>
        </>
      )}
    </div>
  );
}

/** The series a channel plays, each with the seasons that count. */
export function SeriesPicker({
  id: inputId,
  selected,
  seasons,
  onChange,
  onSeasons,
}: {
  id: string;
  selected: string[];
  seasons: NonNullable<LiveRule["seasons"]>;
  onChange: (ids: string[]) => void;
  onSeasons: (seasons: NonNullable<LiveRule["seasons"]>) => void;
}) {
  const text = useLiveTvText();
  const [q, setQ] = useState("");
  const results = useLiveSeriesSearch(useDeferredValue(q.trim()));
  const chosen = useLiveSeriesByIds(selected);
  const known = new Map((chosen.data ?? []).map((s) => [s.id, s]));
  const pick = (id: string, all: number[], season: number) => {
    const now = seasons.find((s) => s.series_id === id)?.seasons ?? all.filter((n) => n > 0);
    const next = now.includes(season) ? now.filter((n) => n !== season) : [...now, season];
    const others = seasons.filter((s) => s.series_id !== id);
    // Every regular season is the same as no choice, which also takes new ones.
    const every = !next.includes(0) && all.every((n) => n === 0 || next.includes(n));
    if (next.length > 0) onSeasons(every ? others : [...others, { series_id: id, seasons: next }]);
  };
  const found = (results.data ?? []).filter((s) => !selected.includes(s.id));
  return (
    <div className="space-y-2">
      {selected.length > 0 ? (
        <ul className="divide-y rounded-lg border">
          {selected.map((id) => {
            const show = known.get(id);
            const all = show?.seasons ?? [];
            const own = seasons.find((s) => s.series_id === id)?.seasons;
            return (
              <li key={id} className="space-y-1.5 px-3 py-2">
                <div className="flex items-center gap-2 text-sm font-medium">
                  <span className="min-w-0 flex-1 truncate">{show?.name ?? "…"}</span>
                  <Button
                    type="button"
                    size="icon"
                    variant="ghost"
                    className="h-7 w-7"
                    aria-label={text("build.remove", { name: show?.name ?? "" })}
                    onClick={() => onChange(selected.filter((s) => s !== id))}
                  >
                    <X className="h-3.5 w-3.5" aria-hidden="true" />
                  </Button>
                </div>
                {all.length > 1 ? (
                  <div className="flex flex-wrap gap-1">
                    {all.map((n) => (
                      <Chip
                        key={n}
                        on={own ? own.includes(n) : n > 0}
                        onClick={() => pick(id, all, n)}
                      >
                        {n === 0 ? text("build.specials") : text("build.season", { number: n })}
                      </Chip>
                    ))}
                  </div>
                ) : null}
              </li>
            );
          })}
        </ul>
      ) : null}
      <Input
        id={inputId}
        type="search"
        value={q}
        onChange={(e) => setQ(e.target.value)}
        placeholder={text("build.seriesSearch")}
        aria-label={text("build.seriesSearch")}
      />
      <ul className="max-h-56 divide-y overflow-y-auto rounded-lg border">
        {found.map((s) => (
          <li key={s.id}>
            <button
              type="button"
              onClick={() => onChange([...selected, s.id])}
              className="hover:bg-muted focus-visible:bg-muted flex w-full items-center justify-between gap-3 px-3 py-2 text-start text-sm outline-none"
            >
              <span className="truncate">{s.name}</span>
              <span className="text-muted-foreground shrink-0 text-xs">
                {text("build.episodes", { count: s.count })}
              </span>
            </button>
          </li>
        ))}
        {found.length === 0 ? (
          <li className="text-muted-foreground px-3 py-2 text-sm">
            {results.isLoading ? "…" : text("build.none")}
          </li>
        ) : null}
      </ul>
    </div>
  );
}

export function Chip({
  on,
  onClick,
  children,
}: {
  on: boolean;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <button
      type="button"
      aria-pressed={on}
      onClick={onClick}
      className={cn(
        "focus-visible:ring-ring rounded-full border px-3 py-1 text-xs font-medium transition-colors focus-visible:ring-2 focus-visible:outline-none",
        on
          ? "bg-primary text-primary-foreground border-primary"
          : "text-muted-foreground hover:text-foreground hover:border-foreground/40",
      )}
    >
      {children}
    </button>
  );
}

/** Pick any number from a short list; the count tells how much is in each. */
export function Chips({
  options,
  selected,
  onChange,
}: {
  options: LiveOption[];
  selected: string[];
  onChange: (ids: string[]) => void;
}) {
  const text = useLiveTvText();
  if (options.length === 0) {
    return <p className="text-muted-foreground text-sm">{text("build.none")}</p>;
  }
  return (
    <div className="flex max-h-56 flex-wrap gap-1.5 overflow-y-auto">
      {options.map((o) => {
        const on = selected.includes(o.id);
        return (
          <Chip
            key={o.id}
            on={on}
            onClick={() => onChange(on ? selected.filter((s) => s !== o.id) : [...selected, o.id])}
          >
            {o.name} <span className="opacity-60">{o.count}</span>
          </Chip>
        );
      })}
    </div>
  );
}

export function Segments<T extends string>({
  value,
  options,
  onChange,
}: {
  value: T;
  options: [T, string][];
  onChange: (value: T) => void;
}) {
  return (
    <div className="bg-muted inline-flex max-w-full flex-wrap rounded-xl p-1">
      {options.map(([key, label]) => (
        <button
          key={key}
          type="button"
          aria-pressed={value === key}
          onClick={() => {
            if (value !== key) onChange(key);
          }}
          className={cn(
            "focus-visible:ring-ring rounded-lg px-3 py-1.5 text-sm font-medium transition-colors focus-visible:ring-2 focus-visible:outline-none",
            value === key
              ? "bg-background shadow-sm"
              : "text-muted-foreground hover:text-foreground",
          )}
        >
          {label}
        </button>
      ))}
    </div>
  );
}

export function Choice<T extends string>({
  label,
  value,
  options,
  onChange,
}: {
  label: string;
  value: T;
  options: [T, string][];
  onChange: (value: T) => void;
}) {
  const id = useId();
  return (
    <div className="space-y-1.5">
      <Label htmlFor={id}>{label}</Label>
      <select
        id={id}
        className="border-input bg-background focus-visible:ring-ring h-9 w-full rounded-lg border px-2.5 text-sm focus-visible:ring-2 focus-visible:outline-none"
        value={value}
        onChange={(e) => onChange(e.target.value as T)}
      >
        {options.map(([key, name]) => (
          <option key={key} value={key}>
            {name}
          </option>
        ))}
      </select>
    </div>
  );
}
