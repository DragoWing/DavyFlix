import { useDeferredValue, useEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router";
import { Heart, Loader2, Search, Settings2, Tv } from "lucide-react";
import { toast } from "sonner";

import { PageColumn, PageFrame, PageHeader } from "@/components/page/PageHeader";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";
import { cn } from "@/lib/utils";

import {
  isNotConfigured,
  useIptvCategories,
  useIptvChannels,
  useIptvSource,
  useSetIptvFavorite,
  type IptvChannel,
} from "./api";
import { LiveTvGuide } from "./LiveTvGuide";
import { LiveTvPlayer } from "./LiveTvPlayer";
import { useLiveTvText } from "./messages";

/** Channels rendered per step; the list grows as the viewer scrolls. */
const PAGE_SIZE = 100;

const FAVORITES_STORAGE_KEY = "davyflix.livetv.favoritesOnly";

function readFavoritesOnly(): boolean {
  try {
    return window.localStorage.getItem(FAVORITES_STORAGE_KEY) === "1";
  } catch {
    return false;
  }
}

/**
 * DavyFlix fork: the Live TV page. Channels and the programme guide share one
 * grid, so what is on now and later shows next to every channel without
 * switching views.
 */
export default function LiveTvPage() {
  const text = useLiveTvText();
  useDocumentTitle(text("page.title"));
  const source = useIptvSource();
  const configured = source.data?.configured === true;
  const categories = useIptvCategories(configured);
  const channels = useIptvChannels(configured);

  const [region, setRegion] = useState("");
  const [categoryId, setCategoryId] = useState("");
  const [search, setSearch] = useState("");
  const deferredSearch = useDeferredValue(search);
  const [playing, setPlaying] = useState<IptvChannel | null>(null);
  const [favoritesOnly, setFavoritesOnly] = useState(readFavoritesOnly);
  // The rendered window resets whenever the filters change.
  const filterKey = [categoryId, region, deferredSearch, favoritesOnly].join("\u0000");
  const [paging, setPaging] = useState({ key: filterKey, limit: PAGE_SIZE });
  const limit = paging.key === filterKey ? paging.limit : PAGE_SIZE;
  const playerRef = useRef<HTMLDivElement>(null);
  const setFavorite = useSetIptvFavorite();

  const toggleFavoritesOnly = () => {
    const next = !favoritesOnly;
    setFavoritesOnly(next);
    try {
      window.localStorage.setItem(FAVORITES_STORAGE_KEY, next ? "1" : "0");
    } catch {
      // A private window may refuse storage; the choice just isn't kept.
    }
  };

  const toggleFavorite = (channel: IptvChannel) => {
    setFavorite.mutate(
      { channelId: channel.id, favorite: !channel.is_favorite },
      { onError: () => toast.error(text("favorites.failed")) },
    );
  };

  const categoryList = useMemo(() => categories.data?.items ?? [], [categories.data]);
  const regions = categories.data?.regions ?? [];
  const visibleCategories = useMemo(
    () => (region ? categoryList.filter((c) => c.region === region) : categoryList),
    [categoryList, region],
  );
  const favoriteCount = useMemo(
    () => (channels.data?.items ?? []).filter((ch) => ch.is_favorite).length,
    [channels.data],
  );

  const filtered = useMemo(() => {
    const all = channels.data?.items ?? [];
    const allowed = region ? new Set(visibleCategories.map((c) => c.id)) : null;
    const q = deferredSearch.trim().toLowerCase();
    return all.filter((ch) => {
      if (favoritesOnly && !ch.is_favorite) return false;
      if (categoryId && ch.category_id !== categoryId) return false;
      if (allowed && !allowed.has(ch.category_id)) return false;
      if (!q) return true;
      return (
        ch.name.toLowerCase().includes(q) || (ch.now?.title.toLowerCase().includes(q) ?? false)
      );
    });
  }, [channels.data, favoritesOnly, categoryId, region, visibleCategories, deferredSearch]);

  const play = (channel: IptvChannel) => {
    setPlaying(channel);
    requestAnimationFrame(() =>
      playerRef.current?.scrollIntoView({ behavior: "smooth", block: "nearest" }),
    );
  };

  if (source.isSuccess && !configured) {
    return (
      <PageFrame>
        <PageColumn>
          <PageHeader title={text("page.title")} subtitle={text("page.subtitle")} />
          <SetupCard />
        </PageColumn>
      </PageFrame>
    );
  }

  const loading = source.isLoading || channels.isLoading;
  const loadError = channels.isError && !isNotConfigured(channels.error);

  return (
    <PageFrame>
      <PageColumn width="full">
        <PageHeader
          title={text("page.title")}
          subtitle={text("page.subtitle")}
          actions={
            <div className="flex items-center gap-2">
              <Button asChild variant="ghost" size="icon" title={text("settings.title")}>
                <Link to="/settings/live-tv" aria-label={text("settings.title")}>
                  <Settings2 className="h-4 w-4" aria-hidden="true" />
                </Link>
              </Button>
            </div>
          }
        />

        <div ref={playerRef} className="mb-6 scroll-mt-20">
          {playing ? (
            <div className="mx-auto max-w-4xl">
              <LiveTvPlayer key={playing.id} channel={playing} onClose={() => setPlaying(null)} />
            </div>
          ) : null}
        </div>

        <div className="mb-5 flex flex-col gap-3">
          {regions.length > 1 ? (
            <div className="flex flex-wrap gap-2">
              <Chip
                active={region === ""}
                onClick={() => {
                  setRegion("");
                  setCategoryId("");
                }}
              >
                {text("page.allRegions")}
              </Chip>
              {regions.map((r) => (
                <Chip
                  key={r}
                  active={region === r}
                  onClick={() => {
                    setRegion(r);
                    setCategoryId("");
                  }}
                >
                  {r}
                </Chip>
              ))}
            </div>
          ) : null}
          <div className="flex flex-col gap-3 sm:flex-row">
            <button
              type="button"
              onClick={toggleFavoritesOnly}
              aria-pressed={favoritesOnly}
              className={cn(
                "focus-visible:ring-ring inline-flex h-10 shrink-0 items-center justify-center gap-2 rounded-xl border px-3 text-sm font-medium transition-colors focus-visible:ring-2 focus-visible:outline-none",
                favoritesOnly
                  ? "border-rose-500/50 bg-rose-500/10 text-rose-600 dark:text-rose-400"
                  : "hover:bg-muted text-muted-foreground hover:text-foreground",
              )}
            >
              <Heart
                className={cn("h-4 w-4", favoritesOnly && "fill-current")}
                aria-hidden="true"
              />
              {text("favorites.filter", { count: favoriteCount })}
            </button>
            <select
              className="border-input bg-background focus-visible:ring-ring h-10 rounded-xl border px-3 text-sm focus-visible:ring-2 focus-visible:outline-none sm:w-72"
              value={categoryId}
              onChange={(e) => setCategoryId(e.target.value)}
              aria-label={text("page.allCategories")}
            >
              <option value="">{text("page.allCategories")}</option>
              {visibleCategories.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name} ({c.channel_count})
                </option>
              ))}
            </select>
            <div className="relative flex-1">
              <Search
                className="text-muted-foreground pointer-events-none absolute start-3 top-1/2 h-4 w-4 -translate-y-1/2"
                aria-hidden="true"
              />
              <Input
                type="search"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder={text("page.search")}
                aria-label={text("page.search")}
                className="ps-9"
              />
            </div>
          </div>
          {channels.data ? (
            <p className="text-muted-foreground text-xs">
              {text("page.channels", { count: filtered.length })}
            </p>
          ) : null}
        </div>

        {loading ? (
          <div className="text-muted-foreground flex items-center justify-center gap-2 py-16 text-sm">
            <Loader2 className="h-5 w-5 animate-spin" aria-hidden="true" />
          </div>
        ) : loadError ? (
          <div className="surface-panel-subtle flex flex-col items-center gap-3 rounded-2xl p-8 text-center text-sm">
            <p>{text("page.loadError")}</p>
            <Button variant="secondary" size="sm" onClick={() => void channels.refetch()}>
              {text("page.retry")}
            </Button>
          </div>
        ) : filtered.length === 0 ? (
          <p className="text-muted-foreground py-16 text-center text-sm">
            {text(favoritesOnly && favoriteCount === 0 ? "favorites.empty" : "page.noChannels")}
          </p>
        ) : (
          <LiveTvGuide
            channels={filtered.slice(0, limit)}
            playingId={playing?.id}
            onPlay={play}
            onToggleFavorite={toggleFavorite}
          />
        )}
        {!loading && filtered.length > limit ? (
          <LoadMore onVisible={() => setPaging({ key: filterKey, limit: limit + PAGE_SIZE })} />
        ) : null}
      </PageColumn>
    </PageFrame>
  );
}

function SetupCard() {
  const text = useLiveTvText();
  return (
    <div className="surface-panel flex flex-col items-start gap-4 rounded-2xl border p-6">
      <div className="bg-primary/10 text-primary flex h-12 w-12 items-center justify-center rounded-xl">
        <Tv className="h-6 w-6" aria-hidden="true" />
      </div>
      <div className="space-y-1.5">
        <h2 className="text-lg font-semibold">{text("setup.title")}</h2>
        <p className="text-muted-foreground max-w-prose text-sm">{text("setup.body")}</p>
      </div>
      <Button asChild>
        <Link to="/settings/live-tv">{text("setup.action")}</Link>
      </Button>
    </div>
  );
}

function Chip({
  active,
  onClick,
  children,
}: {
  active: boolean;
  onClick: () => void;
  children: React.ReactNode;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-pressed={active}
      className={cn(
        "focus-visible:ring-ring rounded-full border px-3 py-1 text-sm font-medium transition-colors focus-visible:ring-2 focus-visible:outline-none",
        active
          ? "bg-primary text-primary-foreground border-transparent"
          : "hover:bg-muted text-muted-foreground hover:text-foreground",
      )}
    >
      {children}
    </button>
  );
}

function LoadMore({ onVisible }: { onVisible: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const node = ref.current;
    if (!node || typeof IntersectionObserver === "undefined") return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) onVisible();
      },
      { rootMargin: "600px" },
    );
    observer.observe(node);
    return () => observer.disconnect();
  }, [onVisible]);
  return (
    <div ref={ref} className="flex justify-center py-6">
      <Loader2 className="text-muted-foreground h-5 w-5 animate-spin" aria-hidden="true" />
    </div>
  );
}
