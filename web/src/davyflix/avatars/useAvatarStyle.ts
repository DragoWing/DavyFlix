import { useMemo, useState } from "react";

import { buildProfileAvatarPresetBatch, resolveProfileAvatarPreset } from "@/lib/profile-avatars";

import { DAVYFLIX_AVATAR_STYLE, OFFERED_AVATAR_STYLES } from "./presets";

/**
 * DavyFlix fork: which avatar style a picker shows, starting at the style of
 * `presetId` (without "preset:"). That avatar stays in the list of its style.
 */
export function useAvatarStyle(presetId: string) {
  const current = resolveProfileAvatarPreset(presetId);
  const [picked, setPicked] = useState<string | null>(null);
  const [batch, setBatch] = useState(0);
  const [initialStyle] = useState(current?.styleId ?? "");
  const style =
    picked ?? (OFFERED_AVATAR_STYLES.includes(initialStyle) ? initialStyle : DAVYFLIX_AVATAR_STYLE);
  const options = useMemo(() => buildProfileAvatarPresetBatch(style, batch), [style, batch]);
  const missing = current?.styleId === style && !options.some((option) => option.id === current.id);
  return {
    style,
    setStyle: (next: string) => {
      setPicked(next);
      setBatch(0);
    },
    more: () => setBatch((value) => value + 1),
    presets: missing ? [current, ...options] : options,
  };
}

export type AvatarStyleChoice = ReturnType<typeof useAvatarStyle>;
