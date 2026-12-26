import { useEffect, useId, useState, type SubmitEvent } from "react";
import { Loader2 } from "lucide-react";
import { toast } from "sonner";

import { v2ErrorText } from "@/api/v2/request";
import { RuleBuilder } from "@/components/homeRows/addRow/RuleBuilder";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { useAdminLibraries } from "@/hooks/queries/admin/libraries";
import { cn } from "@/lib/utils";

import {
  useLiveOptions,
  useLiveProfiles,
  useSaveLiveChannel,
  type LiveChannel,
  type LiveChannelWrite,
  type LiveRule,
} from "./adminApi";
import {
  CHANNEL_COLORS,
  collectionOrderAllowed,
  finishedRule,
  namesSomething,
  queryOf,
  ruleWithQuery,
  type LivePreset,
} from "./channelRule";
import { ChannelPreview, Chips, Choice, Segments, SeriesPicker } from "./liveChannelParts";
import { useLiveTvText } from "./messages";

const VIDEO_LIBRARIES = new Set(["movie", "movies", "series", "tv", "show", "tvshows", "mixed"]);
const ORDERINGS = [
  "shuffle_shows",
  "shuffle",
  "oldest",
  "newest",
  "added",
  "collection_order",
] as const;

/** One channel: what it plays, in what order, and who sees it. */
export function LiveChannelForm({
  channel,
  preset,
  initial,
  onDone,
}: {
  channel: LiveChannel | null;
  preset: LivePreset | undefined;
  initial: LiveChannelWrite;
  onDone: () => void;
}) {
  const text = useLiveTvText();
  const options = useLiveOptions();
  const profiles = useLiveProfiles();
  const save = useSaveLiveChannel();
  const libraries = useAdminLibraries();
  const [form, setForm] = useState(initial);
  // Kept as typed; the rule gets the words.
  const [mentions, setMentions] = useState((initial.rule.mentions ?? []).join(", "));
  const id = useId();
  const seriesId = `${id}-series`;
  // A preset leaves one thing to choose; the filters focus themselves.
  useEffect(() => {
    if (preset === "series") document.getElementById(seriesId)?.focus();
  }, [preset, seriesId]);

  // Starting from the entire library, "all libraries" is an answer: the video
  // libraries there are now. Otherwise an open rule is one not finished yet.
  const everything =
    preset === "library" && form.rule.library_ids.length === 0
      ? (libraries.data ?? []).filter((l) => VIDEO_LIBRARIES.has(l.type.toLowerCase()))
      : [];
  const rule = finishedRule({
    ...form.rule,
    ...(everything.length > 0 ? { library_ids: everything.map((l) => String(l.id)) } : {}),
    mentions: mentions
      .split(",")
      .map((words) => words.trim())
      .filter(Boolean),
  });
  const incomplete = !namesSomething(rule);
  const shuffles = form.ordering === "shuffle" || form.ordering === "shuffle_shows";
  const ordering =
    form.ordering === "collection_order" && !collectionOrderAllowed(rule)
      ? "shuffle_shows"
      : form.ordering;
  const collections = options.data?.collections ?? [];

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
      { id: channel?.id ?? null, body: { ...form, name: form.name.trim(), ordering, rule } },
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
        <p className="text-muted-foreground text-xs">{text("build.source.help")}</p>
        <SeriesPicker
          id={seriesId}
          selected={form.rule.series_ids}
          seasons={form.rule.seasons ?? []}
          onChange={(series_ids) => setRule({ series_ids })}
          onSeasons={(seasons) => setRule({ seasons })}
        />
        {collections.length > 0 ? (
          <div className="space-y-1.5">
            <p className="text-sm font-medium">{text("build.collections")}</p>
            <Chips
              options={collections}
              selected={form.rule.collection_ids}
              onChange={(collection_ids) => setRule({ collection_ids })}
            />
          </div>
        ) : preset === "collection" && options.data ? (
          <p className="text-sm">{text("build.noCollections")}</p>
        ) : null}
        {form.rule.collection_ids.length > 0 &&
        form.rule.collection_ids.length + form.rule.series_ids.length > 1 ? (
          <Segments
            value={form.rule.sources_match ?? "any"}
            options={[
              ["any", text("build.match.any")],
              ["all", text("build.match.all")],
            ]}
            onChange={(sources_match) => setRule({ sources_match })}
          />
        ) : null}
      </fieldset>

      <fieldset className="space-y-3">
        <legend className="text-sm font-medium">{text("build.filters")}</legend>
        <p className="text-muted-foreground text-xs">{text("build.filters.help")}</p>
        <RuleBuilder
          context="collection"
          scopes={["video", "movie", "series"]}
          value={queryOf(form.rule)}
          libraries={libraries.data ?? []}
          onChange={(query) => setForm((f) => ({ ...f, rule: ruleWithQuery(f.rule, query) }))}
        />
      </fieldset>

      {form.rule.media !== "movies" ? (
        <div className="grid items-end gap-4 sm:grid-cols-2">
          <div className="space-y-1.5">
            <Label htmlFor={`${id}-mentions`}>{text("build.mentions")}</Label>
            <Input
              id={`${id}-mentions`}
              value={mentions}
              maxLength={400}
              placeholder={text("build.mentions.hint")}
              onChange={(e) => setMentions(e.target.value)}
            />
          </div>
          <label className="flex items-center gap-3 py-2 text-sm">
            <Switch
              checked={form.rule.specials ?? false}
              onCheckedChange={(specials) => setRule({ specials })}
            />
            {text("build.specials.play")}
          </label>
        </div>
      ) : null}

      <div className="grid gap-4 sm:grid-cols-2">
        <Choice
          label={text("build.ordering")}
          value={ordering}
          options={ORDERINGS.filter(
            (o) => o !== "collection_order" || collectionOrderAllowed(rule),
          ).map((o) => [o, text(`build.ordering.${o}`)])}
          onChange={(next) => set({ ordering: next })}
        />
        {ordering === "shuffle_shows" ? (
          <>
            <Choice
              label={text("build.balance")}
              value={form.balance ?? "equal"}
              options={[
                ["equal", text("build.balance.equal")],
                ["by_length", text("build.balance.by_length")],
              ]}
              onChange={(balance) => set({ balance })}
            />
            <Choice
              label={text("build.episodesPerTurn")}
              value={String(form.episodes_per_turn)}
              options={Array.from({ length: 10 }, (_, i) => [String(i + 1), String(i + 1)])}
              onChange={(count) => set({ episodes_per_turn: Number(count) })}
            />
            <Choice
              label={text("build.start")}
              value={form.start ?? "first"}
              options={[
                ["first", text("build.start.first")],
                ["random", text("build.start.random")],
              ]}
              onChange={(start) => set({ start })}
            />
          </>
        ) : null}
        {channel && shuffles ? (
          <label className="flex items-center gap-3 py-2 text-sm">
            <Switch
              checked={form.reshuffle ?? false}
              onCheckedChange={(reshuffle) => set({ reshuffle })}
            />
            {text("build.reshuffle")}
          </label>
        ) : null}
      </div>

      {incomplete ? (
        <p className="text-muted-foreground text-sm">{text("build.incomplete")}</p>
      ) : (
        <ChannelPreview
          body={{
            ...rule,
            ordering,
            episodes_per_turn: form.episodes_per_turn,
            balance: form.balance,
            start: form.start,
          }}
        />
      )}

      <div className="grid gap-4 sm:grid-cols-2">
        <fieldset className="space-y-2">
          <legend className="text-sm font-medium">{text("build.color")}</legend>
          <div className="flex flex-wrap gap-2">
            {CHANNEL_COLORS.map((color) => (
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
