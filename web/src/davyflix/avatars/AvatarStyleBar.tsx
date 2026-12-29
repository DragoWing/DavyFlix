import { RefreshCw } from "lucide-react";

import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { PROFILE_AVATAR_STYLES } from "@/lib/profile-avatars";
import { cn } from "@/lib/utils";

import { DAVYFLIX_AVATAR_STYLE, OFFERED_AVATAR_STYLES } from "./presets";
import type { AvatarStyleChoice } from "./useAvatarStyle";

/** DavyFlix fork: the avatar styles to pick from, with "more options" for the generated ones. */
export function AvatarStyleBar({ choice }: { choice: AvatarStyleChoice }) {
  const t = useT();
  return (
    <div className="mb-4 flex flex-wrap items-center gap-2">
      {PROFILE_AVATAR_STYLES.filter((style) => OFFERED_AVATAR_STYLES.includes(style.id)).map(
        (style) => (
          <button
            key={style.id}
            type="button"
            aria-pressed={style.id === choice.style}
            title={style.summary}
            onClick={() => choice.setStyle(style.id)}
            className={cn(
              "focus-visible:ring-ring rounded-full border px-4 py-2 text-sm font-medium transition-colors outline-none focus-visible:ring-2",
              style.id === choice.style
                ? "border-primary bg-primary/10 text-foreground"
                : "border-border text-muted-foreground hover:border-primary/40",
            )}
          >
            {style.label}
          </button>
        ),
      )}
      {choice.style === DAVYFLIX_AVATAR_STYLE ? null : (
        <Button type="button" variant="outline" size="sm" onClick={choice.more}>
          <RefreshCw className="size-4" />
          {t("web.profiles.editor.moreOptions")}
        </Button>
      )}
    </div>
  );
}
