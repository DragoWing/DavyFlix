import { useCallback, useEffect, useRef, useState } from "react";
import { useReportWatching } from "@/davyflix/presence/presenceStore";
import Hls, { type HlsConfig } from "hls.js";
import { Captions, ExternalLink, Loader2, Maximize, Minimize, RotateCcw, X } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { useSubtitleAppearanceSetting } from "@/hooks/queries/subtitleAppearance";
import { useAppLanguage } from "@/i18n";
import { copyTextToClipboard } from "@/lib/clipboard";
import { cn } from "@/lib/utils";
import { SubtitleAppearancePanel } from "@/player/components/SubtitleAppearancePanel";

import { fetchIptvStream, type IptvChannel, type IptvStream } from "./api";
import { CaptionOverlay, CaptionsMenu } from "./LiveTvCaptions";
import {
  readCaptionChoice,
  readLiveCaptionLanguage,
  storeCaptionChoice,
  storeLiveCaptionLanguage,
  useActiveCueText,
  useCaptionTracks,
  useLiveCaptions,
  type CaptionChoice,
} from "./captions";
import { useLiveTvText } from "./messages";
import { currentProgrammes, formatTime, programmeProgress, useNow } from "./time";

type MpegtsModule = typeof import("mpegts.js").default;
type MpegtsPlayer = ReturnType<MpegtsModule["createPlayer"]>;

interface LiveTvPlayerProps {
  channel: IptvChannel;
  onClose: () => void;
  /**
   * Small preview above the guide: the bar under the picture shows only the
   * buttons, since the info panel next to it names the channel.
   */
  compact?: boolean;
  /** Zap by delta places in the guide's list (+1 is the next channel). */
  onZap?: (delta: number) => void;
  /** Called once per channel after it played for WATCHED_MS. */
  onWatched?: (channelId: string) => void;
  /** Bumped by the page to open full screen (a second click on the playing channel). */
  fullscreenRequest?: number;
}

/** Automatic re-tunes in a row before the player gives up and shows Retry. */
const MAX_RECONNECTS = 6;
/** Playback this long without trouble resets the reconnect budget. */
const STABLE_MS = 30_000;
/** A playing stream whose clock stands still this long is re-tuned. */
const STALL_MS = 25_000;
/** Playback this long counts as watched (zapping past a channel does not). */
const WATCHED_MS = 8_000;
/** How long the info bar stays up after a zap in full screen. */
const INFO_BAR_MS = 4_000;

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

const PREFER_HLS_STORAGE_KEY = "davyflix.livetv.preferHls";

function readPreferHls(): boolean {
  try {
    return window.localStorage.getItem(PREFER_HLS_STORAGE_KEY) === "1";
  } catch {
    return false;
  }
}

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
 * Subtitles: hls.js exposes embedded CEA-608/708 captions and WebVTT
 * renditions as text tracks, which the CC menu lists. mpegts.js exposes none,
 * so a viewer who wants embedded subtitles can switch this browser to the
 * HLS form from that menu (remembered per browser); everyone else keeps the
 * steadier TS connection. Live Captions transcribe the audio as a fallback.
 *
 * A live stream drops now and then: the provider closes the connection, a
 * session expires, or the picture silently freezes. Any of those re-tunes the
 * channel with a fresh stream link, with backoff, instead of leaving a frozen
 * frame behind.
 */
export function LiveTvPlayer({
  channel,
  onClose,
  compact = false,
  onZap,
  onWatched,
  fullscreenRequest = 0,
}: LiveTvPlayerProps) {
  const text = useLiveTvText();
  const videoRef = useRef<HTMLVideoElement>(null);
  const [stream, setStream] = useState<IptvStream | null>(null);
  const [status, setStatus] = useState<"loading" | "reconnecting" | "playing" | "error">("loading");
  const [attempt, setAttempt] = useState(0);
  const reconnects = useRef(0);
  const sectionRef = useRef<HTMLElement>(null);
  const screenRef = useRef<HTMLDivElement>(null);
  const [preferHls, setPreferHls] = useState(readPreferHls);
  const [usingTs, setUsingTs] = useState(true);
  const [captionChoice, setCaptionChoice] = useState<CaptionChoice>(readCaptionChoice);
  const [menuOpen, setMenuOpen] = useState(false);
  const [styleOpen, setStyleOpen] = useState(false);
  const [fullscreen, setFullscreen] = useState(false);
  const language = useAppLanguage();
  const [liveLanguage, setLiveLanguage] = useState(() => readLiveCaptionLanguage(language));
  const { appearance } = useSubtitleAppearanceSetting();
  // DavyFlix: Admin shows "Kijkt nu live: <zender>" while a channel plays.
  useReportWatching({ title: channel.name, live: true });
  const playKey = `${channel.id}:${attempt}:${preferHls ? "hls" : "ts"}`;
  const tracks = useCaptionTracks(videoRef, playKey);
  const cueText = useActiveCueText(videoRef, captionChoice, tracks);
  const live = useLiveCaptions(videoRef, captionChoice.kind === "live", liveLanguage, playKey);

  // The player stays mounted while zapping, so full screen survives a channel
  // change; each channel starts with a full reconnect budget.
  const [infoUntil, setInfoUntil] = useState(0);
  useEffect(() => {
    reconnects.current = 0;
    setStatus("loading");
    setStream(null);
    setInfoUntil(Date.now() + INFO_BAR_MS);
  }, [channel.id]);

  const watchedRef = useRef(onWatched);
  useEffect(() => {
    watchedRef.current = onWatched;
  }, [onWatched]);
  const isPlaying = status === "playing";
  useEffect(() => {
    if (!isPlaying) return;
    const id = window.setTimeout(() => watchedRef.current?.(channel.id), WATCHED_MS);
    return () => window.clearTimeout(id);
  }, [isPlaying, channel.id]);

  useEffect(() => {
    if (infoUntil <= Date.now()) return;
    const id = window.setTimeout(() => setInfoUntil(0), infoUntil - Date.now());
    return () => window.clearTimeout(id);
  }, [infoUntil]);

  // Where the player sat before it went full screen, for the zoom (FLIP).
  const smallRectRef = useRef<DOMRect | null>(null);
  const enterFullscreen = useCallback(() => {
    const section = sectionRef.current;
    if (!section) return;
    smallRectRef.current = section.getBoundingClientRect();
    void section.requestFullscreen().catch(() => undefined);
  }, []);

  useEffect(() => {
    if (fullscreenRequest > 0 && document.fullscreenElement !== sectionRef.current) {
      enterFullscreen();
    }
  }, [fullscreenRequest, enterFullscreen]);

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
      setUsingTs(true);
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
        setUsingTs(false);
        hls = new Hls({
          ...LIVE_HLS_CONFIG,
          // Never an end time: the bar shows a live stream, not a video
          // that runs out.
          liveDurationInfinity: true,
        });
        // Subtitle tracks run "hidden": the caption overlay draws them in
        // the profile's colours instead of the browser's white default.
        hls.subtitleDisplay = false;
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
        setUsingTs(false);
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
        if (preferHls && tuned.hls_url) {
          // Chosen from the CC menu, for the subtitles only HLS exposes.
          playHls(tuned.hls_url, tuned.ts_url);
        } else if (tuned.ts_url) {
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
  }, [channel.id, attempt, preferHls]);

  useEffect(() => {
    const onChange = () => {
      const section = sectionRef.current;
      const isFull = document.fullscreenElement === section;
      setFullscreen(isFull);
      if (!section) return;
      // The same <video> keeps playing; only its box changes. Zoom from the
      // old box to the new one, like a set-top box growing its preview.
      const viewport = new DOMRect(0, 0, window.innerWidth, window.innerHeight);
      const from = isFull ? smallRectRef.current : viewport;
      requestAnimationFrame(() => zoomFrom(section, from));
    };
    document.addEventListener("fullscreenchange", onChange);
    return () => document.removeEventListener("fullscreenchange", onChange);
  }, []);

  const toggleFullscreen = useCallback(() => {
    if (document.fullscreenElement) {
      void document.exitFullscreen().catch(() => undefined);
    } else {
      enterFullscreen();
    }
  }, [enterFullscreen]);

  const chooseCaptions = useCallback((next: CaptionChoice) => {
    setCaptionChoice(next);
    storeCaptionChoice(next);
    if (next.kind !== "live") setMenuOpen(false);
  }, []);

  const switchForm = useCallback((hls: boolean) => {
    try {
      window.localStorage.setItem(PREFER_HLS_STORAGE_KEY, hls ? "1" : "0");
    } catch {
      // Applies to this session only.
    }
    reconnects.current = 0;
    setStatus("loading");
    setPreferHls(hls);
    setMenuOpen(false);
  }, []);

  const changeLiveLanguage = useCallback((lang: string) => {
    setLiveLanguage(lang);
    storeLiveCaptionLanguage(lang);
  }, []);

  const captionText =
    captionChoice.kind === "live" ? live.text : captionChoice.kind === "track" ? cueText : "";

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

  // TV-remote keys while full screen: up/down zap, OK or i shows the info bar.
  const onKeyDown = (e: React.KeyboardEvent) => {
    if (!fullscreen || menuOpen || styleOpen) return;
    // Keys on the control bar's buttons (subtitles, full screen…) are theirs.
    const target = e.target as HTMLElement;
    if (target !== e.currentTarget && target.tagName !== "VIDEO") return;
    // Up and down move through the list like a set-top box guide (up is the
    // channel above); Channel/Page Up goes to the next number.
    const delta =
      e.key === "ArrowDown" || e.key === "PageUp" || e.key === "ChannelUp"
        ? 1
        : e.key === "ArrowUp" || e.key === "PageDown" || e.key === "ChannelDown"
          ? -1
          : 0;
    if (delta !== 0 && onZap) {
      e.preventDefault();
      onZap(delta);
      return;
    }
    if (e.key === "Enter") {
      // OK goes back to the guide: the picture shrinks into the preview.
      e.preventDefault();
      void document.exitFullscreen().catch(() => undefined);
      return;
    }
    if (e.key === "i" || e.key === "Info") {
      e.preventDefault();
      setInfoUntil(Date.now() + INFO_BAR_MS);
    }
  };

  return (
    <section
      ref={sectionRef}
      aria-label={channel.name}
      onKeyDown={onKeyDown}
      className={cn(
        "surface-panel overflow-hidden border shadow-lg",
        compact ? "rounded-xl" : "rounded-2xl",
        fullscreen && "flex flex-col rounded-none border-0",
      )}
    >
      <div
        ref={screenRef}
        className={cn("relative w-full bg-black", fullscreen ? "min-h-0 flex-1" : "aspect-video")}
      >
        <video
          ref={videoRef}
          className="h-full w-full"
          controls
          // Our own button fullscreens the whole player, so captions and the
          // menu stay visible; the native one would show the bare video.
          controlsList="nofullscreen"
          autoPlay
          playsInline
          aria-label={channel.name}
        />
        <CaptionOverlay
          text={captionText}
          appearance={appearance}
          containerRef={screenRef}
          videoRef={videoRef}
        />
        {status === "loading" || status === "reconnecting" ? (
          <div className="pointer-events-none absolute inset-0 flex items-center justify-center gap-2 text-sm text-white/90">
            <Loader2 className="h-5 w-5 animate-spin" aria-hidden="true" />
            {text(status === "loading" ? "player.loading" : "player.reconnecting")}
          </div>
        ) : null}
        {fullscreen && infoUntil > 0 ? <InfoBar channel={channel} /> : null}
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
      <div
        className={cn(
          "relative flex flex-wrap items-center",
          compact ? "gap-1 px-2 py-1" : "gap-3 p-3 sm:p-4",
        )}
      >
        {compact ? (
          <p className="min-w-0 flex-1 truncate ps-1 text-xs font-medium">
            {channel.number ? (
              <span className="text-muted-foreground me-1.5 tabular-nums">{channel.number}</span>
            ) : null}
            {channel.name}
          </p>
        ) : (
          <>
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
          </>
        )}
        <Button
          size="sm"
          variant="ghost"
          onClick={() => setMenuOpen((o) => !o)}
          aria-expanded={menuOpen}
          aria-haspopup="menu"
          title={text("captions.button")}
          aria-label={text("captions.button")}
          className={cn(captionChoice.kind !== "off" && "text-primary")}
        >
          <Captions className="h-4 w-4" aria-hidden="true" />
        </Button>
        <CaptionsMenu
          open={menuOpen}
          onClose={() => setMenuOpen(false)}
          choice={captionChoice}
          onChoose={chooseCaptions}
          tracks={tracks}
          usingTs={usingTs}
          canUseHls={!!stream?.hls_url}
          onUseHls={() => switchForm(true)}
          canUseTs={preferHls && !!stream?.ts_url}
          onUseTs={() => switchForm(false)}
          liveState={live.state}
          liveLanguage={liveLanguage}
          onLiveLanguage={changeLiveLanguage}
          onStyle={() => {
            setMenuOpen(false);
            setStyleOpen(true);
          }}
        />
        <Button
          size="sm"
          variant="ghost"
          onClick={toggleFullscreen}
          title={text(fullscreen ? "player.exitFullscreen" : "player.fullscreen")}
          aria-label={text(fullscreen ? "player.exitFullscreen" : "player.fullscreen")}
        >
          {fullscreen ? (
            <Minimize className="h-4 w-4" aria-hidden="true" />
          ) : (
            <Maximize className="h-4 w-4" aria-hidden="true" />
          )}
        </Button>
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
      <SubtitleAppearancePanel open={styleOpen} onClose={() => setStyleOpen(false)} />
    </section>
  );
}

/**
 * The bar a zap shows over the full-screen picture: logo, number and name,
 * the programme on now with its progress, and what comes next.
 */
function InfoBar({ channel }: { channel: IptvChannel }) {
  const text = useLiveTvText();
  const nowMs = useNow(15_000);
  const { now, next } = currentProgrammes(channel, nowMs);
  const progress = now ? programmeProgress(now, nowMs) : 0;
  return (
    <div className="pointer-events-none absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/95 via-black/80 to-transparent px-8 pt-16 pb-8 text-white">
      <div className="flex items-center gap-5">
        <div className="flex h-16 w-24 shrink-0 items-center justify-center rounded-lg bg-white/10 p-2">
          {channel.logo_url ? (
            <img src={channel.logo_url} alt="" className="max-h-full max-w-full object-contain" />
          ) : null}
        </div>
        <div className="min-w-0 flex-1 space-y-1.5">
          <div className="flex items-baseline gap-3">
            {channel.number ? (
              <span className="text-2xl font-bold text-white/70 tabular-nums">
                {channel.number}
              </span>
            ) : null}
            <span className="truncate text-2xl font-semibold">{channel.name}</span>
            <span className="rounded bg-red-600 px-1.5 py-0.5 text-[11px] font-bold tracking-wide uppercase">
              Live
            </span>
          </div>
          {now ? (
            <>
              <p className="truncate text-base">
                <span className="text-white/60 tabular-nums">
                  {formatTime(now.start)}–{formatTime(now.end)}
                </span>{" "}
                {now.title}
              </p>
              <div className="h-1 w-full max-w-xl overflow-hidden rounded-full bg-white/20">
                <div className="h-full bg-red-500" style={{ width: `${progress * 100}%` }} />
              </div>
            </>
          ) : (
            <p className="text-sm text-white/60">{text("guide.noInfo")}</p>
          )}
          {next ? (
            <p className="truncate text-sm text-white/60">
              {text("guide.next")} <span className="tabular-nums">{formatTime(next.start)}</span>{" "}
              {next.title}
            </p>
          ) : null}
        </div>
      </div>
    </div>
  );
}

const ZOOM_MS = 320;

/** Animates [element] from the box [from] to where it is now (FLIP). */
function zoomFrom(element: HTMLElement, from: DOMRect | null) {
  if (!from || from.width === 0 || from.height === 0) return;
  if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
  const to = element.getBoundingClientRect();
  if (to.width === 0 || to.height === 0) return;
  const sx = from.width / to.width;
  const sy = from.height / to.height;
  const dx = from.left - to.left;
  const dy = from.top - to.top;
  element.animate(
    [
      { transformOrigin: "top left", transform: `translate(${dx}px, ${dy}px) scale(${sx}, ${sy})` },
      { transformOrigin: "top left", transform: "none" },
    ],
    { duration: ZOOM_MS, easing: "cubic-bezier(0.2, 0.8, 0.2, 1)" },
  );
}
