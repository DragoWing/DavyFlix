import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useReportWatching } from "@/davyflix/presence/presenceStore";
import Hls from "hls.js";
import { Captions, ExternalLink, Loader2, Maximize, Minimize, RotateCcw, X } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { useSubtitleAppearanceSetting } from "@/hooks/queries/subtitleAppearance";
import { useAppLanguage } from "@/i18n";
import { copyTextToClipboard } from "@/lib/clipboard";
import { cn } from "@/lib/utils";
import {
  buildClientCapabilitiesV3,
  buildClientPlaybackContextV3,
} from "@/player/client-context-v3";
import { SubtitleAppearancePanel } from "@/player/components/SubtitleAppearancePanel";
import { useCodecDetection } from "@/player/hooks/useCodecDetection";
import { useSubtitleTracks } from "@/player/hooks/useSubtitleTracks";
import type { PlayerSubtitleInfo } from "@/player/types";

import type { IptvChannel, IptvProgramme, IptvStream } from "./api";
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
import { absolute, LIVE_EDGE_SECONDS, playIptvChannel } from "./iptvChannel";
import { playLibraryChannel, type LibraryTuning } from "./libraryChannel";
import { LiveTvShiftBar } from "./LiveTvShiftBar";
import { useLiveTvText } from "./messages";
import { livePlayerConfig } from "./playerConfig";
import {
  currentProgrammes,
  formatTime,
  programmeProgress,
  SHIFT_STEP_SECONDS,
  useNow,
} from "./time";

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

/** Playback this long counts as watched (zapping past a channel does not). */
const WATCHED_MS = 8_000;
/** How long the info bar stays up after a zap in full screen. */
const INFO_BAR_MS = 4_000;

/** Closer to a library channel's own time than this counts as live. */
const LIBRARY_LIVE_EDGE_SECONDS = 45;

const PREFER_HLS_STORAGE_KEY = "davyflix.livetv.preferHls";

function readPreferHls(): boolean {
  try {
    return window.localStorage.getItem(PREFER_HLS_STORAGE_KEY) === "1";
  } catch {
    return false;
  }
}

/** Subtitles of a library channel: the profile's own choice until the viewer picks one. */
const LIBRARY_CAPTIONS_STORAGE_KEY = "davyflix.livetv.libraryCaptions";
const NO_SUBTITLES: PlayerSubtitleInfo[] = [];

function readLibraryCaptions(): string {
  try {
    return window.localStorage.getItem(LIBRARY_CAPTIONS_STORAGE_KEY) ?? "auto";
  } catch {
    return "auto";
  }
}

function subtitleKey(track: PlayerSubtitleInfo): string {
  return `${track.language}|${track.label}|${track.index}`;
}

/**
 * The track of this title that fits the kept choice: the same one, else one
 * in the same language, since every programme has its own list.
 */
function pickLibrarySubtitle(tuning: LibraryTuning | null, choice: string): number | null {
  if (!tuning || choice === "off") return null;
  if (choice === "auto") {
    const own = tuning.subtitles.find((t) => t.index === tuning.selectedSubtitle);
    return own?.index ?? null;
  }
  const exact = tuning.subtitles.find((t) => subtitleKey(t) === choice);
  if (exact) return exact.index;
  const language = choice.split("|")[0];
  const same = tuning.subtitles.filter((t) => language && t.language === language);
  return (same.find((t) => !t.forced) ?? same[0])?.index ?? null;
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
 *
 * Rewinding: the server keeps the last half hour of a channel it is playing
 * as MPEG-TS. Going back, or resuming after a pause, plays that buffer
 * (timeshift_url) through hls.js; "Live" returns to the stream itself.
 *
 * A DavyFlix Live (library) channel plays through libraryChannel.ts instead:
 * an ordinary playback session of the running programme's file.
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
  const isLibrary = channel.kind === "library";
  const [clock, setClock] = useState({ behind: 0, max: 0 });
  const [shifted, setShifted] = useState(false);
  const [waiting, setWaiting] = useState<IptvProgramme | "soon" | null>(null);
  const [tuning, setTuning] = useState<LibraryTuning | null>(null);
  const [libraryCaptions, setLibraryCaptions] = useState(readLibraryCaptions);
  const [mediaGeneration, setMediaGeneration] = useState(0);
  /** Seconds behind live the next (re)start should begin at. */
  const behindRef = useRef(0);
  const goToRef = useRef<((behind: number) => void) | null>(null);
  const probe = useCodecDetection();
  const clientCapabilities = useMemo(() => buildClientCapabilitiesV3(probe), [probe]);
  const clientPlaybackContext = useMemo(() => buildClientPlaybackContextV3(probe), [probe]);
  // DavyFlix: Admin shows "Kijkt nu live: <zender>" while a channel plays.
  useReportWatching({ title: channel.name, live: true });
  const playKey = `${channel.id}:${attempt}:${preferHls ? "hls" : "ts"}`;
  const tracks = useCaptionTracks(videoRef, playKey);
  const cueText = useActiveCueText(videoRef, captionChoice, tracks);
  const live = useLiveCaptions(videoRef, captionChoice.kind === "live", liveLanguage, playKey);
  const librarySubtitle =
    isLibrary && captionChoice.kind !== "live"
      ? pickLibrarySubtitle(tuning, libraryCaptions)
      : null;
  const durationRef = useRef(0);
  const startPositionRef = useRef(0);
  const libraryCues = useSubtitleTracks(
    videoRef,
    isLibrary ? (tuning?.subtitles ?? NO_SUBTITLES) : NO_SUBTITLES,
    librarySubtitle,
    tuning?.timelineOffset ?? 0,
    0,
    durationRef,
    startPositionRef,
    null,
    null,
    mediaGeneration,
  );

  // The player stays mounted while zapping, so full screen survives a channel
  // change; each channel starts with a full reconnect budget.
  const [infoBar, setInfoBar] = useState(1);
  const [tunedChannel, setTunedChannel] = useState(channel.id);
  if (tunedChannel !== channel.id) {
    setTunedChannel(channel.id);
    setStatus("loading");
    setStream(null);
    setTuning(null);
    setWaiting(null);
    setShifted(false);
    setClock({ behind: 0, max: 0 });
    setInfoBar((n) => n + 1);
  }
  useEffect(() => {
    reconnects.current = 0;
    behindRef.current = 0;
  }, [channel.id]);

  const watchedRef = useRef(onWatched);
  const textRef = useRef(text);
  useEffect(() => {
    textRef.current = text;
  }, [text]);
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
    if (infoBar === 0) return;
    const id = window.setTimeout(() => setInfoBar(0), INFO_BAR_MS);
    return () => window.clearTimeout(id);
  }, [infoBar]);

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

  // DavyFlix Live channels: an ordinary playback session per programme.
  const libraryReady = isLibrary && probe.settled;
  useEffect(() => {
    const video = videoRef.current;
    if (!video || !libraryReady) return;
    const onMetadata = () => setMediaGeneration((n) => n + 1);
    video.addEventListener("loadedmetadata", onMetadata);
    const player = playLibraryChannel({
      video,
      channelId: channel.id,
      config: livePlayerConfig,
      clientCapabilities,
      clientPlaybackContext,
      startBehind: behindRef.current,
      callbacks: {
        onStatus: (next) => {
          if (next === "playing") setWaiting(null);
          setStatus(next);
        },
        onTuned: (next) => {
          startPositionRef.current = next?.startPosition ?? 0;
          setTuning(next);
        },
        onWaiting: setWaiting,
        onClock: (behind, max) => {
          behindRef.current = behind < LIBRARY_LIVE_EDGE_SECONDS ? 0 : behind;
          setClock({ behind, max });
        },
      },
    });
    goToRef.current = player.goTo;
    return () => {
      video.removeEventListener("loadedmetadata", onMetadata);
      goToRef.current = null;
      player.destroy();
    };
  }, [channel.id, attempt, libraryReady, clientCapabilities, clientPlaybackContext]);

  useEffect(() => {
    const video = videoRef.current;
    if (!video || isLibrary) return;
    return playIptvChannel({
      video,
      channelId: channel.id,
      preferHls,
      reconnects,
      behindRef,
      goToRef,
      setStatus,
      setStream,
      setUsingTs,
      setShifted,
      setClock,
      retune: () => setAttempt((n) => n + 1),
      shiftUnavailable: () => textRef.current("shift.unavailable"),
    });
  }, [channel.id, isLibrary, attempt, preferHls]);

  useEffect(() => {
    const onChange = () => {
      const section = sectionRef.current;
      const isFull = document.fullscreenElement === section;
      setFullscreen(isFull);
      if (!section) return;
      // The button that opened full screen may sit outside the player; the
      // zap keys only reach a focused player.
      if (isFull && !section.contains(document.activeElement)) {
        section.focus({ preventScroll: true });
      }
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

  const chooseLibraryCaptions = useCallback(
    (next: CaptionChoice) => {
      if (next.kind === "live") {
        chooseCaptions(next);
        return;
      }
      const stored = next.kind === "track" ? next.key : "off";
      setLibraryCaptions(stored);
      try {
        window.localStorage.setItem(LIBRARY_CAPTIONS_STORAGE_KEY, stored);
      } catch {
        // Applies to this session only.
      }
      // Live Captions give way to a real subtitle; the IPTV choice stays.
      setCaptionChoice((c) => (c.kind === "live" ? { kind: "off" } : c));
      setMenuOpen(false);
    },
    [chooseCaptions],
  );
  const libraryTracks = useMemo(
    () => (tuning?.subtitles ?? []).map((t) => ({ key: subtitleKey(t), label: t.label })),
    [tuning],
  );
  const libraryTrack = tuning?.subtitles.find((t) => t.index === librarySubtitle);
  const shownChoice: CaptionChoice =
    !isLibrary || captionChoice.kind === "live"
      ? captionChoice
      : libraryTrack
        ? { kind: "track", key: subtitleKey(libraryTrack) }
        : { kind: "off" };

  const captionText =
    captionChoice.kind === "live"
      ? live.text
      : isLibrary
        ? libraryCues.map((cue) => cue.text).join("\n")
        : captionChoice.kind === "track"
          ? cueText
          : "";

  const canShift =
    isLibrary || (!!stream?.timeshift_url && Hls.isSupported() && (usingTs || shifted));
  const isLive = isLibrary
    ? clock.behind < LIBRARY_LIVE_EDGE_SECONDS
    : !shifted && clock.behind < LIVE_EDGE_SECONDS;
  const goTo = useCallback((behind: number) => goToRef.current?.(behind), []);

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
    if (canShift && (e.key === "ArrowLeft" || e.key === "MediaRewind")) {
      e.preventDefault();
      goTo(Math.min(clock.behind + SHIFT_STEP_SECONDS, clock.max));
      return;
    }
    if (canShift && (e.key === "ArrowRight" || e.key === "MediaFastForward")) {
      e.preventDefault();
      goTo(Math.max(0, clock.behind - SHIFT_STEP_SECONDS));
      return;
    }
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
      setInfoBar((n) => n + 1);
    }
  };

  return (
    <section
      ref={sectionRef}
      aria-label={channel.name}
      tabIndex={-1}
      onKeyDown={onKeyDown}
      className={cn(
        "surface-panel overflow-hidden border shadow-lg outline-none",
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
          // A library channel is a file: the browser's bar would let the viewer
          // run ahead of the channel, so it gets the bar below instead.
          controls={!isLibrary}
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
        {waiting ? (
          <div className="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/80 p-4 text-center text-sm text-white/90">
            {waiting === "soon"
              ? text("player.waiting")
              : text("player.nextAt", { time: formatTime(waiting.start), title: waiting.title })}
          </div>
        ) : status === "loading" || status === "reconnecting" ? (
          <div className="pointer-events-none absolute inset-0 flex items-center justify-center gap-2 text-sm text-white/90">
            <Loader2 className="h-5 w-5 animate-spin" aria-hidden="true" />
            {text(status === "loading" ? "player.loading" : "player.reconnecting")}
          </div>
        ) : null}
        {fullscreen && infoBar > 0 ? <InfoBar channel={channel} /> : null}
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
      {canShift ? (
        <LiveTvShiftBar
          videoRef={videoRef}
          behind={clock.behind}
          max={clock.max}
          live={isLive}
          onGoTo={goTo}
          onFromStart={isLibrary ? () => goTo(clock.max) : undefined}
          volume={isLibrary}
        />
      ) : null}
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
          className={cn(shownChoice.kind !== "off" && "text-primary")}
        >
          <Captions className="h-4 w-4" aria-hidden="true" />
        </Button>
        <CaptionsMenu
          open={menuOpen}
          onClose={() => setMenuOpen(false)}
          choice={shownChoice}
          onChoose={isLibrary ? chooseLibraryCaptions : chooseCaptions}
          tracks={isLibrary ? libraryTracks : tracks}
          usingTs={!isLibrary && usingTs}
          canUseHls={!isLibrary && !!stream?.hls_url}
          onUseHls={() => switchForm(true)}
          canUseTs={!isLibrary && preferHls && !!stream?.ts_url}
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
        {isLibrary ? null : (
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
        )}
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
