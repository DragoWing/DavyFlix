import { useCallback, useDeferredValue, useMemo, useState } from "react";
import { Link } from "react-router";
import {
  Clock,
  Heart,
  LayoutGrid,
  Loader2,
  Maximize,
  Play,
  Search,
  Settings2,
  Trash2,
  Tv,
} from "lucide-react";
import { toast } from "sonner";

import { PageColumn, PageFrame, PageHeader } from "@/components/page/PageHeader";
import { Button } from "@/components/ui/button";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";
import { useIsActingAdmin } from "@/hooks/useIsActingAdmin";
import { cn } from "@/lib/utils";

import {
  isNotConfigured,
  useClearIptvRecents,
  useIptvCategories,
  useIptvChannels,
  useIptvRecents,
  useMarkIptvWatched,
  useSetIptvFavorite,
  type IptvChannel,
  type IptvProgramme,
} from "./api";
import { LiveTvGuide, type GuideSelection } from "./LiveTvGuide";
import { LiveTvOnNow } from "./LiveTvOnNow";
import { LiveTvPlayer } from "./LiveTvPlayer";
import { useLiveTvText } from "./messages";
import { currentProgrammes, formatTime, minutesLeft, programmeProgress, useNow } from "./time";

/** Which channels the guide lists: a fixed group or one provider category. */
type Group =
  | { kind: "all" }
  | { kind: "favorites" }
  | { kind: "recent" }
  | { kind: "category"; id: string };

const GROUP_STORAGE_KEY = "davyflix.livetv.group";

function readGroup(): Group {
  try {
    const raw = window.localStorage.getItem(GROUP_STORAGE_KEY);
    if (raw === "favorites" || raw === "recent") return { kind: raw };
    if (raw?.startsWith("category:")) return { kind: "category", id: raw.slice(9) };
    // The pre-guide favourites switch.
    if (window.localStorage.getItem("davyflix.livetv.favoritesOnly") === "1")
      return { kind: "favorites" };
  } catch {
    // Storage may be refused in a private window.
  }
  return { kind: "all" };
}

function storeGroup(group: Group) {
  try {
    window.localStorage.setItem(
      GROUP_STORAGE_KEY,
      group.kind === "category" ? `category:${group.id}` : group.kind,
    );
  } catch {
    // The choice just isn't kept.
  }
}

function sameGroup(a: Group, b: Group): boolean {
  return a.kind === b.kind && (a.kind !== "category" || a.id === (b as { id: string }).id);
}

/**
 * DavyFlix fork: the Live TV page, laid out like an IPTV set-top box. On top
 * the info panel (the programme under the cursor) and a live preview of the
 * playing channel; below, the channel groups on the left and the TV guide
 * with every channel's programmes on a timeline. The preview keeps playing
 * while the viewer browses the guide; choosing the playing channel again, or
 * the full-screen button, opens it full screen, where the arrow keys zap.
 */
export default function LiveTvPage() {
  const text = useLiveTvText();
  useDocumentTitle(text("page.title"));
  // The server merges the profile's own IPTV channels with the DavyFlix Live
  // channels it may see; without either it answers "not configured".
  const channels = useIptvChannels(true);
  const configured = channels.isSuccess;
  const categories = useIptvCategories(configured);
  const recents = useIptvRecents(configured);
  const markWatched = useMarkIptvWatched();
  const clearRecents = useClearIptvRecents();
  const setFavorite = useSetIptvFavorite();

  const [group, setGroup] = useState<Group>(readGroup);
  const [region, setRegion] = useState("");
  const [search, setSearch] = useState("");
  const deferredSearch = useDeferredValue(search);
  const [playingId, setPlayingId] = useState<string | null>(null);
  const [selection, setSelection] = useState<GuideSelection | null>(null);
  const [fullscreenRequest, setFullscreenRequest] = useState(0);

  const all = useMemo(() => channels.data?.items ?? [], [channels.data]);
  const byId = useMemo(() => new Map(all.map((ch) => [ch.id, ch])), [all]);
  const categoryList = useMemo(() => categories.data?.items ?? [], [categories.data]);
  const regions = categories.data?.regions ?? [];
  const visibleCategories = useMemo(
    () => (region ? categoryList.filter((c) => c.region === region) : categoryList),
    [categoryList, region],
  );
  const favoriteCount = useMemo(() => all.filter((ch) => ch.is_favorite).length, [all]);
  const recentChannels = useMemo(
    () => (recents.data ?? []).map((id) => byId.get(id)).filter((ch): ch is IptvChannel => !!ch),
    [recents.data, byId],
  );

  const chooseGroup = (next: Group) => {
    setGroup(next);
    storeGroup(next);
  };

  const filtered = useMemo(() => {
    const q = deferredSearch.trim().toLowerCase();
    let list: IptvChannel[];
    if (q) {
      // Search looks through every channel, whatever group is open.
      list = all;
    } else if (group.kind === "recent") {
      list = recentChannels;
    } else {
      const allowed =
        region && group.kind === "all" ? new Set(visibleCategories.map((c) => c.id)) : null;
      list = all.filter((ch) => {
        if (group.kind === "favorites") return ch.is_favorite;
        if (group.kind === "category") return ch.category_id === group.id;
        return !allowed || allowed.has(ch.category_id);
      });
    }
    if (!q) return list;
    return list.filter(
      (ch) =>
        ch.name.toLowerCase().includes(q) ||
        (ch.now?.title.toLowerCase().includes(q) ?? false) ||
        String(ch.number) === q,
    );
  }, [all, group, region, visibleCategories, recentChannels, deferredSearch]);

  const playing = playingId ? (byId.get(playingId) ?? null) : null;
  const selectedChannel = selection ? (byId.get(selection.channelId) ?? null) : null;

  const toggleFavorite = useCallback(
    (channel: IptvChannel) => {
      setFavorite.mutate(
        { channelId: channel.id, favorite: !channel.is_favorite },
        { onError: () => toast.error(text("favorites.failed")) },
      );
    },
    [setFavorite, text],
  );

  const onSelect = useCallback((channel: IptvChannel, programme: IptvProgramme | null) => {
    setSelection((prev) =>
      prev?.channelId === channel.id && prev.programme?.start === programme?.start
        ? prev
        : { channelId: channel.id, programme },
    );
  }, []);

  /** First choice plays in the preview; choosing the playing channel again goes full screen. */
  const onActivate = useCallback(
    (channel: IptvChannel, programme: IptvProgramme | null) => {
      setSelection({ channelId: channel.id, programme });
      const future = programme && Date.parse(programme.start) > Date.now();
      if (future) return;
      if (playingId === channel.id) setFullscreenRequest((n) => n + 1);
      else setPlayingId(channel.id);
    },
    [playingId],
  );

  /** Zapping from full screen walks the list the guide shows, wrapping around. */
  const zap = useCallback(
    (delta: number) => {
      const list = filtered.length > 0 ? filtered : all;
      if (list.length === 0) return;
      const at = list.findIndex((ch) => ch.id === playingId);
      const next = list[((((at < 0 ? 0 : at) + delta) % list.length) + list.length) % list.length];
      if (!next) return;
      setPlayingId(next.id);
      setSelection({ channelId: next.id, programme: null });
    },
    [filtered, all, playingId],
  );

  const onWatched = useCallback(
    (channelId: string) => markWatched.mutate(channelId),
    [markWatched],
  );

  if (isNotConfigured(channels.error) && !channels.data) {
    return (
      <PageFrame>
        <PageColumn>
          <PageHeader title={text("page.title")} subtitle={text("page.subtitle")} />
          <SetupCard />
        </PageColumn>
      </PageFrame>
    );
  }

  const loading = channels.isLoading;
  const loadError = channels.isError && !channels.data;
  const infoChannel = selectedChannel ?? playing;

  return (
    <PageFrame>
      <PageColumn width="full">
        <PageHeader
          title={text("page.title")}
          actions={
            <div className="flex items-center gap-2">
              <div className="relative">
                <Search
                  className="pointer-events-none absolute start-3 top-1/2 h-4 w-4 -translate-y-1/2 text-white/40"
                  aria-hidden="true"
                />
                <input
                  type="search"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  placeholder={text("page.search")}
                  aria-label={text("page.search")}
                  className="h-9 w-56 rounded-lg border border-white/10 bg-white/[0.04] ps-9 pe-3 text-sm outline-none placeholder:text-white/35 focus-visible:ring-2 focus-visible:ring-white/40 sm:w-72"
                />
              </div>
              <Button asChild variant="ghost" size="icon" title={text("settings.title")}>
                <Link to="/settings/live-tv" aria-label={text("settings.title")}>
                  <Settings2 className="h-4 w-4" aria-hidden="true" />
                </Link>
              </Button>
            </div>
          }
        />

        {loading ? (
          <div className="flex items-center justify-center gap-2 py-24 text-sm text-white/60">
            <Loader2 className="h-5 w-5 animate-spin" aria-hidden="true" />
          </div>
        ) : loadError ? (
          <div className="surface-panel-subtle flex flex-col items-center gap-3 rounded-2xl p-8 text-center text-sm">
            <p>{text("page.loadError")}</p>
            <Button variant="secondary" size="sm" onClick={() => void channels.refetch()}>
              {text("page.retry")}
            </Button>
          </div>
        ) : (
          <>
            {channels.data?.provider_unavailable ? (
              <p
                role="status"
                className="mb-4 rounded-xl border border-amber-500/40 bg-amber-500/10 px-4 py-2.5 text-sm"
              >
                {text("page.providerUnavailable")}
              </p>
            ) : null}
            <LiveTvOnNow
              channels={all}
              recents={recentChannels}
              playingId={playingId}
              onActivate={(channel) => onActivate(channel, null)}
            />
            <div className="overflow-hidden rounded-2xl border border-white/10 bg-[#0b0c10] text-white shadow-2xl">
              {/* Info panel and live preview */}
              <div className="flex flex-col gap-4 border-b border-white/10 bg-gradient-to-b from-[#15161c] to-[#0f1015] p-4 md:flex-row md:p-5">
                <InfoPanel
                  channel={infoChannel}
                  programme={
                    selection?.channelId === infoChannel?.id ? (selection?.programme ?? null) : null
                  }
                  isPlaying={!!playing && playing.id === infoChannel?.id}
                  onPlay={() => infoChannel && onActivate(infoChannel, null)}
                  onFullscreen={() => setFullscreenRequest((n) => n + 1)}
                />
                <div className="w-full shrink-0 md:w-[400px] xl:w-[460px]">
                  {playing ? (
                    <LiveTvPlayer
                      channel={playing}
                      compact
                      onClose={() => setPlayingId(null)}
                      onZap={zap}
                      onWatched={onWatched}
                      fullscreenRequest={fullscreenRequest}
                    />
                  ) : (
                    <div className="flex aspect-video flex-col items-center justify-center gap-2 rounded-xl border border-dashed border-white/15 bg-black/40 text-center text-sm text-white/45">
                      <Tv className="h-7 w-7" aria-hidden="true" />
                      <span className="max-w-[16rem]">{text("preview.empty")}</span>
                    </div>
                  )}
                </div>
              </div>

              {/* Groups and guide */}
              <div className="flex h-[max(28rem,calc(100dvh-24rem))]">
                <GroupSidebar
                  group={search.trim() ? null : group}
                  onGroup={(g) => {
                    setSearch("");
                    chooseGroup(g);
                  }}
                  allCount={all.length}
                  favoriteCount={favoriteCount}
                  recentCount={recentChannels.length}
                  regions={regions}
                  region={region}
                  onRegion={setRegion}
                  categories={visibleCategories}
                />
                <div className="flex min-w-0 flex-1 flex-col">
                  <select
                    className="m-2 h-9 rounded-lg border border-white/10 bg-[#111216] px-2 text-sm md:hidden"
                    value={group.kind === "category" ? `category:${group.id}` : group.kind}
                    onChange={(e) => {
                      const v = e.target.value;
                      setSearch("");
                      chooseGroup(
                        v.startsWith("category:")
                          ? { kind: "category", id: v.slice(9) }
                          : { kind: v as "all" | "favorites" | "recent" },
                      );
                    }}
                    aria-label={text("groups.title")}
                  >
                    <option value="favorites">
                      {text("groups.favorites")} ({favoriteCount})
                    </option>
                    <option value="recent">
                      {text("groups.recent")} ({recentChannels.length})
                    </option>
                    <option value="all">
                      {text("groups.all")} ({all.length})
                    </option>
                    {visibleCategories.map((c) => (
                      <option key={c.id} value={`category:${c.id}`}>
                        {c.name} ({c.channel_count})
                      </option>
                    ))}
                  </select>
                  {group.kind === "recent" && !search.trim() && recentChannels.length > 0 ? (
                    <div className="flex justify-end px-3 pt-2">
                      <Button
                        variant="ghost"
                        size="sm"
                        disabled={clearRecents.isPending}
                        onClick={() =>
                          clearRecents.mutate(undefined, {
                            onSuccess: () => toast.success(text("recent.cleared")),
                            onError: () => toast.error(text("recent.clearFailed")),
                          })
                        }
                      >
                        <Trash2 className="h-4 w-4" aria-hidden="true" />
                        {text("recent.clear")}
                      </Button>
                    </div>
                  ) : null}
                  <div className="min-h-0 flex-1">
                    {filtered.length === 0 ? (
                      <p className="px-6 py-16 text-center text-sm text-white/50">
                        {text(
                          group.kind === "favorites" && !search.trim()
                            ? "favorites.empty"
                            : group.kind === "recent" && !search.trim()
                              ? "recent.empty"
                              : "page.noChannels",
                        )}
                      </p>
                    ) : (
                      <LiveTvGuide
                        channels={filtered}
                        playingId={playingId ?? undefined}
                        selected={selection}
                        onSelect={onSelect}
                        onActivate={onActivate}
                        onToggleFavorite={toggleFavorite}
                      />
                    )}
                  </div>
                </div>
              </div>
            </div>
          </>
        )}
      </PageColumn>
    </PageFrame>
  );
}

/**
 * The programme under the cursor, or what is on now on the selected or
 * playing channel: logo, number and name, title, times, progress and the
 * description.
 */
function InfoPanel({
  channel,
  programme,
  isPlaying,
  onPlay,
  onFullscreen,
}: {
  channel: IptvChannel | null;
  programme: IptvProgramme | null;
  isPlaying: boolean;
  onPlay: () => void;
  onFullscreen: () => void;
}) {
  const text = useLiveTvText();
  const nowMs = useNow(30_000);
  if (!channel) {
    return (
      <div className="flex min-h-[9rem] flex-1 flex-col justify-center gap-1">
        <p className="text-lg font-semibold">{text("guide.title")}</p>
        <p className="max-w-prose text-sm text-white/50">{text("guide.hint")}</p>
      </div>
    );
  }
  const { now, next } = currentProgrammes(channel, nowMs);
  const shown = programme ?? now;
  const live = !!shown && Date.parse(shown.start) <= nowMs && nowMs < Date.parse(shown.end);
  const upcoming = !!shown && Date.parse(shown.start) > nowMs;
  return (
    <div className="flex min-w-0 flex-1 flex-col gap-3">
      <div className="flex items-center gap-3">
        <span className="flex h-11 w-16 shrink-0 items-center justify-center rounded-lg bg-white/[0.06] p-1.5">
          {channel.logo_url ? (
            <img src={channel.logo_url} alt="" className="max-h-full max-w-full object-contain" />
          ) : (
            <Tv className="h-5 w-5 text-white/40" aria-hidden="true" />
          )}
        </span>
        <div className="min-w-0">
          <p className="flex items-baseline gap-2 truncate text-sm text-white/60">
            {channel.number ? (
              <span className="font-semibold tabular-nums">{channel.number}</span>
            ) : null}
            <span className="truncate">{channel.name}</span>
            {isPlaying ? (
              <span className="rounded bg-red-600 px-1.5 py-px text-[10px] font-bold tracking-wide text-white uppercase">
                Live
              </span>
            ) : null}
          </p>
          <h2 className="truncate text-xl font-semibold md:text-2xl">
            {shown?.title ?? channel.name}
          </h2>
        </div>
      </div>
      {shown ? (
        <div className="space-y-2">
          <p className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-white/60">
            <span className="tabular-nums">
              {formatTime(shown.start)} – {formatTime(shown.end)}
            </span>
            {live ? (
              <span>{text("info.minutesLeft", { count: minutesLeft(shown, nowMs) })}</span>
            ) : null}
            {upcoming ? <span>{text("info.upcoming")}</span> : null}
            {shown.subtitle ? <span className="truncate">{shown.subtitle}</span> : null}
            {shown.category ? (
              <span className="rounded border border-white/15 px-1.5 text-xs">
                {shown.category}
              </span>
            ) : null}
          </p>
          {live ? (
            <div className="h-1 w-full max-w-md overflow-hidden rounded-full bg-white/10">
              <div
                className="h-full bg-red-500"
                style={{ width: `${programmeProgress(shown, nowMs) * 100}%` }}
              />
            </div>
          ) : null}
          {shown.description ? (
            <p className="line-clamp-3 max-w-3xl text-sm leading-relaxed text-white/70">
              {shown.description}
            </p>
          ) : null}
          {!programme && next ? (
            <p className="truncate text-sm text-white/45">
              {text("guide.next")} <span className="tabular-nums">{formatTime(next.start)}</span>{" "}
              {next.title}
            </p>
          ) : null}
        </div>
      ) : (
        <p className="text-sm text-white/50">{text("guide.noInfo")}</p>
      )}
      <div className="mt-auto flex gap-2 pt-1">
        {isPlaying ? (
          <Button size="sm" variant="secondary" onClick={onFullscreen}>
            <Maximize className="me-1.5 h-4 w-4" aria-hidden="true" />
            {text("player.fullscreen")}
          </Button>
        ) : upcoming ? null : (
          <Button size="sm" onClick={onPlay}>
            <Play className="me-1.5 h-4 w-4" aria-hidden="true" />
            {text("info.watch")}
          </Button>
        )}
      </div>
    </div>
  );
}

function GroupSidebar({
  group,
  onGroup,
  allCount,
  favoriteCount,
  recentCount,
  regions,
  region,
  onRegion,
  categories,
}: {
  group: Group | null;
  onGroup: (group: Group) => void;
  allCount: number;
  favoriteCount: number;
  recentCount: number;
  regions: string[];
  region: string;
  onRegion: (region: string) => void;
  categories: { id: string; name: string; channel_count: number }[];
}) {
  const text = useLiveTvText();
  const item = (g: Group, label: string, count: number, icon?: React.ReactNode) => {
    const active = !!group && sameGroup(group, g);
    return (
      <button
        key={g.kind === "category" ? g.id : g.kind}
        type="button"
        onClick={() => onGroup(g)}
        aria-current={active ? "true" : undefined}
        className={cn(
          "flex w-full items-center gap-2.5 rounded-lg px-3 py-2 text-start text-[13px] transition-colors outline-none focus-visible:ring-2 focus-visible:ring-white/60",
          active
            ? "bg-white/[0.12] font-semibold text-white"
            : "text-white/65 hover:bg-white/[0.06] hover:text-white",
        )}
      >
        {icon}
        <span className="min-w-0 flex-1 truncate">{label}</span>
        <span className="text-[11px] text-white/40 tabular-nums">{count}</span>
      </button>
    );
  };
  return (
    <nav
      aria-label={text("groups.title")}
      className="hidden w-60 shrink-0 flex-col overflow-y-auto border-e border-white/10 bg-[#0e0f13] p-2 md:flex"
    >
      {item(
        { kind: "favorites" },
        text("groups.favorites"),
        favoriteCount,
        <Heart className="h-4 w-4 text-rose-400" aria-hidden="true" />,
      )}
      {item(
        { kind: "recent" },
        text("groups.recent"),
        recentCount,
        <Clock className="h-4 w-4" aria-hidden="true" />,
      )}
      {item(
        { kind: "all" },
        text("groups.all"),
        allCount,
        <LayoutGrid className="h-4 w-4" aria-hidden="true" />,
      )}
      <div className="mt-3 mb-1 flex items-center justify-between px-3">
        <span className="text-[11px] font-semibold tracking-wider text-white/40 uppercase">
          {text("groups.categories")}
        </span>
        {regions.length > 1 ? (
          <select
            value={region}
            onChange={(e) => onRegion(e.target.value)}
            aria-label={text("groups.region")}
            className="rounded border border-white/10 bg-transparent px-1 py-0.5 text-[11px] text-white/70 outline-none"
          >
            <option value="">{text("page.allRegions")}</option>
            {regions.map((r) => (
              <option key={r} value={r}>
                {r}
              </option>
            ))}
          </select>
        ) : null}
      </div>
      {categories.map((c) => item({ kind: "category", id: c.id }, c.name, c.channel_count))}
    </nav>
  );
}

function SetupCard() {
  const text = useLiveTvText();
  const isAdmin = useIsActingAdmin();
  return (
    <div className="surface-panel flex flex-col items-start gap-4 rounded-2xl border p-6">
      <div className="bg-primary/10 text-primary flex h-12 w-12 items-center justify-center rounded-xl">
        <Tv className="h-6 w-6" aria-hidden="true" />
      </div>
      <div className="space-y-1.5">
        <h2 className="text-lg font-semibold">{text("setup.title")}</h2>
        <p className="text-muted-foreground max-w-prose text-sm">{text("setup.body")}</p>
      </div>
      <div className="flex flex-wrap gap-2">
        <Button asChild>
          <Link to="/settings/live-tv">{text("setup.action")}</Link>
        </Button>
        {isAdmin ? (
          <Button asChild variant="secondary">
            <Link to="/settings/live-tv?tab=channels">{text("setup.build")}</Link>
          </Button>
        ) : null}
      </div>
    </div>
  );
}
