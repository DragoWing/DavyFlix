import { useEffect, useRef } from "react";
import { useLocation } from "react-router";

import { getDeviceHeaders } from "@/api/client";
import { v2, V2_CLIENT_HEADERS } from "@/api/v2/request";
import { useAuth } from "@/hooks/useAuth";
import { APP_DOCUMENT_TITLE } from "@/lib/documentTitle";

import { presenceFromLocation, watchingStatus, type PresenceStatus } from "./presenceStatus";
import { openedVersion, useOpenedVersionKey, usePresenceWatchingState } from "./presenceStore";

/** Heartbeat while the tab is open; the server counts 45 s as online. */
export const PRESENCE_HEARTBEAT_MS = 15_000;
/** Lets a new page set its title before the status goes out. */
const CHANGE_DEBOUNCE_MS = 800;
/** A tab hidden this long has dropped offline and reports as soon as it returns. */
const RETURN_REPORT_AFTER_MS = 30_000;
/** The first report waits for the app to finish booting. */
const FIRST_REPORT_DELAY_MS = 2_500;

/** The page's own title, without the " · DavyFlix" suffix. */
function pageLabel(): string | null {
  if (typeof document === "undefined") return null;
  const title = document.title.trim();
  const suffix = ` · ${APP_DOCUMENT_TITLE}`;
  if (title.endsWith(suffix)) return title.slice(0, -suffix.length);
  return title === APP_DOCUMENT_TITLE ? null : title;
}

function deviceFields() {
  const headers = getDeviceHeaders();
  return {
    device_id: headers["X-Silo-Device-Id"],
    device_name: headers["X-Silo-Device-Name"],
    device_platform: headers["X-Silo-Device-Platform"],
    client: V2_CLIENT_HEADERS["X-Silo-Client"],
    client_version: V2_CLIENT_HEADERS["X-Silo-Client-Version"],
  };
}

/**
 * DavyFlix fork: tells the server this tab is open and what the viewer is
 * doing, every 15 seconds and on every page change, so Admin → Users and the
 * dashboard show who is online right now (CLAUDE.md, "Live online- en
 * bladerstatus"). A hidden tab stops reporting unless a video plays in it, and
 * a closed tab says goodbye.
 */
export function DavyFlixPresenceSync() {
  const { user, profile } = useAuth();
  const location = useLocation();
  const watching = usePresenceWatchingState();
  const openedVersionKey = useOpenedVersionKey();
  const signedIn = Boolean(user);
  const statusRef = useRef<() => PresenceStatus>(() => ({ activity: "other", label: "" }));
  const watchingRef = useRef(watching);
  const sendRef = useRef<() => void>(() => {});
  const bootedRef = useRef(false);

  useEffect(() => {
    watchingRef.current = watching;
    statusRef.current = () =>
      watching
        ? watchingStatus(watching)
        : presenceFromLocation(location.pathname, location.search, pageLabel());
  }, [watching, location.pathname, location.search]);

  useEffect(() => {
    if (!signedIn) return;
    let stopped = false;
    let lastSent = "";
    let lastSentAt = 0;

    const send = (force: boolean) => {
      if (stopped) return;
      if (document.visibilityState === "hidden" && !watchingRef.current) return;
      const status = statusRef.current();
      const path = window.location.pathname;
      const fileId = status.activity === "detail" ? openedVersion(status.itemId) : undefined;
      const fingerprint = `${status.activity}|${status.label}|${path}|${fileId ?? ""}`;
      const now = Date.now();
      if (!force && fingerprint === lastSent && now - lastSentAt < PRESENCE_HEARTBEAT_MS - 1_000) {
        return;
      }
      lastSent = fingerprint;
      lastSentAt = now;
      void v2("PUT /api/v2/davyflix/presence", {
        body: {
          activity: status.activity,
          label: status.label,
          title: status.title,
          item_id: status.itemId,
          file_id: fileId?.toString(),
          path,
          ...deviceFields(),
        },
      }).catch(() => {
        // Presence is best effort; the next heartbeat tries again.
      });
    };
    sendRef.current = () => send(false);

    const leave = () => {
      lastSent = "";
      void v2("DELETE /api/v2/davyflix/presence", {
        query: { device_id: deviceFields().device_id },
        keepalive: true,
      }).catch(() => {});
    };

    const first = window.setTimeout(() => {
      bootedRef.current = true;
      send(true);
    }, FIRST_REPORT_DELAY_MS);
    const interval = window.setInterval(() => send(true), PRESENCE_HEARTBEAT_MS);
    // A hidden tab stops beating and drops offline after the server's window;
    // coming back after that reports at once, a quick switch waits for the
    // next beat so it costs no request.
    let hiddenAt = 0;
    const onVisibility = () => {
      if (document.visibilityState === "hidden") {
        hiddenAt = Date.now();
      } else if (hiddenAt && Date.now() - hiddenAt >= RETURN_REPORT_AFTER_MS) {
        hiddenAt = 0;
        send(true);
      } else {
        hiddenAt = 0;
      }
    };
    const onPageHide = () => leave();
    document.addEventListener("visibilitychange", onVisibility);
    window.addEventListener("pagehide", onPageHide);

    // The page title names the item or person once its data loads.
    let titleTimer = 0;
    const observer =
      typeof MutationObserver === "undefined"
        ? null
        : new MutationObserver(() => {
            window.clearTimeout(titleTimer);
            titleTimer = window.setTimeout(() => {
              if (bootedRef.current) send(false);
            }, CHANGE_DEBOUNCE_MS);
          });
    const head = document.querySelector("head");
    if (observer && head)
      observer.observe(head, { childList: true, subtree: true, characterData: true });

    return () => {
      stopped = true;
      bootedRef.current = false;
      window.clearTimeout(first);
      window.clearTimeout(titleTimer);
      window.clearInterval(interval);
      observer?.disconnect();
      document.removeEventListener("visibilitychange", onVisibility);
      window.removeEventListener("pagehide", onPageHide);
      sendRef.current = () => {};
    };
  }, [signedIn, user?.id, profile?.id]);

  // A page or player change goes out as soon as the new page has its title.
  const watchingKey = watching
    ? `${watching.title}|${watching.season ?? ""}|${watching.episode ?? ""}|${watching.live ? 1 : 0}`
    : "";
  useEffect(() => {
    if (!signedIn || !bootedRef.current) return;
    const timer = window.setTimeout(() => sendRef.current(), CHANGE_DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
  }, [signedIn, location.pathname, location.search, watchingKey, openedVersionKey]);

  return null;
}
