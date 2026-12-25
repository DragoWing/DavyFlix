import { v2, V2ProblemError } from "@/api/v2/request";
import { randomUUID } from "@/lib/uuid";
import { storage } from "@/utils/storage";

import { localPlayer, offerRemoteStart, onLocalPlayer, onRemoteStartFailed } from "./localPlayer";
import {
  correctDrift,
  livePosition,
  playsTogether,
  REMOTE_FEATURES,
  type RemoteCommand,
  type RemoteOperation,
  type RemoteOperationRequest,
  type RemoteResponse,
  type RemoteSnapshot,
} from "./protocol";

/**
 * DavyFlix Control in the browser: one long poll per browser tells the server
 * this tab is here and what it plays, and brings back what the profile's other
 * screens do plus the commands meant for this one.
 */
const OPEN_COMMAND_MS = 500;
const WAIT_MS = 15_000;
const LOCK = "davyflix-control";
const SETTLE_MS = 250;
const LOADING_REPORT_MS = 500;
const FOLLOW_MS = 1_000;
/** A leader that just moved is only followed once it has played on for a bit. */
const LEADER_SETTLE_MS = 1_000;

export type Consent = "always" | "never";

export interface ControlState {
  /** The server has DavyFlix Control and this profile may use it. */
  available: boolean;
  snapshot: RemoteSnapshot | null;
  /** Add to Date.now() for the server's clock. */
  offsetMs: number;
  /** Another screen wants to play here and the viewer has to agree. */
  request: RemoteCommand | null;
}

interface Host {
  /** Opens the player for this title; the session takes the rest itself. */
  open: (command: RemoteCommand) => void;
  close: () => void;
}

const EMPTY: ControlState = { available: false, snapshot: null, offsetMs: 0, request: null };

function consentKey(device: string): string {
  return `davyflix-control:${storage.get(storage.KEYS.PROFILE_ID) ?? ""}:${device}`;
}

export function rememberedConsent(device: string | undefined): Consent | null {
  if (!device) return null;
  try {
    const value = localStorage.getItem(consentKey(device));
    return value === "always" || value === "never" ? value : null;
  } catch {
    return null;
  }
}

export function rememberConsent(device: string | undefined, choice: Consent) {
  if (!device) return;
  try {
    localStorage.setItem(consentKey(device), choice);
  } catch {
    // Private windows may refuse; the question then simply returns.
  }
}

const sleep = (ms: number, signal?: AbortSignal) =>
  new Promise<void>((resolve) => {
    if (signal?.aborted) return resolve();
    const done = () => {
      clearTimeout(timer);
      signal?.removeEventListener("abort", done);
      resolve();
    };
    // A browser wraps a large negative delay around to days.
    const timer = setTimeout(done, Math.max(0, ms));
    signal?.addEventListener("abort", done);
  });

class ControlClient {
  private state = EMPTY;
  /** A player call that carries out a command, not something the viewer did. */
  private obeying = false;
  private readonly listeners = new Set<() => void>();
  private running: AbortController | null = null;
  private wake: AbortController | null = null;
  private host: Host | null = null;
  private deviceName = "Browser";
  private channel: BroadcastChannel | null = null;
  private readonly handled = new Set<string>();
  /** Offers this tab itself asked for need no question. */
  private readonly pulls = new Set<string>();
  private answer: ((ready: boolean) => void) | null = null;
  private failedStarts = new Set<string>();
  private started: RemoteCommand | null = null;
  /** The session another tab took the poll from; it must not take it back. */
  private yielded: string | null = null;
  private leaderAnchor = { id: "", at: 0, position: 0, since: 0 };

  readonly subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };
  readonly get = () => this.state;

  private set(next: Partial<ControlState>) {
    this.state = { ...this.state, ...next };
    for (const listener of this.listeners) listener();
  }

  now(): number {
    return Date.now() + this.state.offsetMs;
  }

  /** Runs for one signed-in profile until the returned function is called. */
  start(host: Host, deviceName: string): () => void {
    this.running?.abort();
    const running = new AbortController();
    this.running = running;
    this.host = host;
    this.deviceName = deviceName;
    this.handled.clear();
    this.set(EMPTY);
    const poke = () => this.poke();
    const offPlayer = onLocalPlayer(poke);
    onRemoteStartFailed((attempt) => this.failedStarts.add(attempt));
    document.addEventListener("visibilitychange", poke);
    window.addEventListener("online", poke);
    if (typeof BroadcastChannel !== "undefined") {
      // Other tabs of this browser share the login, so they share the poll.
      this.channel = new BroadcastChannel(LOCK);
      this.channel.onmessage = (event: MessageEvent<Partial<ControlState> & { who?: string }>) => {
        if (event.data.who === storage.get(storage.KEYS.PROFILE_ID) && event.data.snapshot)
          this.adopt(event.data.snapshot, event.data.offsetMs ?? 0);
      };
    }
    const loading = window.setInterval(() => {
      if (localPlayer()?.loading()) this.poke();
    }, LOADING_REPORT_MS);
    const following = window.setInterval(() => this.follow(), FOLLOW_MS);
    void this.run(running.signal);
    return () => {
      running.abort();
      this.wake?.abort();
      offPlayer();
      onRemoteStartFailed(null);
      document.removeEventListener("visibilitychange", poke);
      window.removeEventListener("online", poke);
      window.clearInterval(loading);
      window.clearInterval(following);
      this.channel?.close();
      this.channel = null;
      this.answer?.(false);
      if (this.running === running) this.set(EMPTY);
    };
  }

  /** Reports now instead of when the current wait ends. */
  poke() {
    this.wake?.abort();
  }

  private wanted(): boolean {
    return document.visibilityState === "visible" || localPlayer() !== null;
  }

  private async run(signal: AbortSignal) {
    while (!signal.aborted) {
      if (!(await this.supported(signal))) {
        await sleep(60_000, signal);
        continue;
      }
      this.set({ available: true });
      await this.poll(signal);
    }
  }

  private async supported(signal: AbortSignal): Promise<boolean> {
    try {
      const { features } = await v2("GET /api/v2/playback/capabilities", { signal });
      return REMOTE_FEATURES.every((feature) => features.includes(feature));
    } catch {
      return false;
    }
  }

  /** Polls while this tab matters, holding the browser's one place for it. */
  private async poll(signal: AbortSignal) {
    while (!signal.aborted) {
      if (!this.wanted()) {
        await this.idle(signal, 5 * 60_000);
        continue;
      }
      const locks = (navigator as Navigator & { locks?: LockManager }).locks;
      if (!locks) {
        if (!(await this.session(signal))) return;
        continue;
      }
      // The tab that plays goes first: only it can report its own player.
      const session = localPlayer()?.sessionId ?? null;
      const playing = session !== null && session !== this.yielded;
      let supported = true;
      const turn = new AbortController();
      const end = () => turn.abort();
      signal.addEventListener("abort", end);
      try {
        await locks.request(
          LOCK,
          playing ? { steal: true } : { ifAvailable: true },
          async (lock) => {
            if (!lock) {
              await this.idle(signal, 3_000);
              return;
            }
            supported = await this.session(turn.signal);
          },
        );
      } catch {
        // Another tab began to play and took over.
        end();
        this.yielded = localPlayer()?.sessionId ?? null;
        await sleep(SETTLE_MS, signal);
      } finally {
        signal.removeEventListener("abort", end);
      }
      if (!supported) return;
    }
  }

  private async idle(signal: AbortSignal, ms: number) {
    const wake = new AbortController();
    this.wake = wake;
    const stop = () => wake.abort();
    signal.addEventListener("abort", stop);
    await sleep(ms, wake.signal);
    signal.removeEventListener("abort", stop);
  }

  /** Reports and waits in a loop. False when the server no longer offers it. */
  private async session(signal: AbortSignal): Promise<boolean> {
    let fresh = true;
    let failures = 0;
    while (!signal.aborted && this.wanted()) {
      const wake = new AbortController();
      this.wake = wake;
      const stop = () => wake.abort();
      signal.addEventListener("abort", stop);
      const sent = Date.now();
      try {
        const speed = localPlayer()?.controls.speed ?? 1;
        const snapshot = await v2("POST /api/v2/playback/remote/sync", {
          body: {
            name: this.deviceName,
            platform: "web",
            revision: this.state.snapshot?.revision ?? 0,
            wait_ms: fresh ? 0 : speed === 1 ? WAIT_MS : WAIT_MS / 5,
            ...this.report(),
          },
          signal: wake.signal,
          timeoutMs: false,
        });
        failures = 0;
        // Only an answer without a wait tells the clock.
        const offset = fresh
          ? snapshot.server_ms - (sent + Date.now()) / 2
          : Math.max(this.state.offsetMs, snapshot.server_ms - Date.now());
        fresh = false;
        this.receive(snapshot, offset);
        // The server answers at once for as long as a command is open here.
        if (snapshot.commands.length > 0) await sleep(OPEN_COMMAND_MS, wake.signal);
      } catch (error) {
        if (signal.aborted) return true;
        if (wake.signal.aborted) {
          await sleep(SETTLE_MS, signal);
          fresh = true;
          continue;
        }
        if (error instanceof V2ProblemError && [403, 404].includes(error.status)) {
          this.set({ available: false, snapshot: null });
          return false;
        }
        await sleep(Math.min(30_000, 1_000 * 2 ** failures++), signal);
        fresh = true;
      } finally {
        signal.removeEventListener("abort", stop);
      }
    }
    return true;
  }

  private report() {
    const player = localPlayer();
    if (!player) return {};
    return {
      session_id: player.sessionId,
      content_id: player.contentId,
      paused: player.paused(),
      position: Math.max(0, player.position()),
      sampled_at_ms: Math.round(this.now()),
      ...(player.audioTrackId ? { audio_track_id: player.audioTrackId } : {}),
      ...(player.subtitleTrackId && !player.subtitlesOff
        ? { subtitle_track_id: player.subtitleTrackId }
        : {}),
      ...(player.subtitlesOff ? { subtitles_off: true } : {}),
      controls: player.controls,
    };
  }

  private adopt(snapshot: RemoteSnapshot, offsetMs: number) {
    const known = this.state.snapshot;
    if (known && known.self_id === snapshot.self_id && known.revision > snapshot.revision) return;
    this.set({ available: true, snapshot, offsetMs });
  }

  private receive(snapshot: RemoteSnapshot, offsetMs = this.state.offsetMs) {
    this.adopt(snapshot, offsetMs);
    this.channel?.postMessage({
      who: storage.get(storage.KEYS.PROFILE_ID),
      snapshot: { ...snapshot, commands: [] },
      offsetMs,
    });
    const waiting = new Set(snapshot.commands.map((command) => command.id));
    if (this.state.request && !waiting.has(this.state.request.id)) this.answer?.(false);
    for (const command of snapshot.commands) {
      if (this.handled.has(command.id)) continue;
      this.handled.add(command.id);
      void this.carryOut(command);
    }
  }

  // ── Asking other screens ──────────────────────────────────────────────

  async operate(request: Omit<RemoteOperationRequest, "id">): Promise<RemoteOperation | undefined> {
    const id = randomUUID();
    const self = this.state.snapshot?.self_id;
    if (self && request.target_ids?.includes(self)) this.pulls.add(id);
    const snapshot = await v2("POST /api/v2/playback/remote/operations", {
      body: { ...request, id },
    });
    this.receive(snapshot);
    this.poke();
    return snapshot.operations.find((operation) => operation.id === id);
  }

  /** The operation once it has completed or failed. */
  async settled(id: string, timeoutMs = 120_000): Promise<RemoteOperation | undefined> {
    const find = () => this.state.snapshot?.operations.find((operation) => operation.id === id);
    const deadline = Date.now() + timeoutMs;
    for (;;) {
      const operation = find();
      if (!operation || operation.status !== "pending" || Date.now() > deadline) return operation;
      await new Promise<void>((resolve) => {
        const off = this.subscribe(() => {
          clearTimeout(timer);
          off();
          resolve();
        });
        const timer = setTimeout(() => {
          off();
          resolve();
        }, 5_000);
      });
    }
  }

  // ── Carrying out what others ask ──────────────────────────────────────

  private async respond(command: RemoteCommand, answer: Omit<RemoteResponse, "command_id">) {
    while (this.now() < command.expires_at_ms + 5_000) {
      try {
        const body = { command_id: command.id, ...answer };
        this.receive(await v2("POST /api/v2/playback/remote/responses", { body }));
        return;
      } catch (error) {
        // The server has settled this command without us.
        if (error instanceof V2ProblemError && error.status < 500 && error.status !== 409) return;
        await sleep(1_000);
      }
    }
  }

  private playerSample() {
    const player = localPlayer();
    if (!player) return {};
    return {
      session_id: player.sessionId,
      position: Math.max(0, player.position()),
      sampled_at_ms: Math.round(this.now()),
    };
  }

  private async carryOut(command: RemoteCommand) {
    const player = localPlayer();
    switch (command.action) {
      case "offer":
        return this.respond(command, { result: await this.mayPlay(command) });
      case "yield":
      case "stop":
        if (player && (!command.session_id || player.sessionId === command.session_id)) {
          await sleep((command.execute_at_ms ?? 0) - this.now());
          try {
            await player.stop();
          } catch {
            return this.respond(command, { result: "failed" });
          }
        }
        return this.respond(command, { result: "ended" });
      case "start":
      case "restore":
        return this.startHere(command);
      case "play":
      case "pause":
      case "seek": {
        if (!player || player.sessionId !== command.session_id)
          return this.respond(command, { result: "failed" });
        await sleep((command.execute_at_ms ?? 0) - this.now());
        player.nudge(null);
        if (command.action === "seek" || Math.abs(player.position() - command.position) > 2)
          player.seek(command.position);
        this.obeying = true;
        try {
          if (command.paused) player.pause();
          else player.play();
        } finally {
          this.obeying = false;
        }
        return this.respond(command, { result: "applied", ...this.playerSample() });
      }
      case "tune":
        if (!player || player.sessionId !== command.session_id || !command.tuning)
          return this.respond(command, { result: "failed" });
        player.tune(command.tuning);
        return this.respond(command, { result: "applied" });
    }
  }

  private async mayPlay(command: RemoteCommand): Promise<"ready" | "declined" | "failed"> {
    if (localPlayer() || !this.host) return "failed";
    if (this.pulls.has(command.operation_id)) return "ready";
    const remembered = rememberedConsent(command.requested_by);
    if (remembered) return remembered === "always" ? "ready" : "declined";
    const answered = new Promise<boolean | null>((resolve) => {
      const timer = setTimeout(() => resolve(null), command.expires_at_ms - this.now() - 500);
      this.answer = (ready) => {
        clearTimeout(timer);
        resolve(ready);
      };
      this.set({ request: command });
    });
    const answer = await answered;
    this.answer = null;
    this.set({ request: null });
    return answer === null ? "failed" : answer ? "ready" : "declined";
  }

  /** The viewer's answer to the question on screen. */
  answerRequest(ready: boolean, remember: boolean) {
    const request = this.state.request;
    if (request && remember) rememberConsent(request.requested_by, ready ? "always" : "never");
    this.answer?.(ready);
  }

  /** The request this playback attempt came from, if another screen sent it. */
  startedFrom(attemptId: string): RemoteCommand | null {
    return this.started?.playback_attempt_id === attemptId ? this.started : null;
  }

  private async startHere(command: RemoteCommand) {
    const attempt = command.playback_attempt_id;
    const file = Number(command.file_id);
    if (!this.host || !attempt || !command.content_id || !Number.isSafeInteger(file))
      return this.respond(command, { result: "failed" });
    offerRemoteStart(command);
    this.started = command;
    this.host.open(command);
    let left = false;
    while (this.now() < command.expires_at_ms - 1_000 && !this.failedStarts.has(attempt)) {
      const player = localPlayer();
      if (player?.attemptId === attempt && player.presented()) {
        return this.respond(command, { result: "started", ...this.playerSample() });
      }
      // The viewer or the server changed their mind while it was loading.
      const snapshot = this.state.snapshot;
      if (snapshot && !snapshot.commands.some((other) => other.id === command.id)) {
        left = true;
        break;
      }
      await sleep(100);
    }
    offerRemoteStart(null);
    this.failedStarts.delete(attempt);
    const player = localPlayer();
    if (player?.attemptId === attempt) await player.stop().catch(() => {});
    else if (!player) this.host.close();
    if (!left) await this.respond(command, { result: "failed" });
  }

  // ── Playing along with a group ────────────────────────────────────────

  /**
   * The viewer paused, resumed or moved this player. In a group that goes to
   * every screen, this one included, to happen at one moment. False when this
   * player is on its own and simply does it.
   */
  askGroup(action: "play" | "pause" | "seek", position: number | undefined, alone: () => void) {
    const player = localPlayer();
    const snapshot = this.state.snapshot;
    const self = snapshot?.devices.find((device) => device.id === snapshot.self_id);
    if (this.obeying || !player || !snapshot || !self?.group_id) return false;
    if (self.session_id !== player.sessionId || playsTogether(snapshot.devices, self).length < 2)
      return false;
    void this.operate({
      action,
      source_id: self.id,
      session_id: player.sessionId,
      ...(position === undefined ? {} : { position }),
    }).catch(alone);
    return true;
  }

  private follow() {
    const player = localPlayer();
    const snapshot = this.state.snapshot;
    if (!player || !snapshot) return;
    const self = snapshot.devices.find((device) => device.id === snapshot.self_id);
    const leader =
      self?.group_id && !self.leader
        ? snapshot.devices.find((device) => device.leader && device.group_id === self.group_id)
        : undefined;
    // Versions of a title can have different timelines.
    const together =
      leader && self?.file_id === leader.file_id && self?.content_id === leader.content_id;
    if (!together || player.paused() || leader.paused || player.loading()) {
      player.nudge(null);
      return;
    }
    const now = this.now();
    const target = livePosition(leader, snapshot.server_ms, now);
    const anchor = this.leaderAnchor;
    const moved =
      anchor.id !== leader.id ||
      Math.abs(target - anchor.position - (now - anchor.at) / 1000) > 0.2;
    this.leaderAnchor = {
      id: leader.id,
      at: now,
      position: target,
      since: moved ? now : anchor.since,
    };
    if (now - this.leaderAnchor.since < LEADER_SETTLE_MS) return;
    const drift = correctDrift(target - player.position());
    if (drift.kind === "seek") player.seek(target + 0.3);
    player.nudge(drift.kind === "rate" ? drift.rate : null);
  }
}

export const controlClient = new ControlClient();

export const askGroup = controlClient.askGroup.bind(controlClient);
