import type { QueryDefinition, QueryGroup, QueryRule } from "@/api/types";

import type { LiveChannel, LiveChannelWrite, LiveRule } from "./adminApi";

/**
 * DavyFlix fork: what the channel builder starts from, and the translation
 * between a channel's rule and the shared rule builder's query. Follows
 * Silo's channel builder (web/src/pages/admin-tv upstream).
 */
export const LIVE_PRESETS = [
  "library",
  "genre",
  "decade",
  "series",
  "person",
  "studio",
  "collection",
] as const;
export type LivePreset = (typeof LIVE_PRESETS)[number];

export const CHANNEL_COLORS = [
  "#10b981",
  "#3b82f6",
  "#ef4444",
  "#a855f7",
  "#f59e0b",
  "#ec4899",
  "#64748b",
];

const FIELD: Partial<Record<LivePreset, string>> = {
  genre: "genre",
  decade: "decade",
  person: "actor",
  studio: "studio",
};

export function emptyRule(): LiveRule {
  return {
    media: "all",
    genres: [],
    series_ids: [],
    collection_ids: [],
    library_ids: [],
    year_min: 0,
    year_max: 0,
    sources_match: "any",
    match: "all",
    groups: [],
    seasons: [],
    specials: false,
    mentions: [],
  };
}

export function emptyChannel(preset?: LivePreset): LiveChannelWrite {
  const rule = emptyRule();
  const field = preset && FIELD[preset];
  if (field) rule.groups = [{ match: "all", rules: [{ field, op: "is", value: "" }] }];
  return {
    number: 0,
    name: "",
    color: CHANNEL_COLORS[0] ?? "",
    logo_url: "",
    enabled: true,
    rule,
    ordering: preset === "library" ? "shuffle" : "shuffle_shows",
    episodes_per_turn: 1,
    balance: "equal",
    start: "first",
    access_mode: "everyone",
    access: [],
  };
}

/** One genre as a channel: its name, and its titles mixed. */
export function genreChannel(
  genre: string,
  index: number,
  ordering: LiveChannelWrite["ordering"],
  number: number,
): LiveChannelWrite {
  const channel = emptyChannel();
  return {
    ...channel,
    number,
    name: genre.slice(0, 80),
    color: CHANNEL_COLORS[index % CHANNEL_COLORS.length] ?? "",
    ordering,
    rule: {
      ...channel.rule,
      groups: [{ match: "all", rules: [{ field: "genre", op: "is", value: genre }] }],
    },
  };
}

/** The genre a channel is made of, when that is all its rule says. */
export function onlyGenreOf(rule: LiveRule): string | undefined {
  const normal = withoutShortcuts(rule);
  const groups = normal.groups ?? [];
  const [only] = groups[0]?.rules ?? [];
  if (
    groups.length !== 1 ||
    groups[0]?.rules.length !== 1 ||
    only?.field !== "genre" ||
    only.op !== "is" ||
    normal.series_ids.length + normal.collection_ids.length + normal.library_ids.length > 0
  )
    return undefined;
  return String(only.value);
}

/** The genres and years of a rule made before filters, as filter groups. */
function withoutShortcuts(rule: LiveRule): LiveRule {
  const extra: QueryGroup[] = [];
  if (rule.genres.length > 0) {
    extra.push({
      match: "any",
      rules: rule.genres.map((value) => ({ field: "genre", op: "is", value }) as QueryRule),
    });
  }
  const years: QueryRule[] = [];
  if (rule.year_min > 0) years.push({ field: "year", op: "gte", value: rule.year_min });
  if (rule.year_max > 0) years.push({ field: "year", op: "lte", value: rule.year_max });
  if (years.length > 0) extra.push({ match: "all", rules: years });
  if (extra.length === 0) return rule;
  return {
    ...rule,
    genres: [],
    year_min: 0,
    year_max: 0,
    // Only rules without groups carry these, so the groups all have to hold.
    match: "all",
    groups: [...(rule.groups ?? []), ...extra],
  };
}

export function editableChannel(channel: LiveChannel): LiveChannelWrite {
  return {
    number: channel.number,
    name: channel.name,
    color: channel.color,
    logo_url: channel.logo_url,
    enabled: channel.enabled,
    rule: { ...emptyRule(), ...withoutShortcuts(channel.rule) },
    ordering: channel.ordering,
    episodes_per_turn: channel.episodes_per_turn,
    balance: channel.balance ?? "equal",
    start: channel.start ?? "first",
    access_mode: channel.access_mode,
    access: channel.access,
  };
}

const SCOPE_OF = { all: "video", movies: "movie", series: "series" } as const;

export function queryOf(rule: LiveRule): QueryDefinition {
  return {
    library_ids: rule.library_ids.map(Number),
    media_scope: SCOPE_OF[rule.media],
    match: rule.match ?? "all",
    groups: (rule.groups ?? []) as QueryGroup[],
    sort: { field: "title", order: "asc" },
  };
}

export function ruleWithQuery(rule: LiveRule, query: QueryDefinition): LiveRule {
  return {
    ...rule,
    library_ids: query.library_ids.map(String),
    media:
      query.media_scope === "movie" ? "movies" : query.media_scope === "series" ? "series" : "all",
    match: query.match,
    groups: query.groups,
  };
}

/** A blank value or an open range end filters nothing yet. */
function filled(value: unknown): boolean {
  if (Array.isArray(value)) return value.length > 0 && value.every(filled);
  return typeof value === "string" ? value.trim() !== "" : value !== null && value !== undefined;
}

/** The rule as it is sent: without filter lines that are not filled in yet. */
export function finishedRule(rule: LiveRule): LiveRule {
  return {
    ...rule,
    groups: (rule.groups ?? [])
      .map((group) => ({ ...group, rules: group.rules.filter((r) => filled(r.value)) }))
      .filter((group) => group.rules.length > 0),
    seasons: (rule.seasons ?? []).filter((show) => rule.series_ids.includes(show.series_id)),
  };
}

/** Whether a finished rule names anything to play; the server refuses an open one. */
export function namesSomething(rule: LiveRule): boolean {
  return (
    rule.series_ids.length +
      rule.collection_ids.length +
      rule.library_ids.length +
      (rule.groups ?? []).length >
    0
  );
}

/** The collection's own order needs that collection as the only source. */
export function collectionOrderAllowed(rule: LiveRule): boolean {
  return rule.collection_ids.length === 1 && rule.series_ids.length === 0;
}
