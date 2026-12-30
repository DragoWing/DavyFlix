import { act, renderHook } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { PlayerConfigProvider, type PlayerConfig } from "../context/PlayerConfigContext";
import { PlayerFetchError } from "../player-fetch";

const mocks = vi.hoisted(() => ({ send: vi.fn() }));

vi.mock("../session-mutations", () => ({
  sendSessionProgress: (...args: unknown[]) => mocks.send(...args),
  observeSessionProgress: () => () => {},
  captureSessionProgress: () => {},
}));

import { useWatchProgress } from "./useWatchProgress";

const playerConfig: PlayerConfig = {
  apiBaseUrl: "/api/v1",
  getAccessToken: () => "token",
  getProfileId: () => "profile-1",
  getDeviceId: () => "test-device",
  getProfileToken: () => null,
};

function wrapper({ children }: { children: ReactNode }) {
  return createElement(PlayerConfigProvider, { config: playerConfig, children });
}

const endedProblem = JSON.stringify({
  type: "https://siloserver.org/docs/api/v2/problems/playback_session_ended",
  title: "Playback session ended",
  status: 410,
  detail: "An administrator ended this playback session",
});

const sentPauseStates = () =>
  mocks.send.mock.calls.map(([, , sample]) => (sample as { is_paused: boolean }).is_paused);

async function reportOnce(error: Error) {
  mocks.send.mockReset();
  mocks.send.mockRejectedValue(error);
  const onSessionEnded = vi.fn();
  const video = document.createElement("video");
  Object.defineProperty(video, "currentTime", { value: 30 });
  Object.defineProperty(video, "readyState", { value: HTMLMediaElement.HAVE_METADATA });
  const videoRef = { current: video };
  vi.useFakeTimers();
  const rendered = renderHook(
    () => useWatchProgress("session-1", videoRef, undefined, undefined, 0, onSessionEnded),
    { wrapper },
  );
  await act(async () => {
    await vi.advanceTimersByTimeAsync(10_000);
  });
  expect(mocks.send).toHaveBeenCalled();
  mocks.send.mockResolvedValue(undefined);
  rendered.unmount();
  return onSessionEnded;
}

describe("useWatchProgress", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it("reports when the server ended the session for good", async () => {
    const onSessionEnded = await reportOnce(
      new PlayerFetchError(410, "Playback session ended", undefined, endedProblem),
    );
    expect(onSessionEnded).toHaveBeenCalledTimes(1);
  });

  // An element without metadata still reads currentTime 0. Reporting that
  // when the viewer leaves during startup would replace their resume point.
  it("reports nothing before the element has metadata", async () => {
    mocks.send.mockReset();
    mocks.send.mockResolvedValue(undefined);
    const video = document.createElement("video");
    const videoRef = { current: video };
    vi.useFakeTimers();
    const rendered = renderHook(() => useWatchProgress("session-1", videoRef), { wrapper });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(10_000);
    });
    rendered.unmount();
    expect(mocks.send).not.toHaveBeenCalled();
  });

  it("keeps playing through other progress failures", async () => {
    for (const error of [
      new PlayerFetchError(404, "Playback session not found", "session_not_found"),
      new PlayerFetchError(503, "Unavailable"),
      new TypeError("Failed to fetch"),
    ]) {
      const onSessionEnded = await reportOnce(error);
      expect(onSessionEnded).not.toHaveBeenCalled();
      vi.useRealTimers();
    }
  });

  it("ignores an ended answer that arrives after the session changed", async () => {
    let rejectReport: (error: Error) => void = () => {};
    mocks.send.mockReset();
    mocks.send.mockImplementationOnce(
      () =>
        new Promise((_, reject) => {
          rejectReport = reject;
        }),
    );
    mocks.send.mockResolvedValue(undefined);
    const onSessionEnded = vi.fn();
    const video = document.createElement("video");
    Object.defineProperty(video, "currentTime", { value: 30 });
    Object.defineProperty(video, "readyState", { value: HTMLMediaElement.HAVE_METADATA });
    const videoRef = { current: video };
    vi.useFakeTimers();
    const rendered = renderHook(
      ({ sessionId }) =>
        useWatchProgress(sessionId, videoRef, undefined, undefined, 0, onSessionEnded),
      { wrapper, initialProps: { sessionId: "session-1" } },
    );
    await act(async () => {
      await vi.advanceTimersByTimeAsync(10_000);
    });
    rendered.rerender({ sessionId: "session-2" });
    await act(async () => {
      rejectReport(new PlayerFetchError(410, "Playback session ended", undefined, endedProblem));
      await Promise.resolve();
    });
    expect(onSessionEnded).not.toHaveBeenCalled();
    rendered.unmount();
  });
});

/** A video past its metadata at 42 s, playing, whose events fire its listeners. */
function loadedVideo() {
  const video = document.createElement("video");
  Object.defineProperty(video, "currentTime", { value: 42 });
  Object.defineProperty(video, "readyState", { value: HTMLMediaElement.HAVE_METADATA });
  let paused = false;
  Object.defineProperty(video, "paused", { get: () => paused });
  const fire = (event: "play" | "pause") => {
    paused = event === "pause";
    video.dispatchEvent(new Event(event));
  };
  return { video, fire };
}

describe("useWatchProgress for the Watch Companion", () => {
  // DavyFlix reports a play or pause once it has settled for 300 ms.
  const settle = () => act(() => vi.advanceTimersByTime(300));

  beforeEach(() => {
    vi.useFakeTimers();
    mocks.send.mockReset();
    mocks.send.mockResolvedValue(undefined);
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  // A recap request names the playback attempt, and the server refuses it until
  // it holds a sample for that attempt. The player learns the sample is held only
  // when the report that carried it is accepted, not when it is sent.
  it("tells the player a report was accepted only once the server has accepted it", async () => {
    const { video, fire } = loadedVideo();
    let accept: () => void = () => {};
    mocks.send.mockReturnValue(
      new Promise<void>((resolve) => {
        accept = resolve;
      }),
    );
    const accepted = vi.fn();
    renderHook(
      () =>
        useWatchProgress(
          "session",
          { current: video },
          undefined,
          undefined,
          0,
          undefined,
          accepted,
        ),
      { wrapper },
    );

    act(() => fire("play"));
    settle();
    expect(mocks.send).toHaveBeenCalledTimes(1);
    expect(accepted.mock.calls, "while the report is still in flight").toEqual([]);

    await act(async () => {
      accept();
      await Promise.resolve();
    });
    expect(accepted.mock.calls, "once the server has accepted the report").toEqual([
      [{ sessionId: "session", position: 42, isPaused: false, pauseId: 0 }],
    ]);
  });

  // "So far" asks for the point of a pause once the server accepted the report of
  // that pause. A quick pause, play and pause can have the first report accepted
  // after the second pause began, so each pause is numbered when it begins, before
  // its report is sent, and the report keeps the number.
  it("numbers each pause when it begins, and its report keeps that number when it is accepted late", async () => {
    const { video, fire } = loadedVideo();
    const accepts: (() => void)[] = [];
    mocks.send.mockImplementation(
      () =>
        new Promise<void>((resolve) => {
          accepts.push(resolve);
        }),
    );
    const accepted = vi.fn();
    const began = vi.fn();
    renderHook(
      () =>
        useWatchProgress(
          "session",
          { current: video },
          undefined,
          undefined,
          0,
          undefined,
          accepted,
          began,
        ),
      { wrapper },
    );

    for (const event of ["pause", "play", "pause"] as const) {
      act(() => fire(event));
      settle();
    }
    expect(began.mock.calls, "the pauses numbered before any report was accepted").toEqual([
      [1],
      [2],
    ]);
    await act(async () => {
      accepts.forEach((accept) => accept());
      await Promise.resolve();
    });

    expect(
      accepted.mock.calls.map(([report]) => [report.isPaused, report.pauseId]),
      "the pause number each report kept",
    ).toEqual([
      [true, 1],
      [false, 0],
      [true, 2],
    ]);
  });

  // Ask reports the position before it asks, and the server refuses a playhead
  // ahead of the last report it accepted. A video that is playing must not be
  // reported as paused for that.
  it("reports the live position on demand without pausing", async () => {
    const { video } = loadedVideo();
    const { result } = renderHook(() => useWatchProgress("session", { current: video }), {
      wrapper,
    });

    const report = await act(() => result.current.reportCurrentProgress());

    expect(sentPauseStates(), "the report on demand says the video is playing").toEqual([false]);
    expect(report).toEqual({ sessionId: "session", position: 42, isPaused: false, pauseId: 0 });
  });

  it("still sends the cleanup report after a report on demand", async () => {
    const { video } = loadedVideo();
    const { result, unmount } = renderHook(() => useWatchProgress("session", { current: video }), {
      wrapper,
    });

    await act(() => result.current.reportCurrentProgress());
    unmount();

    expect(sentPauseStates(), "the report on demand, then the cleanup report").toEqual([
      false,
      true,
    ]);
  });
});
