import { useQuery } from "@tanstack/react-query";
import { ArrowLeft } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";

import { catalogItemFromV2 } from "@/api/v2/catalog";
import { v2 } from "@/api/v2/request";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { createCatalogSearchState, fetchCatalogPage } from "@/hooks/queries/catalog";
import { useCatalogItemDetail } from "@/hooks/queries/catalogRead";
import { useSeasonEpisodes, useSeasons } from "@/hooks/queries/episodes";
import { useDebounce } from "@/hooks/useDebounce";
import { artworkQuery } from "@/lib/artworkWidths";
import { cn } from "@/lib/utils";
import { storage } from "@/utils/storage";

import { CropDialog } from "./CropDialog";

interface Title {
  id: string;
  name: string;
  series: boolean;
}

interface Picture {
  url: string;
  label: string;
  wide: boolean;
}

/**
 * DavyFlix fork: a character as avatar, cut from the pictures the server already
 * has of a film or series (poster, background, seasons, episode stills). The cut
 * is uploaded as the profile's own picture, so every app shows it.
 */
export function ScenePicker({
  dutch,
  busy,
  onPick,
}: {
  dutch: boolean;
  busy: boolean;
  onPick: (file: File) => void;
}) {
  const [query, setQuery] = useState("");
  const [title, setTitle] = useState<Title | null>(null);
  const [image, setImage] = useState<ImageBitmap | null>(null);
  const [loading, setLoading] = useState("");

  async function open(url: string) {
    setLoading(url);
    try {
      // no-store: a copy the <img> cached without CORS headers would be refused.
      const response = await fetch(url, { cache: "no-store" });
      if (!response.ok) throw new Error(`picture answered ${response.status}`);
      setImage(await createImageBitmap(await response.blob()));
    } catch {
      toast.error(
        dutch ? "Dit beeld kon niet geladen worden." : "This picture could not be loaded.",
      );
    } finally {
      setLoading("");
    }
  }

  return (
    <div className="mb-6 space-y-3">
      <div>
        <h3 className="text-sm font-medium">
          {dutch ? "Personage uit een film of serie" : "Character from a film or series"}
        </h3>
        <p className="text-muted-foreground text-xs">
          {dutch
            ? "Kies of zoek een titel, kies een beeld waar het personage op staat en zoom in op het gezicht."
            : "Pick or search a title, choose a picture that shows the character and zoom in on the face."}
        </p>
      </div>
      {title ? (
        <TitlePictures
          key={title.id}
          title={title}
          dutch={dutch}
          loading={loading}
          onBack={() => setTitle(null)}
          onOpen={(url) => void open(url)}
        />
      ) : (
        <TitleSearch dutch={dutch} query={query} onQuery={setQuery} onTitle={setTitle} />
      )}
      {image ? (
        <CropDialog
          image={image}
          dutch={dutch}
          busy={busy}
          onCancel={() => setImage(null)}
          onSave={(file) => {
            onPick(file);
            setImage(null);
          }}
        />
      ) : null}
    </div>
  );
}

function TitleSearch({
  dutch,
  query,
  onQuery,
  onTitle,
}: {
  dutch: boolean;
  query: string;
  onQuery: (query: string) => void;
  onTitle: (title: Title) => void;
}) {
  const name = useDebounce(query.trim(), 300);
  const search = useQuery({
    queryKey: ["davyflix", "avatar-titles", name],
    queryFn: ({ signal }) =>
      fetchCatalogPage(
        createCatalogSearchState("query", { q: name }),
        24,
        0,
        { signal, artwork: artworkQuery("grid") },
        false,
      ),
    enabled: name.length >= 2,
  });
  const searching = name.length >= 2;
  // Before a search: the films and series most people here know, from the taste
  // picker. A server without recommendations answers none.
  const popular = useQuery({
    queryKey: ["davyflix", "avatar-popular", storage.get(storage.KEYS.PROFILE_ID)],
    queryFn: async ({ signal }) =>
      (
        await v2("GET /api/v2/recommendations/taste-seed/items", { query: { limit: 32 }, signal })
      ).items.map(catalogItemFromV2),
    enabled: !searching,
    staleTime: 300_000,
    retry: false,
  });
  const items = searching ? search.data?.items : popular.data;
  const titles = (items ?? []).filter((item) => item.type === "movie" || item.type === "series");
  const label = dutch ? "Zoek een film of serie" : "Search a film or series";
  return (
    <>
      <Input
        type="search"
        value={query}
        onChange={(event) => onQuery(event.target.value)}
        placeholder={label}
        aria-label={label}
        className="max-w-md"
      />
      {searching && !search.isPending && titles.length === 0 ? (
        <p className="text-muted-foreground text-sm" role="status">
          {search.isError
            ? dutch
              ? "Zoeken is mislukt. Probeer het opnieuw."
              : "The search failed. Try again."
            : dutch
              ? "Niets gevonden in je bibliotheek."
              : "Nothing found in your library."}
        </p>
      ) : null}
      {titles.length > 0 ? (
        <div className="grid max-h-96 grid-cols-4 gap-3 overflow-y-auto p-1 sm:grid-cols-6 lg:grid-cols-8">
          {titles.map((item) => (
            <button
              key={item.content_id}
              type="button"
              className="group min-w-0 text-start outline-none"
              onClick={() =>
                onTitle({ id: item.content_id, name: item.title, series: item.type === "series" })
              }
            >
              <img
                src={item.poster_url}
                alt=""
                loading="lazy"
                className="bg-muted group-focus-visible:ring-ring aspect-[2/3] w-full rounded-md object-cover group-focus-visible:ring-2"
              />
              <span className="text-muted-foreground mt-1 block truncate text-xs">
                {item.title}
              </span>
            </button>
          ))}
        </div>
      ) : null}
    </>
  );
}

function TitlePictures({
  title,
  dutch,
  loading,
  onBack,
  onOpen,
}: {
  title: Title;
  dutch: boolean;
  loading: string;
  onBack: () => void;
  onOpen: (url: string) => void;
}) {
  const [chosenSeason, setChosenSeason] = useState<number | null>(null);
  const detail = useCatalogItemDetail(title.id);
  const seasonList = useSeasons(title.series ? title.id : undefined);
  const seasons = seasonList.data?.seasons ?? [];
  const season = chosenSeason ?? seasons.find((s) => !s.is_specials)?.season_number ?? null;
  const episodes = useSeasonEpisodes(
    title.series && season !== null ? title.id : undefined,
    season ?? 0,
  );

  const pictures: Picture[] = [];
  const add = (url: string | undefined, label: string, wide: boolean) => {
    if (url && !pictures.some((picture) => picture.url === url))
      pictures.push({ url, label, wide });
  };
  add(detail.data?.poster_url, "Poster", false);
  add(detail.data?.backdrop_url, dutch ? "Achtergrond" : "Background", true);
  const current = seasons.find((s) => s.season_number === season);
  add(current?.poster_url, current?.title ?? "", false);
  for (const episode of episodes.data?.episodes ?? []) {
    add(episode.still_url, `${episode.episode_number}. ${episode.title}`, true);
  }

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-3">
        <Button variant="ghost" size="sm" onClick={onBack}>
          <ArrowLeft className="size-4" />
          {dutch ? "Andere titel" : "Other title"}
        </Button>
        <span className="text-sm font-medium">{title.name}</span>
        {seasons.length > 1 ? (
          <select
            value={season ?? ""}
            onChange={(event) => setChosenSeason(Number(event.target.value))}
            aria-label={dutch ? "Seizoen" : "Season"}
            className="border-input bg-background h-8 rounded-md border px-2 text-sm"
          >
            {seasons.map((s) => (
              <option key={s.content_id} value={s.season_number}>
                {s.title || `${dutch ? "Seizoen" : "Season"} ${s.season_number}`}
              </option>
            ))}
          </select>
        ) : null}
      </div>
      {pictures.length === 0 ? (
        <p className="text-muted-foreground text-sm" role="status">
          {detail.isPending
            ? dutch
              ? "Beelden laden…"
              : "Loading pictures…"
            : dutch
              ? "Geen beelden gevonden."
              : "No pictures found."}
        </p>
      ) : (
        <div className="flex max-h-96 flex-wrap gap-3 overflow-y-auto p-1">
          {pictures.map((picture) => (
            <button
              key={picture.url}
              type="button"
              title={picture.label}
              disabled={loading !== ""}
              onClick={() => onOpen(picture.url)}
              className="focus-visible:ring-ring rounded-md outline-none focus-visible:ring-2"
            >
              <img
                src={picture.url}
                alt={picture.label}
                loading="lazy"
                className={cn(
                  "bg-muted h-28 rounded-md object-cover",
                  picture.wide ? "aspect-video" : "aspect-[2/3]",
                  loading === picture.url && "animate-pulse",
                )}
              />
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
