import { useState } from "react";
import { Loader2, Pencil, Plus, Trash2, Tv } from "lucide-react";
import { toast } from "sonner";

import { v2ErrorText } from "@/api/v2/request";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";

import { useDeleteLiveChannel, useLiveChannels, type LiveChannel } from "./adminApi";
import { emptyChannel, editableChannel, type LivePreset } from "./channelRule";
import { LiveChannelForm } from "./LiveChannelForm";
import { LiveGenreChannels } from "./LiveGenreChannels";
import { LiveNewChannel } from "./LiveNewChannel";
import { useLiveTvText } from "./messages";

type View =
  | "list"
  | "choose"
  | "genres"
  | { channel: LiveChannel }
  | { preset: LivePreset | undefined };

/** DavyFlix fork: Settings → Live → Channels, the 24/7 channels built from the library. */
export function LiveChannels() {
  const text = useLiveTvText();
  const channels = useLiveChannels();
  const remove = useDeleteLiveChannel();
  const [view, setView] = useState<View>("list");
  const [deleting, setDeleting] = useState<LiveChannel | null>(null);

  const back = () => setView("list");
  if (view === "choose") {
    return (
      <LiveNewChannel
        onChoose={(preset) => setView({ preset })}
        onGenres={() => setView("genres")}
        onBack={back}
      />
    );
  }
  if (view === "genres") return <LiveGenreChannels onDone={back} />;
  if (view !== "list") {
    const channel = "channel" in view ? view.channel : null;
    const preset = "preset" in view ? view.preset : undefined;
    return (
      <LiveChannelForm
        channel={channel}
        preset={preset}
        initial={channel ? editableChannel(channel) : emptyChannel(preset)}
        onDone={back}
      />
    );
  }

  const items = channels.data ?? [];
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <p className="text-muted-foreground max-w-prose text-sm">{text("build.subtitle")}</p>
        <Button onClick={() => setView("choose")}>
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
                onClick={() => setView({ channel })}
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
