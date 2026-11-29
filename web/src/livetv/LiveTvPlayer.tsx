import { useCallback, useEffect, useRef, useState } from "react";
import Hls, { type HlsConfig } from "hls.js";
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

/** Automatic re-tunes in a row before the player gives up and shows Retry. */
const MAX_RECONNECTS = 6;
/** Playback this long without trouble resets the reconnect budget. */
const STABLE_MS = 30_000;
/** A playing stream whose clock stands still this long is re-tuned. */
const STALL_MS = 25_000;

/**
 * hls.js tuned for live channels: keep a few segments behind the live edge,
 * reload the playlist in the background, and retry slow or failed loads
 * several times before an error becomes fatal.
 */
const LIVE_RETRY = { maxNumRetry: 6, retryDelayMs: 1_000, maxRetryDelayMs: 8_000 };
const LIVE_HLS_CONFIG: Partial<HlsConfig> = {
  enableWorker: true,
  lowLatencyMode: false,
  liveSyncDurationCount: 3,
  liveMaxLatencyDurationCount: 10,
  maxBufferLength: 30,
  backBufferLength: 30,
  playlistLoadPolicy: {
    default: {
      maxTimeToFirstByteMs: 10_000,
      maxLoadTimeMs: 20_000,
      timeoutRetry: LIVE_RETRY,
      errorRetry: LIVE_RETRY,
    },
  },
  fragLoadPolicy: {
    default: {
      maxTimeToFirstByteMs: 10_000,
      maxLoadTimeMs: 30_000,
      timeoutRetry: LIVE_RETRY,
      errorRetry: LIVE_RETRY,
    },
  },
};

function absolute(path: string): string {
  return new URL(path, window.location.origin).toString();
}

function backoff(n: number): number {
  return Math.min(1000 * 2 ** n, 15_000);
}

/**
 * The built-in Live TV player. Streams come from the server's own play route
 * (same origin, so http:// providers never trip mixed-content blocking): HLS
 * through hls.js (or natively on Safari), MPEG-TS through mpegts.js. TS comes
 * first; when it cannot play here and the provider also offers HLS, the
 * player falls back, and the other way round.
 *
 * A live stream drops now and then: the provider closes the connection, a
 * session expires, or the picture silently freezes. Any of those re-tunes the
 * channel with a fresh stream link, with backoff, instead of leaving a frozen
 * frame behind.
 */
export function LiveTvPlayer({ channel, onClose }: LiveTvPlayerProps) {
  const text = useLiveTvText();
  const videoRef = useRef<HTMLVideoElement>(null);
  const [stream, setStream] = useState<IptvStream | null>(null);
  const [status, setStatus] = useState<"loading" | "reconnecting" | "playing" | "error">("loading");
  const [attempt, setAttempt] = useState(0);
  const reconnects = useRef(0);

  useEffect(() => {
    const video = videoRef.current;
    if (!video) return;
    const abort = new AbortController();
    let hls: Hls | null = null;
    let ts: MpegtsPlayer | null = null;
    let disposed = false;
    let retrying = false;
    let everPlayed = false;
    let retryTimer: number | undefined;
    let stableTimer: number | undefined;
    let lastTime = -1;
    let lastProgress = Date.now();

    const fail = () => {
      if (!disposed) setStatus("error");
    };
    // Re-tune with a fresh stream link. The effect reruns on the new attempt,
    // which tears this player down first.
    const reconnect = () => {
      if (disposed || retrying) return;
      retrying = true;
      window.clearTimeout(stableTimer);
      if (reconnects.current >= MAX_RECONNECTS) {
        fail();
        return;
      }
      const delay = backoff(reconnects.current);
      reconnects.current += 1;
      setStatus("reconnecting");
      retryTimer = window.setTimeout(() => {
        if (!disposed) setAttempt((n) => n + 1);
      }, delay);
    };
    const playing = () => {
      if (disposed || retrying) return;
      everPlayed = true;
      lastProgress = Date.now();
      setStatus("playing");
      window.clearTimeout(stableTimer);
      stableTimer = window.setTimeout(() => {
        reconnects.current = 0;
      }, STABLE_MS);
    };
    video.addEventListener("playing", playing);
    video.addEventListener("ended", reconnect);

    // Catches the hangs no library reports: the stream stays "open" but no
    // new frames arrive, so the clock stops.
    const watchdog = window.setInterval(() => {
      if (!everPlayed || retrying || video.paused) {
        lastProgress = Date.now();
        return;
      }
      if (video.currentTime !== lastTime) {
        lastTime = video.currentTime;
        lastProgress = Date.now();
      } else if (Date.now() - lastProgress > STALL_MS) {
        reconnect();
      }
    }, 2_000);

    const playTs = async (url: string, fallbackHls?: string) => {
      const mpegts = (await import("mpegts.js")).default;
      if (disposed) return;
      if (!mpegts.getFeatureList().mseLivePlayback) {
        if (fallbackHls) playHls(fallbackHls, undefined);
        else fail();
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
          // An endless stream would otherwise fill the source buffer until
          // the browser refuses more data.
          autoCleanupSourceBuffer: true,
          autoCleanupMaxBackwardDuration: 60,
          autoCleanupMinBackwardDuration: 30,
        },
      );
      const player = ts;
      ts.on(mpegts.Events.ERROR, () => {
        if (!everPlayed && fallbackHls && !disposed) {
          // TS never got going here: try the HLS form instead.
          player.destroy();
          if (ts === player) ts = null;
          playHls(fallbackHls, undefined);
          return;
        }
        reconnect();
      });
      // A live TS body never ends on its own; when it does, the provider
      // closed the connection.
      ts.on(mpegts.Events.LOADING_COMPLETE, reconnect);
      ts.attachMediaElement(video);
      ts.load();
      void Promise.resolve(ts.play()).catch(() => undefined);
    };

    // An arrow, not a function declaration, so `video` stays narrowed to
    // non-null; playTs only calls it after both are defined.
    const playHls = (url: string, fallbackTs: string | undefined) => {
      const broken = () => {
        if (!everPlayed && fallbackTs) {
          void playTs(fallbackTs);
        } else {
          reconnect();
        }
      };
      if (Hls.isSupported()) {
        let mediaRecoveries = 0;
        let networkRecoveries = 0;
        hls = new Hls({
          ...LIVE_HLS_CONFIG,
          // Never an end time: the bar shows a live stream, not a video
          // that runs out.
          liveDurationInfinity: true,
        });
        // A segment arriving means the network is fine again.
        hls.on(Hls.Events.FRAG_LOADED, () => {
          networkRecoveries = 0;
        });
        hls.on(Hls.Events.ERROR, (_event, data) => {
          if (!data.fatal || disposed) return;
          if (data.type === Hls.ErrorTypes.MEDIA_ERROR && mediaRecoveries < 2) {
            mediaRecoveries += 1;
            hls?.recoverMediaError();
            return;
          }
          // A hiccup after playback started: resume loading in place, so
          // the buffer refills without tearing the stream down.
          if (data.type === Hls.ErrorTypes.NETWORK_ERROR && everPlayed && networkRecoveries < 3) {
            networkRecoveries += 1;
            hls?.startLoad();
            return;
          }
          hls?.destroy();
          hls = null;
          broken();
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
        video.addEventListener("error", broken, { once: true });
        void video.play().catch(() => undefined);
        return;
      }
      if (fallbackTs) {
        void playTs(fallbackTs);
      } else {
        fail();
      }
    };

    fetchIptvStream(channel.id, abort.signal)
      .then((tuned) => {
        if (disposed) return;
        setStream(tuned);
        // MPEG-TS first: one continuous connection to the provider, the
        // way IPTV boxes play it. HLS reloads a playlist and opens a new
        // provider connection per segment, which some panels answer by
        // ending the session. HLS stays for browsers without MSE (iPhone)
        // and providers without TS.
        if (tuned.ts_url) {
          void playTs(tuned.ts_url, tuned.hls_url);
        } else if (tuned.hls_url) {
          playHls(tuned.hls_url, undefined);
        } else {
          fail();
        }
      })
      .catch(() => {
        if (!abort.signal.aborted) reconnect();
      });

    return () => {
      disposed = true;
      abort.abort();
      window.clearTimeout(retryTimer);
      window.clearTimeout(stableTimer);
      window.clearInterval(watchdog);
      video.removeEventListener("playing", playing);
      video.removeEventListener("ended", reconnect);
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

  const retry = useCallback(() => {
    reconnects.current = 0;
    setStatus("loading");
    setAttempt((n) => n + 1);
  }, []);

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
        {status === "loading" || status === "reconnecting" ? (
          <div className="pointer-events-none absolute inset-0 flex items-center justify-center gap-2 text-sm text-white/90">
            <Loader2 className="h-5 w-5 animate-spin" aria-hidden="true" />
            {text(status === "loading" ? "player.loading" : "player.reconnecting")}
          </div>
        ) : null}
        {status === "error" ? (
          <div className="absolute inset-0 flex flex-col items-center justify-center gap-3 bg-black/80 p-4 text-center text-sm text-white">
            <p>{text("player.error")}</p>
            <Button size="sm" variant="secondary" onClick={retry}>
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
