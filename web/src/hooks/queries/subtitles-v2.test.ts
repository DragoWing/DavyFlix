import { createElement, type ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({ v2: vi.fn(), capture: vi.fn(), active: vi.fn() }));
vi.mock("@/api/v2/request", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/v2/request")>()),
  v2: mocks.v2,
}));

vi.mock("@/api/client", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/client")>()),
  captureProfileRequestContext: mocks.capture,
  isCapturedProfileAuthorityActive: mocks.active,
}));
import { useCatchMeUp } from "@/pages/ItemDetail/components/useCatchMeUp";
import {
  uploadSubtitle,
  useDownloadSubtitle,
  useUploadSubtitle,
  detectSubtitleLanguage,
  downloadSubtitle,
  fetchDownloadedSubtitles,
} from "./subtitles";

afterEach(() => mocks.v2.mockReset());

it.each(["not-numeric", "9007199254740993", "0", "-1"])(
  "refuses to silently coerce stored ID %s into a different track",
  async (id) => {
    mocks.v2.mockResolvedValue({ subtitles: [{ id, media_file_id: "42" }] });
    await expect(fetchDownloadedSubtitles(42)).rejects.toThrow("Unsupported subtitle identifier");
  },
);

const selected = {
  media_file_id: 42,
  provider: "example",
  subtitle_id: "opaque",
  language: "en",
  release_name: "Synthetic",
  format: "srt",
  score: 80,
  hearing_impaired: false,
};
it("downloads once with captured authority and refuses stale decoded completion", async () => {
  const snapshot = { profileId: "p-owner", accessToken: "synthetic" };
  mocks.capture.mockReturnValue(snapshot);
  mocks.active.mockReturnValue(true);
  mocks.v2.mockResolvedValue({ subtitle: { id: "7", media_file_id: "42" } });
  expect(await downloadSubtitle(selected)).toEqual({ subtitle: { id: 7, media_file_id: 42 } });
  expect(mocks.v2).toHaveBeenCalledWith("POST /api/v2/subtitles/download", {
    body: {
      media_file_id: "42",
      provider: "example",
      subtitle_id: "opaque",
      language: "en",
      release_name: "Synthetic",
      score: 80,
      hearing_impaired: false,
    },
    profileContext: snapshot,
    retryAuthentication: false,
    signal: undefined,
  });
  mocks.active.mockReturnValue(false);
  await expect(downloadSubtitle(selected)).rejects.toThrow();
});
it("does not repeat an uncertain download or coerce a different returned file", async () => {
  mocks.capture.mockReturnValue({ profileId: "p-owner" });
  mocks.active.mockReturnValue(true);
  mocks.v2.mockRejectedValue(new Error("lost response"));
  await expect(downloadSubtitle(selected)).rejects.toThrow("lost response");
  expect(mocks.v2).toHaveBeenCalledTimes(1);
  mocks.v2.mockResolvedValue({ subtitle: { id: "7", media_file_id: "43" } });
  await expect(downloadSubtitle(selected)).rejects.toThrow("Unsupported subtitle identifier");
});

it("uploads one captured multipart intent and keeps detection non-persistent", async () => {
  const snapshot = { profileId: "p-owner", accessToken: "synthetic" };
  mocks.capture.mockReturnValue(snapshot);
  mocks.active.mockReturnValue(true);
  const file = new File(["synthetic"], "synthetic.en.srt");
  mocks.v2.mockResolvedValue({ subtitle: { id: "7", media_file_id: "42" } });
  await uploadSubtitle({ media_file_id: 42, file, language: "fr", language_override: true });
  expect(mocks.v2).toHaveBeenLastCalledWith("POST /api/v2/subtitles/upload", {
    form: {
      media_file_id: "42",
      file,
      language: "fr",
      language_override: "true",
      release_name: undefined,
      hearing_impaired: "false",
    },
    profileContext: snapshot,
    retryAuthentication: false,
    signal: undefined,
  });
  mocks.v2.mockResolvedValue({ language: "en", source: "filename" });
  expect(await detectSubtitleLanguage(file, "fr")).toEqual({ language: "en", source: "filename" });
  expect(mocks.v2).toHaveBeenLastCalledWith("POST /api/v2/subtitles/detect-language", {
    form: { file, language: "fr" },
    profileContext: snapshot,
    signal: undefined,
  });
  mocks.active.mockReturnValue(false);
  await expect(detectSubtitleLanguage(file)).rejects.toThrow();
});

it.each(["upload", "download"])(
  "offers Catch Me Up after the first text subtitle %s",
  async (source) => {
    mocks.capture.mockReturnValue({ profileId: "p-owner" });
    mocks.active.mockReturnValue(true);
    let added = false;
    mocks.v2.mockImplementation(async (operation: string) => {
      switch (operation) {
        case "GET /api/v2/capabilities/watch-companion":
          return { recaps: true };
        case "GET /api/v2/watch/{id}/companion":
          return {
            previously: { state: "empty", reason: "not_an_episode" },
            last_season: { state: "empty", reason: "not_an_episode" },
            so_far: added ? { state: "not_started" } : { state: "empty", reason: "no_subtitles" },
          };
        case `POST /api/v2/subtitles/${source}`:
          added = true;
          return { subtitle: { id: "1", media_file_id: "7" } };
        default:
          throw new Error(operation);
      }
    });
    const client = new QueryClient({
      defaultOptions: { queries: { staleTime: Infinity, retry: false } },
    });
    const { result } = renderHook(
      () => ({
        recap: useCatchMeUp({ type: "movie", content_id: "movie-a" }, 7),
        upload: useUploadSubtitle(),
        download: useDownloadSubtitle(),
      }),
      {
        wrapper: ({ children }: { children: ReactNode }) =>
          createElement(QueryClientProvider, { client }, children),
      },
    );
    await waitFor(() => expect(result.current.recap.read?.so_far?.state).toBe("empty"));
    expect(result.current.recap.available).toBe(false);

    const track = { media_file_id: 7, language: "en", hearing_impaired: false };
    await act(async () => {
      if (source === "upload") {
        await result.current.upload.mutateAsync({
          ...track,
          file: new File(["text"], "movie.srt"),
        });
      } else {
        await result.current.download.mutateAsync({
          ...track,
          provider: "test",
          subtitle_id: "a",
          release_name: "movie",
          format: "srt",
          score: 1,
        });
      }
    });

    await waitFor(() => expect(result.current.recap.available).toBe(true));
  },
);
