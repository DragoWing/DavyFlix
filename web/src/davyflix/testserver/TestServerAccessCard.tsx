import { useId } from "react";

import type { AdminUser } from "@/api/types";
import { Badge } from "@/components/ui/badge";
import { Switch } from "@/components/ui/switch";
import { useAdminUserProfiles } from "@/hooks/queries/admin/history";
import { useAdminServerSettings, useUpdateServerSettings } from "@/hooks/queries/admin/settings";
import { useAppLanguage } from "@/i18n";
import { DetailCard } from "@/pages/admin-users/detail/ui";

/** Comma-separated account:profile ids (internal/config/davyflix_test_access.go). */
export const TEST_ACCESS_SETTING = "access.davyflix_test_profiles";

function testers(settings: Record<string, string> | undefined): string[] | undefined {
  return settings?.[TEST_ACCESS_SETTING]?.split(",").filter(Boolean);
}

/** Marks the accounts with a beta tester profile, in the account list. */
export function TesterBadge({ userId }: { userId: number }) {
  const { data: settings } = useAdminServerSettings();
  if (!testers(settings)?.some((entry) => entry.startsWith(`${userId}:`))) return null;
  return (
    <Badge variant="outline" className="ms-2">
      Beta Tester
    </Badge>
  );
}

/**
 * DavyFlix fork: makes single profiles of an account beta testers. Their apps
 * use the test server, which runs the :dev image on the same accounts and
 * library; the other profiles stay on the normal one.
 */
export function TestServerAccessCard({ user }: { user: AdminUser }) {
  const dutch = useAppLanguage().toLowerCase().startsWith("nl");
  const labelId = useId();
  const { data: settings } = useAdminServerSettings();
  const { data: profiles = [] } = useAdminUserProfiles(user.id);
  const update = useUpdateServerSettings();
  const list = testers(settings);
  // A server from before the test server does not know the setting.
  if (!list || profiles.length === 0) return null;

  const change = (entry: string, allowed: boolean) => {
    const next = list.filter((other) => other !== entry);
    if (allowed) next.push(entry);
    update.mutate({ [TEST_ACCESS_SETTING]: next.join(",") });
  };

  return (
    <DetailCard
      title="Beta Tester"
      description={
        dutch
          ? "Kies welke profielen de beta krijgen. De andere profielen blijven op de gewone versie, net als een apparaat waarop ook iemand anders kijkt."
          : "Choose which profiles get the beta. The other profiles stay on the normal version, and so does a device somebody else also watches on."
      }
    >
      {profiles.map((profile) => {
        const entry = `${user.id}:${profile.id}`;
        return (
          <div
            key={profile.id}
            className="flex items-center justify-between gap-4 px-4 py-3.5 sm:px-5"
          >
            <span id={`${labelId}-${profile.id}`} className="min-w-0 truncate text-sm">
              {profile.name}
            </span>
            <Switch
              aria-labelledby={`${labelId}-${profile.id}`}
              checked={list.includes(entry)}
              disabled={update.isPending}
              onCheckedChange={(allowed) => change(entry, allowed)}
            />
          </div>
        );
      })}
    </DetailCard>
  );
}
