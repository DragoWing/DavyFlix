import type { CSSProperties, ReactNode } from "react";

import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar";
import { useAdminUserProfiles } from "@/hooks/queries/admin/history";
import { getInitial } from "@/lib/text";
import { cn } from "@/lib/utils";

/**
 * DavyFlix fork: an account has no picture of its own, so Admin shows the one of
 * its main profile, or of `profileId` when the row is about one profile.
 */
export function useAccountAvatarUrl(userId?: number, profileId?: string): string | undefined {
  const { data: profiles } = useAdminUserProfiles(userId);
  const profile = profileId
    ? profiles?.find((p) => p.id === profileId)
    : (profiles?.find((p) => p.is_primary) ?? profiles?.[0]);
  return profile?.avatar_url || undefined;
}

/** The account's avatar, with the name's initial until it is loaded. */
export function AccountAvatar({
  userId,
  profileId,
  name,
  className,
  fallbackStyle,
}: {
  userId?: number;
  profileId?: string;
  name: string;
  className?: string;
  fallbackStyle?: CSSProperties;
}): ReactNode {
  const src = useAccountAvatarUrl(userId, profileId);
  return (
    <Avatar aria-hidden="true" className={cn("size-7 text-[10px]", className)}>
      {src ? <AvatarImage src={src} alt="" /> : null}
      <AvatarFallback
        className="bg-primary text-primary-foreground text-[length:inherit] font-bold"
        style={fallbackStyle}
      >
        {getInitial(name) || "?"}
      </AvatarFallback>
    </Avatar>
  );
}
