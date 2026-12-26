import { useId, useRef, useState } from "react";
import { Loader2 } from "lucide-react";
import { toast } from "sonner";

import { v2ErrorText } from "@/api/v2/request";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

import {
  useLiveChannels,
  useLiveOptions,
  useSaveLiveChannel,
  type LiveChannelWrite,
} from "./adminApi";
import { genreChannel, onlyGenreOf } from "./channelRule";
import { Choice } from "./liveChannelParts";
import { useLiveTvText } from "./messages";

const ORDERINGS = ["shuffle_shows", "shuffle", "oldest", "newest", "added"] as const;

/** DavyFlix fork: one channel per genre, made in one go. */
export function LiveGenreChannels({ onDone }: { onDone: () => void }) {
  const text = useLiveTvText();
  const options = useLiveOptions();
  const channels = useLiveChannels();
  const save = useSaveLiveChannel();
  const [ordering, setOrdering] = useState<LiveChannelWrite["ordering"]>("shuffle_shows");
  const [first, setFirst] = useState("");
  // Only what was ticked or unticked by hand; a genre with a channel starts off.
  const [picked, setPicked] = useState<ReadonlyMap<string, boolean>>(new Map());
  const [made, setMade] = useState<number | null>(null);
  const running = useRef(false);
  const id = useId();

  const existing = new Map(
    (channels.data ?? []).flatMap((channel) => {
      const genre = onlyGenreOf(channel.rule);
      return genre === undefined ? [] : [[genre, channel] as const];
    }),
  );
  const genres = options.data?.genres ?? [];
  const isOn = (genre: string) => picked.get(genre) ?? !existing.has(genre);
  const chosen = genres.filter((g) => isOn(g.id));
  const ready = options.data !== undefined && channels.data !== undefined;
  const busy = made !== null;

  const create = async () => {
    if (running.current) return;
    running.current = true;
    let done = 0;
    setMade(0);
    try {
      const start = Number(first) || 0;
      for (const [index, genre] of chosen.entries()) {
        await save.mutateAsync({
          id: null,
          body: genreChannel(genre.id, index, ordering, start > 0 ? start + index : 0),
        });
        done += 1;
        setMade(done);
      }
      toast.success(text("genres.created", { count: done }));
      onDone();
    } catch (error) {
      // Those that were made now show as existing and are off again.
      setPicked(
        (now) => new Map([...now, ...chosen.slice(0, done).map((g) => [g.id, false] as const)]),
      );
      toast.error(text("genres.failed", { count: done }), {
        description: v2ErrorText(error, text("build.saveFailed")),
      });
    } finally {
      running.current = false;
      setMade(null);
    }
  };

  return (
    <div className="surface-panel space-y-5 rounded-2xl border p-5">
      <div>
        <h2 className="text-lg font-semibold">{text("genres.title")}</h2>
        <p className="text-muted-foreground mt-1 text-sm">{text("genres.help")}</p>
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        <Choice
          label={text("build.ordering")}
          value={ordering}
          options={ORDERINGS.map((o) => [o, text(`build.ordering.${o}`)])}
          onChange={setOrdering}
        />
        <div className="space-y-1.5">
          <Label htmlFor={`${id}-first`}>{text("genres.first")}</Label>
          <Input
            id={`${id}-first`}
            type="number"
            min={1}
            max={99000}
            value={first}
            placeholder={text("genres.first.hint")}
            onChange={(e) => setFirst(e.target.value)}
          />
        </div>
      </div>
      {options.isError || channels.isError ? (
        <p className="text-sm">{text("build.loadFailed")}</p>
      ) : !ready ? (
        <Loader2 className="text-muted-foreground mx-auto my-8 h-5 w-5 animate-spin" />
      ) : genres.length === 0 ? (
        <p className="text-muted-foreground text-sm">{text("build.none")}</p>
      ) : (
        <>
          <div className="flex gap-2">
            <Button
              size="sm"
              variant="outline"
              disabled={busy}
              onClick={() => setPicked(new Map(genres.map((g) => [g.id, true])))}
            >
              {text("genres.all")}
            </Button>
            <Button
              size="sm"
              variant="ghost"
              disabled={busy}
              onClick={() => setPicked(new Map(genres.map((g) => [g.id, false])))}
            >
              {text("genres.none")}
            </Button>
          </div>
          <ul className="grid gap-x-6 sm:grid-cols-2">
            {genres.map((genre) => {
              const channel = existing.get(genre.id);
              return (
                <li key={genre.id}>
                  <label className="flex items-center gap-2.5 py-1.5 text-sm">
                    <input
                      type="checkbox"
                      className="accent-primary h-4 w-4"
                      disabled={busy}
                      checked={isOn(genre.id)}
                      onChange={(e) =>
                        setPicked(new Map([...picked, [genre.id, e.target.checked]]))
                      }
                    />
                    <span className="truncate">{genre.name}</span>
                    <span className="text-muted-foreground truncate text-xs">
                      {channel
                        ? text("genres.existing", { name: channel.name })
                        : text("genres.titles", { count: genre.count })}
                    </span>
                  </label>
                </li>
              );
            })}
          </ul>
        </>
      )}
      <div className="flex gap-2">
        <Button disabled={!ready || busy || chosen.length === 0} onClick={() => void create()}>
          {busy ? <Loader2 className="me-1.5 h-4 w-4 animate-spin" aria-hidden="true" /> : null}
          {busy
            ? text("genres.busy", { done: made ?? 0, count: chosen.length })
            : text("genres.create", { count: chosen.length })}
        </Button>
        <Button variant="ghost" disabled={busy} onClick={onDone}>
          {text("build.cancel")}
        </Button>
      </div>
    </div>
  );
}
