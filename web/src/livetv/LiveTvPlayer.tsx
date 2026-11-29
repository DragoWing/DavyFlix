import { useCallback, useEffect, useRef, useState } from "react";
import Hls from "hls.js";
import { ExternalLink, Loader2, RotateCcw, X } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { copyTextToClipboard } from "@/lib/clipboard";

import { fetchIptvStream, type IptvChannel, type IptvStream } from "./api";
import { useLiveTvText } from "./messages";
import { formatTime } from "./time";

type MpegtsModule = typeof import("mpegts.js").default;
type MpegtsPlayer = ReturnType<MpegtsModule["createPlayer"]>;

interface LiveTvPlayerProps {
  channel: IptvChannel;
  onClose: () => void;
}

function absolute(path: string): string {
  return new URL(path, window.location.origin).toString();
}

/**
 * The built-in Live TV player. Streams come from the server's own play route
 * (same origin, so http:// providers never trip mixed-content blocking): HLS
 * through hls.js (or natively on Safari), MPEG-TS through mpegts.js. When the
 * HLS form fails and the provider also offers TS, the player falls back.
 */
export function LiveTvPlayer({ channel, onClose }: LiveTvPlayerProps) {
  const text = useLiveTvText();
  const videoRef = useRef<HTMLVideoElement>(null);
  const [stream, setStream] = useState<IptvStream | null>(null);
  const [status, setStatus] = useState<"loading" | "playing" | "error">("loading");
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const video = videoRef.current;
    if (!video) return;
    const abort = new AbortController();
    let hls: Hls | null = null;
    let ts: MpegtsPlayer | null = null;
    let disposed = false;

    const fail = () => {
      if (!disposed) setStatus("error");
    };
    const playing = () => {
      if (!disposed) setStatus("playing");
    };
    video.addEventListener("playing", playing);

    const playTs = async (url: string) => {
      const mpegts = (await import("mpegts.js")).default;
      if (disposed) return;
      if (!mpegts.getFeatureList().mseLivePlayback) {
        fail();
        return;
      }
      ts = mpegts.createPlayer(
        { type: "mpegts", isLive: true, url: absolute(url) },
        {
          enableWorker: true,
          lazyLoad: false,
          liveBufferLatencyChasing: true,
          liveBufferLatencyMaxLatency: 8,
          liveBufferLatencyMinRemain: 2,
        },
      );
      ts.on(mpegts.Events.ERROR, fail);
      ts.attachMediaElement(video);
      ts.load();
      void Promise.resolve(ts.play()).catch(() => undefined);
    };

    const playHls = (url: string, fallbackTs: string | undefined) => {
      if (Hls.isSupported()) {
        hls = new Hls({ lowLatencyMode: false, liveSyncDurationCount: 3, enableWorker: true });
        hls.on(Hls.Events.ERROR, (_event, data) => {
          if (!data.fatal || disposed) return;
          if (data.type === Hls.ErrorTypes.MEDIA_ERROR) {
            hls?.recoverMediaError();
            return;
          }
          hls?.destroy();
          hls = null;
          if (fallbackTs) {
            void playTs(fallbackTs);
          } else {
            fail();
          }
        });
        hls.loadSource(url);
        hls.attachMedia(video);
        hls.on(Hls.Events.MANIFEST_PARSED, () => {
          void video.play().catch(() => undefined);
        });
        return;
      }
      if (video.canPlayType("application/vnd.apple.mpegurl")) {
        video.src = url;
        video.addEventListener("error", () => (fallbackTs ? void playTs(fallbackTs) : fail()), {
          once: true,
        });
        void video.play().catch(() => undefined);
        return;
      }
      if (fallbackTs) {
        void playTs(fallbackTs);
      } else {
        fail();
      }
    };

    setStatus("loading");
    fetchIptvStream(channel.id, abort.signal)
      .then((tuned) => {
        if (disposed) return;
        setStream(tuned);
        if (tuned.hls_url) {
          playHls(tuned.hls_url, tuned.ts_url);
        } else if (tuned.ts_url) {
          void playTs(tuned.ts_url);
        } else {
          fail();
        }
      })
      .catch(() => {
        if (!abort.signal.aborted) fail();
      });

    return () => {
      disposed = true;
      abort.abort();
      video.removeEventListener("playing", playing);
      hls?.destroy();
      if (ts) {
        ts.pause();
        ts.unload();
        ts.detachMediaElement();
        ts.destroy();
      }
      // Stop the browser from holding the upstream connection open: most
      // providers allow only one or two streams at a time.
      video.removeAttribute("src");
      video.load();
    };
  }, [channel.id, attempt]);

  const copyExternal = useCallback(async () => {
    const url = stream?.ts_url ?? stream?.hls_url;
    if (!url) return;
    await copyTextToClipboard(absolute(url));
    toast.success(text("player.copied"));
  }, [stream, text]);

  const now = channel.now;

  return (
    <section
      aria-label={channel.name}
      className="surface-panel overflow-hidden rounded-2xl border shadow-lg"
    >
      <div className="relative aspect-video w-full bg-black">
        <video
          ref={videoRef}
          className="h-full w-full"
          controls
          autoPlay
          playsInline
          aria-label={channel.name}
        />
        {status === "loading" ? (
          <div className="pointer-events-none absolute inset-0 flex items-center justify-center gap-2 text-sm text-white/90">
            <Loader2 className="h-5 w-5 animate-spin" aria-hidden="true" />
            {text("player.loading")}
          </div>
        ) : null}
        {status === "error" ? (
          <div className="absolute inset-0 flex flex-col items-center justify-center gap-3 bg-black/80 p-4 text-center text-sm text-white">
            <p>{text("player.error")}</p>
            <Button size="sm" variant="secondary" onClick={() => setAttempt((n) => n + 1)}>
              <RotateCcw className="me-1.5 h-4 w-4" aria-hidden="true" />
              {text("player.retry")}
            </Button>
          </div>
        ) : null}
      </div>
      <div className="flex flex-wrap items-center gap-3 p-3 sm:p-4">
        {channel.logo_url ? (
          <img
            src={channel.logo_url}
            alt=""
            className="h-10 w-14 shrink-0 object-contain"
            loading="lazy"
          />
        ) : null}
        <div className="min-w-0 flex-1">
          <p className="truncate font-semibold">{channel.name}</p>
          {now ? (
            <p className="text-muted-foreground truncate text-sm">
              {formatTime(now.start)}–{formatTime(now.end)} · {now.title}
            </p>
          ) : null}
        </div>
        <Button
          size="sm"
          variant="ghost"
          onClick={() => void copyExternal()}
          disabled={!stream}
          title={text("player.openExternal")}
          aria-label={text("player.openExternal")}
        >
          <ExternalLink className="h-4 w-4" aria-hidden="true" />
        </Button>
        <Button
          size="sm"
          variant="ghost"
          onClick={onClose}
          title={text("player.close")}
          aria-label={text("player.close")}
        >
          <X className="h-4 w-4" aria-hidden="true" />
        </Button>
      </div>
    </section>
  );
}
