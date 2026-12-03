// DavyFlix: one-click Dutch AI subtitles. Picks the fastest route the server
// can run: select an existing Dutch track, translate a text subtitle (English
// first) with the text model, or transcribe the audio with Whisper and
// translate it. Upstream only offers the AI dialog; this file is fork-only.
import type { PlayerAudioTrack, PlayerSubtitleInfo } from "../types";
import type { PlayerConfig } from "../context/PlayerConfigContext";
import { playerV2 } from "../player-v2";
import { subtitleLanguageCode } from "../utils/davyflixPreferredSubtitle";
import { buildSubtitleTranslateRequest, isTranslatableSource } from "./subtitleTranslateRequest";

export const DUTCH = "nl";
export const AI_DUTCH_LABEL = "AI-ondertiteling (Nederlands)";
export const AI_DUTCH_SYNC_LABEL = "AI Nederlands maken (synchroon)";
export const AI_DUTCH_SYNC_HINT =
  "Vervangt een niet-synchrone ondertitel door een vertaling van de ingebouwde track.";
export const AI_DUTCH_AUTO_STARTED =
  "Geen Nederlandse ondertitel gevonden. DavyFlix maakt er nu een met AI; hij verschijnt vanzelf.";
export const AI_DUTCH_STARTED = "Nederlandse ondertiteling wordt gemaakt. Hij verschijnt vanzelf.";
export const AI_DUTCH_SELECTED = "Nederlandse ondertiteling staat aan.";
export const AI_DUTCH_FAILED = "Nederlandse AI-ondertiteling kon niet starten.";

/** Server status of the AI subtitle features, with the reason each one is off. */
export interface AiSubtitleStatus {
  translateEnabled: boolean;
  transcribeEnabled: boolean;
  translateReason?: string;
  transcribeReason?: string;
}

/**
 * Reads the server's AI subtitle status. A failed probe fails open: the server
 * still refuses a job it cannot run, and that error is more useful to show
 * than a guess that the features are off.
 */
export async function fetchAiSubtitleStatus(playerConfig: PlayerConfig): Promise<AiSubtitleStatus> {
  try {
    const res = await playerV2(playerConfig, "GET /api/v2/subtitles/ai/status", {});
    return {
      translateEnabled: Boolean(res?.enabled),
      transcribeEnabled: Boolean(res?.transcribe_enabled),
      translateReason: res?.translate_reason,
      transcribeReason: res?.transcribe_reason,
    };
  } catch {
    return { translateEnabled: true, transcribeEnabled: true };
  }
}

const TRANSLATE_REASONS: Record<string, string> = {
  disabled:
    "Vertalen staat uit: zet Admin → AI Services → Features → Subtitle translation aan en sla op.",
  no_provider:
    "Vertalen kan niet: kies onder Admin → AI Services een tekstprovider (bijv. Google Gemini) en sla op.",
  no_model: "Vertalen kan niet: vul onder Admin → AI Services een tekstmodel in en sla op.",
  provider_error:
    "Vertalen kan niet: de instellingen van de tekstprovider zijn niet te lezen. Sla ze opnieuw op.",
};
const TRANSCRIBE_REASONS: Record<string, string> = {
  disabled:
    "Audio omzetten staat uit: zet Admin → AI Services → Features → Subtitle transcription aan en sla op.",
  no_provider:
    "Audio omzetten kan niet: kies onder Admin → AI Services een spraakprovider (Whisper) en sla op.",
  no_model:
    "Audio omzetten kan niet: vul onder Admin → AI Services een spraakmodel in (bijv. whisper-1) en sla op.",
  provider_error:
    "Audio omzetten kan niet: de instellingen van de spraakprovider zijn niet te lezen.",
};

/** Explains, per feature, why the server cannot make AI subtitles. */
export function aiSubtitlesOffReasons(status: Partial<AiSubtitleStatus>): string[] {
  const out: string[] = [];
  if (!status.translateEnabled && status.translateReason) {
    out.push(TRANSLATE_REASONS[status.translateReason] ?? status.translateReason);
  }
  if (!status.transcribeEnabled && status.transcribeReason) {
    out.push(TRANSCRIBE_REASONS[status.transcribeReason] ?? status.transcribeReason);
  }
  return out;
}

export type DutchAiPlan =
  | { kind: "existing"; index: number }
  | { kind: "translate"; sourceIndex: number }
  | { kind: "transcribe"; audioIndex: number }
  | { kind: "unavailable" };

interface PlanInput {
  tracks: PlayerSubtitleInfo[];
  audioTracks?: PlayerAudioTrack[];
  translateEnabled: boolean;
  transcribeEnabled: boolean;
  /**
   * Make a fresh synchronous track even when a Dutch one exists: the viewer
   * replaces an OpenSubtitles file that runs out of sync.
   */
  replaceExisting?: boolean;
}

/** Chooses how to get Dutch subtitles for the playing file. */
export function planDutchAiSubtitles({
  tracks,
  audioTracks,
  translateEnabled,
  transcribeEnabled,
  replaceExisting = false,
}: PlanInput): DutchAiPlan {
  const lang = (track: { language?: string | null }) => subtitleLanguageCode(track.language);
  if (!replaceExisting) {
    const dutch = tracks.find((track) => !track.live && !track.forced && lang(track) === DUTCH);
    if (dutch) return { kind: "existing", index: dutch.index };
  }

  if (translateEnabled) {
    // Forced tracks only cover foreign-language lines, so full tracks come
    // first; an embedded track is muxed with the video, so its translation
    // is in sync, while a sidecar or download may be timed for another release.
    const sources = tracks
      .filter((track) => isTranslatableSource(track) && lang(track) !== DUTCH)
      .sort(
        (a, b) =>
          Number(!!a.forced) - Number(!!b.forced) ||
          Number(a.source !== "embedded") - Number(b.source !== "embedded"),
      );
    const source =
      sources.find((track) => lang(track) === "en" && !track.forced) ??
      sources.find((track) => lang(track) !== "" && !track.forced) ??
      sources.find((track) => !track.forced);
    if (source) return { kind: "translate", sourceIndex: source.index };
  }

  if (transcribeEnabled) {
    const list = audioTracks ?? [];
    const english = list.findIndex((track) => lang(track) === "en");
    const preferred = list.findIndex((track) => track.default);
    return { kind: "transcribe", audioIndex: english >= 0 ? english : Math.max(preferred, 0) };
  }
  return { kind: "unavailable" };
}

interface StartInput {
  plan: Extract<DutchAiPlan, { kind: "translate" | "transcribe" }>;
  mediaFileId: number;
  playerConfig: PlayerConfig;
  tracks: PlayerSubtitleInfo[];
  audioTracks?: PlayerAudioTrack[];
  translateEnabled: boolean;
  sessionId?: string;
  startPosition: number;
}

/** Starts the job and returns its id plus a stored track when it already existed. */
export async function startDutchAiSubtitles(
  input: StartInput,
): Promise<{ jobId: string; resultSubtitleId?: string }> {
  const { plan } = input;
  const fromAudio = plan.kind === "transcribe";
  const body = buildSubtitleTranslateRequest({
    mode: fromAudio ? "audio" : "subtitles",
    mediaFileId: input.mediaFileId,
    sourceTracks: input.tracks.filter(isTranslatableSource),
    effectiveSourceIndex: plan.kind === "translate" ? plan.sourceIndex : null,
    audioTracks: input.audioTracks,
    audioIndex: plan.kind === "transcribe" ? plan.audioIndex : 0,
    targetLang: DUTCH,
    translateTranscript: input.translateEnabled,
    sessionId: input.sessionId,
    startPosition: input.startPosition,
  });
  const kind = body.kind ?? "translate";
  const res = await playerV2(input.playerConfig, "POST /api/v2/subtitles/ai/translate", {
    body: { ...body, media_file_id: String(input.mediaFileId), kind },
  });
  if (
    !res ||
    !/^[1-9][0-9]*$/.test(res.job.id) ||
    res.job.media_file_id !== String(input.mediaFileId)
  ) {
    throw new Error(AI_DUTCH_FAILED);
  }
  const resultSubtitleId =
    res.job.status === "completed" ? (res.job.result_subtitle_id ?? undefined) : undefined;
  return { jobId: res.job.id, resultSubtitleId };
}

interface AutoInput {
  mediaFileId: number;
  playerConfig: PlayerConfig;
  tracks: PlayerSubtitleInfo[];
  audioTracks?: PlayerAudioTrack[];
  sessionId?: string;
  startPosition: number;
}

/**
 * The automatic safety net when no Dutch subtitle could be found: translate a
 * text subtitle (embedded first, so it is in sync) or, without one, transcribe
 * and translate the audio. Returns null when the file already has Dutch or the
 * server can't make AI subtitles.
 */
export async function startAutoDutchAiSubtitles(
  input: AutoInput,
): Promise<{ jobId: string; resultSubtitleId?: string } | null> {
  const status = await fetchAiSubtitleStatus(input.playerConfig);
  const plan = planDutchAiSubtitles({
    tracks: input.tracks,
    audioTracks: input.audioTracks,
    ...status,
  });
  if (plan.kind !== "translate" && plan.kind !== "transcribe") return null;
  return startDutchAiSubtitles({ ...input, plan, translateEnabled: status.translateEnabled });
}
