import { Upload } from "lucide-react";
import { useRef } from "react";

import { SettingsGroup } from "@/components/settings/SettingsGroup";
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { useProfiles, useUpdateProfile, useUploadProfileAvatar } from "@/hooks/queries/profiles";
import { useCurrentProfile } from "@/hooks/useCurrentProfile";
import { useAppLanguage } from "@/i18n";
import { getInitial } from "@/lib/text";
import { cn } from "@/lib/utils";

import { AvatarStyleBar } from "./AvatarStyleBar";
import { ScenePicker } from "./ScenePicker";
import { useAvatarStyle } from "./useAvatarStyle";

/**
 * DavyFlix fork: the active profile's own avatar, at the top of Settings →
 * Interface. Every profile may change its own; the profile editor is only for
 * the household's primary profile.
 */
export function AvatarPicker() {
  const language = useAppLanguage();
  const dutch = language.toLowerCase().startsWith("nl");
  const { profile } = useCurrentProfile();
  const { avatarUploadEnabled } = useProfiles();
  const update = useUpdateProfile();
  const upload = useUploadProfileAvatar();
  const input = useRef<HTMLInputElement>(null);
  const choice = useAvatarStyle((profile?.avatar ?? "").replace(/^preset:/, ""));
  if (!profile) return null;
  const busy = update.isPending || upload.isPending;
  const title = dutch ? "Jouw avatar" : "Your avatar";

  return (
    <SettingsGroup
      title={title}
      description={
        dutch
          ? "Kies een avatar of een personage voor dit profiel, of upload een eigen foto. Je ziet hem ook in de Android- en Android TV-app."
          : "Choose an avatar or a character for this profile, or upload your own photo. It also shows in the Android and Android TV apps."
      }
    >
      <div className="mb-4 flex items-center gap-4">
        <Avatar className="border-border size-20 border">
          {profile.avatar_url ? <AvatarImage src={profile.avatar_url} alt="" /> : null}
          <AvatarFallback className="text-2xl font-bold">{getInitial(profile.name)}</AvatarFallback>
        </Avatar>
        {avatarUploadEnabled ? (
          <>
            <Button variant="outline" disabled={busy} onClick={() => input.current?.click()}>
              <Upload className="size-4" />
              {upload.isPending
                ? dutch
                  ? "Bezig met uploaden…"
                  : "Uploading…"
                : dutch
                  ? "Eigen foto uploaden"
                  : "Upload your own photo"}
            </Button>
            <input
              ref={input}
              type="file"
              accept="image/jpeg,image/png,image/webp"
              className="hidden"
              aria-label={dutch ? "Eigen foto uploaden" : "Upload your own photo"}
              onChange={(event) => {
                const file = event.target.files?.[0];
                if (file) upload.mutate({ id: profile.id, file });
                event.target.value = "";
              }}
            />
          </>
        ) : null}
      </div>
      {avatarUploadEnabled ? (
        <ScenePicker
          dutch={dutch}
          busy={busy}
          onPick={(file) => upload.mutate({ id: profile.id, file })}
        />
      ) : null}
      <AvatarStyleBar choice={choice} />
      <div
        role="radiogroup"
        aria-label={title}
        className="grid grid-cols-4 gap-3 sm:grid-cols-6 lg:grid-cols-8"
      >
        {choice.presets.map((option) => {
          const selected = profile.avatar === `preset:${option.id}`;
          return (
            <button
              key={option.id}
              type="button"
              role="radio"
              aria-checked={selected}
              title={option.label}
              disabled={busy}
              onClick={() =>
                update.mutate({ id: profile.id, body: { avatar: `preset:${option.id}` } })
              }
              className={cn(
                "aspect-square w-full max-w-20 justify-self-center overflow-hidden rounded-full border-2 transition-[border-color,transform] duration-200",
                "focus-visible:ring-ring focus-visible:ring-offset-background outline-none focus-visible:ring-2 focus-visible:ring-offset-2",
                selected ? "border-primary" : "hover:border-foreground/40 border-transparent",
              )}
            >
              <img src={option.previewUrl} alt={option.label} className="block size-full" />
            </button>
          );
        })}
      </div>
    </SettingsGroup>
  );
}
