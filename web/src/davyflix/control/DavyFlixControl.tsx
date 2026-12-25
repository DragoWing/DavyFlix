import { useContext, useEffect, useRef } from "react";

import { getDeviceHeaders } from "@/api/client";
import { useAuth } from "@/hooks/useAuth";
import { WatchPlaybackControllerContext } from "@/playback/watchPlaybackContext";

import { controlClient } from "./controlClient";
import { ControlPanel, PlayHereRequest } from "./ControlPanel";
import { openControl } from "./controlUi";

/**
 * DavyFlix Control in the web app: keeps this browser in the profile's list of
 * devices, plays what another one sends here, and shows the screens to do the
 * same from here. See CLAUDE.md, "DavyFlix Control".
 */
export function DavyFlixControl() {
  const { user, profile } = useAuth();
  const controller = useContext(WatchPlaybackControllerContext);
  const controllerRef = useRef(controller);
  useEffect(() => {
    controllerRef.current = controller;
  }, [controller]);
  const userId = user?.id;
  const profileId = profile?.id;

  useEffect(() => {
    if (!userId || !profileId) return;
    const stop = controlClient.start(
      {
        open: (command) => {
          openControl(null);
          controllerRef.current?.startPlayback(
            {
              contentId: command.content_id ?? "",
              fileId: Number(command.file_id),
              explicitFileSelection: true,
              versionPicked: true,
            },
            "automatic",
          );
        },
        close: () => controllerRef.current?.exitPlayback(),
      },
      getDeviceHeaders()["X-Silo-Device-Name"] ?? "Browser",
    );
    return () => {
      openControl(null);
      stop();
    };
  }, [userId, profileId]);

  return (
    <>
      <ControlPanel />
      <PlayHereRequest />
    </>
  );
}
