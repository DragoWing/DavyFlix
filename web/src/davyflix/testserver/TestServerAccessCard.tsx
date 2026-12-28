import { useId } from "react";

import type { AdminUser } from "@/api/types";
import { Badge } from "@/components/ui/badge";
import { Switch } from "@/components/ui/switch";
import { useAdminServerSettings, useUpdateServerSettings } from "@/hooks/queries/admin/settings";
import { useAppLanguage } from "@/i18n";
import { DetailCard } from "@/pages/admin-users/detail/ui";

/** Comma-separated account ids (internal/config/davyflix_test_access.go). */
export const TEST_ACCESS_SETTING = "access.davyflix_test_user_ids";

function testerIds(settings: Record<string, string> | undefined): string[] | undefined {
  return settings?.[TEST_ACCESS_SETTING]?.split(",").filter(Boolean);
}

/** Marks the accounts an administrator made a tester, in the account list. */
export function TesterBadge({ userId }: { userId: number }) {
  const { data: settings } = useAdminServerSettings();
  if (!testerIds(settings)?.includes(String(userId))) return null;
  return (
    <Badge variant="outline" className="ms-2">
      Tester
    </Badge>
  );
}

/**
 * DavyFlix fork: lets an account use the test server, which runs the :dev
 * image on the same accounts and library. Administrators always may.
 */
export function TestServerAccessCard({ user }: { user: AdminUser }) {
  const dutch = useAppLanguage().toLowerCase().startsWith("nl");
  const labelId = useId();
  const { data: settings } = useAdminServerSettings();
  const update = useUpdateServerSettings();
  const ids = testerIds(settings);
  // A server from before the test server does not know the setting.
  if (!ids) return null;

  const id = String(user.id);
  const admin = user.role === "admin";

  const change = (allowed: boolean) => {
    const next = ids.filter((entry) => entry !== id);
    if (allowed) next.push(id);
    update.mutate({ [TEST_ACCESS_SETTING]: next.join(",") });
  };

  return (
    <DetailCard
      title="Tester"
      description={
        admin
          ? dutch
            ? "Beheerders hebben altijd toegang tot de testversie."
            : "Administrators always have access to the test version."
          : dutch
            ? "Logt in op het testadres met hetzelfde account en dezelfde gegevens."
            : "Signs in on the test address with the same account and data."
      }
    >
      <div className="flex items-center justify-between gap-4 px-4 py-3.5 sm:px-5">
        <span id={labelId} className="text-sm">
          {dutch ? "Toegang tot de testversie" : "Access to the test version"}
        </span>
        <Switch
          aria-labelledby={labelId}
          checked={admin || ids.includes(id)}
          disabled={admin || update.isPending}
          onCheckedChange={change}
        />
      </div>
    </DetailCard>
  );
}
