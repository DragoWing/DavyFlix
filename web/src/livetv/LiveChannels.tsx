import { useDeferredValue, useId, useState, type SubmitEvent } from "react";
import { Loader2, Pencil, Plus, Trash2, Tv, X } from "lucide-react";
import { toast } from "sonner";

import { v2ErrorText } from "@/api/v2/request";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { cn } from "@/lib/utils";

import {
  useDeleteLiveChannel,
  useLiveChannels,
  useLiveOptions,
  useLivePreview,
  useLiveProfiles,
  useLiveSeriesByIds,
  useLiveSeriesSearch,
  useSaveLiveChannel,
  type LiveChannel,
  type LiveChannelWrite,
  type LiveOption,
  type LiveRule,
} from "./adminApi";
import { useLiveTvText } from "./messages";

type Source = "genre" | "series" | "collection";

const COLORS = ["#10b981", "#3b82f6", "#ef4444", "#a855f7", "#f59e0b", "#ec4899", "#64748b"];
const ORDERINGS = ["shuffle_shows", "shuffle", "oldest", "newest", "added"] as const;
const SELECT_CLASS =
  "border-input bg-background focus-visible:ring-ring h-9 w-full rounded-lg border px-2.5 text-sm focus-visible:ring-2 focus-visible:outline-none";

function emptyChannel(): LiveChannelWrite {
  return {
    number: 0,
    name: "",
    color: COLORS[0] ?? "",
    logo_url: "",
    enabled: true,
    rule: {
      media: "all",
      genres: [],
      series_ids: [],
      collection_ids: [],
      library_ids: [],
      year_min: 0,
      year_max: 0,
    },
    ordering: "shuffle_shows",
    episodes_per_turn: 2,
    access_mode: "everyone",
    access: [],
  };
}

function toWrite(channel: LiveChannel): LiveChannelWrite {
  return {
    number: channel.number,
    name: channel.name,
    color: channel.color,
    logo_url: channel.logo_url,
    enabled: channel.enabled,
    rule: channel.rule,
    ordering: channel.ordering,
    episodes_per_turn: channel.episodes_per_turn,
    access_mode: channel.access_mode,
    access: channel.access,
  };
}

function sourceOf(rule: LiveRule): Source {
  if (rule.series_ids.length > 0) return "series";
  if (rule.collection_ids.length > 0) return "collection";
  return "genre";
}

/** Whether a rule names anything to play; the server refuses an open one. */
function hasSource(rule: LiveRule): boolean {
  return (
    rule.genres.length +
      rule.series_ids.length +
      rule.collection_ids.length +
      rule.library_ids.length +
      rule.year_min +
      rule.year_max >
    0
  );
}

/** DavyFlix fork: Settings → Live → Channels, the 24/7 channels built from the library. */
export function LiveChannels() {
  const text = useLiveTvText();
  const channels = useLiveChannels();
  const remove = useDeleteLiveChannel();
  const [editing, setEditing] = useState<LiveChannel | "new" | null>(null);
  const [deleting, setDeleting] = useState<LiveChannel | null>(null);

  if (editing) {
    return (
      <ChannelForm
        key={editing === "new" ? "new" : editing.id}
        channel={editing === "new" ? null : editing}
        onDone={() => setEditing(null)}
      />
    );
  }

  const items = channels.data ?? [];
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <p className="text-muted-foreground max-w-prose text-sm">{text("build.subtitle")}</p>
        <Button onClick={() => setEditing("new")}>
          <Plus className="me-1.5 h-4 w-4" aria-hidden="true" />
          {text("build.new")}
        </Button>
      </div>
      {channels.isLoading ? (
        <Loader2 className="text-muted-foreground mx-auto my-12 h-5 w-5 animate-spin" />
      ) : channels.isError ? (
        <p className="surface-panel rounded-2xl border p-6 text-center text-sm">
          {text("build.loadFailed")}
        </p>
      ) : items.length === 0 ? (
        <p className="surface-panel text-muted-foreground rounded-2xl border p-8 text-center text-sm">
          {text("build.empty")}
        </p>
      ) : (
        <ul className="surface-panel divide-y rounded-2xl border">
          {items.map((channel) => (
            <li key={channel.id} className="flex items-center gap-3 p-3">
              <span
                className="flex h-10 w-14 shrink-0 items-center justify-center overflow-hidden rounded-lg"
                style={{ background: channel.color || "var(--muted)" }}
              >
                {channel.logo_url ? (
                  <img
                    src={channel.logo_url}
                    alt=""
                    className="max-h-full max-w-full object-contain p-1"
                  />
                ) : (
                  <Tv className="h-5 w-5 text-white/90" aria-hidden="true" />
                )}
              </span>
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm font-medium">
                  <span className="text-muted-foreground me-2 tabular-nums">{channel.number}</span>
                  {channel.name}
                </p>
                <p className="text-muted-foreground truncate text-xs">
                  {channel.enabled ? null : `${text("build.off")} · `}
                  {text(
                    channel.access_mode === "everyone"
                      ? "build.access.everyone"
                      : "build.access.selected",
                  )}
                </p>
              </div>
              <Button
                size="icon"
                variant="ghost"
                onClick={() => setEditing(channel)}
                aria-label={text("build.edit", { name: channel.name })}
                title={text("build.edit", { name: channel.name })}
              >
                <Pencil className="h-4 w-4" aria-hidden="true" />
              </Button>
              <Button
                size="icon"
                variant="ghost"
                className="text-destructive"
                onClick={() => setDeleting(channel)}
                aria-label={text("build.delete")}
                title={text("build.delete")}
              >
                <Trash2 className="h-4 w-4" aria-hidden="true" />
              </Button>
            </li>
          ))}
        </ul>
      )}
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => {
          if (!open) setDeleting(null);
        }}
        title={text("build.delete")}
        description={text("build.deleteConfirm", { name: deleting?.name ?? "" })}
        confirmLabel={text("build.delete")}
        variant="destructive"
        isPending={remove.isPending}
        onConfirm={() => {
          if (!deleting) return;
          remove.mutate(deleting.id, {
            onSuccess: () => {
              setDeleting(null);
              toast.success(text("build.deleted"));
            },
            onError: (error) => toast.error(v2ErrorText(error, text("build.saveFailed"))),
          });
        }}
      />
    </div>
  );
}

function ChannelForm({ channel, onDone }: { channel: LiveChannel | null; onDone: () => void }) {
  const text = useLiveTvText();
  const options = useLiveOptions();
  const profiles = useLiveProfiles();
  const save = useSaveLiveChannel();
  const [form, setForm] = useState<LiveChannelWrite>(() =>
    channel ? toWrite(channel) : emptyChannel(),
  );
  const [source, setSource] = useState<Source>(() => sourceOf(form.rule));
  const id = useId();

  // Only the chosen source counts; the other lists keep what was picked, so
  // switching back and forth loses nothing.
  const rule: LiveRule = {
    ...form.rule,
    series_ids: source === "series" ? form.rule.series_ids : [],
    collection_ids: source === "collection" ? form.rule.collection_ids : [],
    genres: source === "genre" ? form.rule.genres : [],
    media: source === "series" ? "all" : form.rule.media,
  };
  const incomplete =
    !hasSource(rule) ||
    (source === "series" && rule.series_ids.length === 0) ||
    (source === "collection" && rule.collection_ids.length === 0);

  const set = (patch: Partial<LiveChannelWrite>) => setForm((f) => ({ ...f, ...patch }));
  const setRule = (patch: Partial<LiveRule>) =>
    setForm((f) => ({ ...f, rule: { ...f.rule, ...patch } }));

  const allowed = (userId: string, profileId: string, isChild: boolean) => {
    const own = form.access.find((a) => a.user_id === userId && a.profile_id === profileId);
    return own ? own.allowed : form.access_mode === "everyone" && !isChild;
  };
  const setAllowed = (userId: string, profileId: string, next: boolean) =>
    set({
      access: [
        ...form.access.filter((a) => a.user_id !== userId || a.profile_id !== profileId),
        { user_id: userId, profile_id: profileId, allowed: next },
      ],
    });

  const onSubmit = (event: SubmitEvent<HTMLFormElement>) => {
    event.preventDefault();
    save.mutate(
      { id: channel?.id ?? null, body: { ...form, name: form.name.trim(), rule } },
      {
        onSuccess: () => {
          toast.success(text("build.saved"));
          onDone();
        },
        onError: (error) =>
          toast.error(text("build.saveFailed"), {
            description: v2ErrorText(error, text("build.saveFailed")),
          }),
      },
    );
  };

  return (
    <form onSubmit={onSubmit} className="surface-panel space-y-6 rounded-2xl border p-5">
      <h2 className="text-lg font-semibold">
        {channel ? text("build.edit", { name: channel.name }) : text("build.newTitle")}
      </h2>

      <div className="grid gap-4 sm:grid-cols-[1fr_10rem]">
        <div className="space-y-1.5">
          <Label htmlFor={`${id}-name`}>{text("build.name")}</Label>
          <Input
            id={`${id}-name`}
            value={form.name}
            maxLength={80}
            required
            placeholder={text("build.name.hint")}
            onChange={(e) => set({ name: e.target.value })}
          />
        </div>
        <div className="space-y-1.5">
          <Label htmlFor={`${id}-number`}>{text("build.number")}</Label>
          <Input
            id={`${id}-number`}
            type="number"
            min={1}
            max={99999}
            value={form.number || ""}
            onChange={(e) => set({ number: Number(e.target.value) || 0 })}
          />
          <p className="text-muted-foreground text-xs">{text("build.number.help")}</p>
        </div>
      </div>

      <fieldset className="space-y-3">
        <legend className="text-sm font-medium">{text("build.source")}</legend>
        <Segments
          value={source}
          options={[
            ["genre", text("build.source.genre")],
            ["series", text("build.source.series")],
            ["collection", text("build.source.collection")],
          ]}
          onChange={setSource}
        />
        {source === "genre" ? (
          <>
            <Chips
              options={options.data?.genres ?? []}
              selected={form.rule.genres}
              onChange={(genres) => setRule({ genres })}
            />
            <p className="text-muted-foreground text-xs">{text("build.genres.help")}</p>
          </>
        ) : source === "collection" ? (
          <Chips
            options={options.data?.collections ?? []}
            selected={form.rule.collection_ids}
            onChange={(collection_ids) => setRule({ collection_ids })}
          />
        ) : (
          <SeriesPicker
            selected={form.rule.series_ids}
            onChange={(series_ids) => setRule({ series_ids })}
          />
        )}
      </fieldset>

      {source !== "series" ? (
        <div className="grid gap-4 sm:grid-cols-3">
          <div className="space-y-1.5">
            <Label htmlFor={`${id}-media`}>{text("build.media")}</Label>
            <select
              id={`${id}-media`}
              className={SELECT_CLASS}
              value={form.rule.media}
              onChange={(e) => setRule({ media: e.target.value as LiveRule["media"] })}
            >
              <option value="all">{text("build.media.all")}</option>
              <option value="movies">{text("build.media.movies")}</option>
              <option value="series">{text("build.media.series")}</option>
            </select>
          </div>
          {(["year_min", "year_max"] as const).map((key) => (
            <div key={key} className="space-y-1.5">
              <Label htmlFor={`${id}-${key}`}>
                {text(key === "year_min" ? "build.yearFrom" : "build.yearTo")}
              </Label>
              <Input
                id={`${id}-${key}`}
                type="number"
                min={1880}
                max={2100}
                value={form.rule[key] || ""}
                onChange={(e) => setRule({ [key]: Number(e.target.value) || 0 })}
              />
            </div>
          ))}
        </div>
      ) : null}

      {(options.data?.libraries.length ?? 0) > 1 ? (
        <fieldset className="space-y-2">
          <legend className="text-sm font-medium">{text("build.libraries")}</legend>
          <Chips
            options={options.data?.libraries ?? []}
            selected={form.rule.library_ids}
            onChange={(library_ids) => setRule({ library_ids })}
          />
          <p className="text-muted-foreground text-xs">{text("build.libraries.help")}</p>
        </fieldset>
      ) : null}

      {incomplete ? null : <Preview rule={rule} />}

      <div className="grid gap-4 sm:grid-cols-2">
        <div className="space-y-1.5">
          <Label htmlFor={`${id}-order`}>{text("build.ordering")}</Label>
          <select
            id={`${id}-order`}
            className={SELECT_CLASS}
            value={form.ordering}
            onChange={(e) => set({ ordering: e.target.value as LiveChannelWrite["ordering"] })}
          >
            {ORDERINGS.map((o) => (
              <option key={o} value={o}>
                {text(`build.ordering.${o}`)}
              </option>
            ))}
          </select>
        </div>
        {form.ordering === "shuffle_shows" ? (
          <div className="space-y-1.5">
            <Label htmlFor={`${id}-turn`}>{text("build.episodesPerTurn")}</Label>
            <Input
              id={`${id}-turn`}
              type="number"
              min={1}
              max={10}
              required
              value={form.episodes_per_turn}
              onChange={(e) => set({ episodes_per_turn: Number(e.target.value) || 1 })}
            />
          </div>
        ) : null}
      </div>

      <div className="grid gap-4 sm:grid-cols-2">
        <fieldset className="space-y-2">
          <legend className="text-sm font-medium">{text("build.color")}</legend>
          <div className="flex flex-wrap gap-2">
            {COLORS.map((color) => (
              <button
                key={color}
                type="button"
                aria-label={color}
                aria-pressed={form.color === color}
                onClick={() => set({ color })}
                className={cn(
                  "focus-visible:ring-ring ring-offset-background h-7 w-7 rounded-full ring-offset-2 focus-visible:ring-2 focus-visible:outline-none",
                  form.color === color && "ring-foreground ring-2",
                )}
                style={{ background: color }}
              />
            ))}
          </div>
        </fieldset>
        <div className="space-y-1.5">
          <Label htmlFor={`${id}-logo`}>{text("build.logo")}</Label>
          <Input
            id={`${id}-logo`}
            type="url"
            inputMode="url"
            value={form.logo_url}
            onChange={(e) => set({ logo_url: e.target.value.trim() })}
          />
        </div>
      </div>

      <fieldset className="space-y-3">
        <legend className="text-sm font-medium">{text("build.access")}</legend>
        <Segments
          value={form.access_mode}
          options={[
            ["everyone", text("build.access.everyone")],
            ["selected", text("build.access.selected")],
          ]}
          // A profile's own tick was made under the other mode; start clean.
          onChange={(access_mode) => set({ access_mode, access: [] })}
        />
        <ul className="grid gap-x-6 gap-y-1 sm:grid-cols-2">
          {(profiles.data ?? []).map((p) => (
            <li key={`${p.user_id}/${p.profile_id}`}>
              <label className="flex items-center gap-2.5 py-1 text-sm">
                <input
                  type="checkbox"
                  className="accent-primary h-4 w-4"
                  checked={allowed(p.user_id, p.profile_id, p.is_child)}
                  onChange={(e) => setAllowed(p.user_id, p.profile_id, e.target.checked)}
                />
                <span className="truncate">{p.name}</span>
                <span className="text-muted-foreground truncate text-xs">
                  {p.username}
                  {p.is_child ? ` · ${text("access.child")}` : ""}
                </span>
              </label>
            </li>
          ))}
        </ul>
        {form.access_mode === "everyone" && profiles.data?.some((p) => p.is_child) ? (
          <p className="text-muted-foreground text-xs">{text("build.access.child")}</p>
        ) : null}
      </fieldset>

      <label className="flex items-center gap-3 text-sm font-medium">
        <Switch checked={form.enabled} onCheckedChange={(enabled) => set({ enabled })} />
        {text("build.enabled")}
      </label>

      <div className="flex gap-2">
        <Button type="submit" disabled={save.isPending || incomplete || !form.name.trim()}>
          {save.isPending ? (
            <Loader2 className="me-1.5 h-4 w-4 animate-spin" aria-hidden="true" />
          ) : null}
          {text("settings.save")}
        </Button>
        <Button type="button" variant="ghost" onClick={onDone}>
          {text("build.cancel")}
        </Button>
      </div>
    </form>
  );
}

function Preview({ rule }: { rule: LiveRule }) {
  const text = useLiveTvText();
  // The deferred rule may still be the one from before anything was picked.
  const counted = useDeferredValue(rule);
  const preview = useLivePreview(counted, hasSource(counted));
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
        </>
      )}
    </div>
  );
}

function SeriesPicker({
  selected,
  onChange,
}: {
  selected: string[];
  onChange: (ids: string[]) => void;
}) {
  const text = useLiveTvText();
  const [q, setQ] = useState("");
  const results = useLiveSeriesSearch(useDeferredValue(q.trim()));
  const chosen = useLiveSeriesByIds(selected);
  const names = new Map((chosen.data ?? []).map((s) => [s.id, s.name]));
  const found = (results.data ?? []).filter((s) => !selected.includes(s.id));
  return (
    <div className="space-y-2">
      {selected.length > 0 ? (
        <ul className="flex flex-wrap gap-1.5">
          {selected.map((id) => (
            <li key={id}>
              <button
                type="button"
                onClick={() => onChange(selected.filter((s) => s !== id))}
                className="bg-primary text-primary-foreground focus-visible:ring-ring flex items-center gap-1.5 rounded-full px-3 py-1 text-xs font-medium focus-visible:ring-2 focus-visible:outline-none"
              >
                {names.get(id) ?? "…"}
                <X className="h-3 w-3" aria-hidden="true" />
              </button>
            </li>
          ))}
        </ul>
      ) : null}
      <Input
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

/** Pick any number from a short list; the count tells how much is in each. */
function Chips({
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
          <button
            key={o.id}
            type="button"
            aria-pressed={on}
            onClick={() => onChange(on ? selected.filter((s) => s !== o.id) : [...selected, o.id])}
            className={cn(
              "focus-visible:ring-ring rounded-full border px-3 py-1 text-xs font-medium transition-colors focus-visible:ring-2 focus-visible:outline-none",
              on
                ? "bg-primary text-primary-foreground border-primary"
                : "text-muted-foreground hover:text-foreground hover:border-foreground/40",
            )}
          >
            {o.name} <span className="opacity-60">{o.count}</span>
          </button>
        );
      })}
    </div>
  );
}

function Segments<T extends string>({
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
