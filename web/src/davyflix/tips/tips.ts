import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useSyncExternalStore } from "react";

import { captureProfileRequestContext } from "@/api/client";
import { v2, type V2Result } from "@/api/v2/request";
import { useAuth } from "@/hooks/useAuth";
import { appIntl, useAppLanguage } from "@/i18n";
import { bumpHomeRefreshSignal } from "@/pages/homeSurfaceRefresh";

/**
 * DavyFlix fork, "Tip voor jou": a profile recommends a title to another one
 * (internal/davyflixtips). The texts live here because `src/locales/` is
 * overwritten on every upstream sync.
 */
export type TipRecipient = V2Result<"GET /api/v2/davyflix/tips/recipients">["items"][number];

const en = {
  action: "Recommend to…",
  title: (name: string) => (name ? `Recommend ${name}` : "Recommend this title"),
  description: "They get a notification, and the title appears on their home screen.",
  message: "Message (optional)",
  placeholder: "You really have to see this!",
  otherAccounts: "Other accounts",
  nobody: "There is no other profile to send this to yet.",
  failed: "The profiles could not be loaded.",
  retry: "Try again",
  cancel: "Cancel",
  send: "Send",
  sent: "Sent",
  skipped: (names: string) => `Not sent to ${names}: this title is not available there.`,
  sendFailed: "Your tip could not be sent.",
  from: (name: string) => `Tip from ${name}`,
  dismiss: "Remove tip",
  adminGroup: "Recommendations between profiles",
  adminLabel: "Recommend to other accounts",
  adminDescription:
    "Profiles can always recommend titles within their own account. With this on they also see the names of all profiles on other accounts, except children's, and can send to them. You as administrator always can.",
};

const nl: typeof en = {
  action: "Tip sturen",
  title: (name) => (name ? `${name} tippen` : "Titel tippen"),
  description: "Diegene krijgt een melding en ziet de titel op het startscherm.",
  message: "Berichtje (mag leeg)",
  placeholder: "Deze moet je echt zien!",
  otherAccounts: "Andere accounts",
  nobody: "Er is nog geen ander profiel om dit naar te sturen.",
  failed: "De profielen konden niet worden geladen.",
  retry: "Opnieuw proberen",
  cancel: "Annuleren",
  send: "Versturen",
  sent: "Verstuurd",
  skipped: (names) => `Niet verstuurd naar ${names}: deze titel is daar niet beschikbaar.`,
  sendFailed: "Je tip kon niet worden verstuurd.",
  from: (name) => `Tip van ${name}`,
  dismiss: "Tip verwijderen",
  adminGroup: "Tips tussen profielen",
  adminLabel: "Tips naar andere accounts",
  adminDescription:
    "Binnen een account kunnen profielen elkaar altijd titels tippen. Met deze optie zien ze ook de namen van alle profielen van andere accounts, behalve van kinderen, en kunnen ze die een tip sturen. Jij als beheerder kunt dat altijd.",
};

export function tipText(): typeof en {
  return appIntl().locale.toLowerCase().startsWith("nl") ? nl : en;
}

export function useTipText(): typeof en {
  return useAppLanguage().toLowerCase().startsWith("nl") ? nl : en;
}

/** Only titles the catalog shows on their own; an episode goes as its series. */
export function canTip(type: string | undefined): boolean {
  return type === "movie" || type === "series" || type === "season" || type === "episode";
}

/** The title whose dialog is open. One host shows it (TipDialogHost). */
export interface TipTarget {
  itemId: string;
  title: string;
}

let target: TipTarget | null = null;
const listeners = new Set<() => void>();

export function setTipTarget(next: TipTarget | null) {
  target = next;
  for (const listener of listeners) listener();
}

export function useTipTarget(): TipTarget | null {
  return useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    () => target,
    () => null,
  );
}

function useProfileKey() {
  const { user, profile } = useAuth();
  return { key: ["davyflix", "tips", user?.id, profile?.id] as const, ready: !!user && !!profile };
}

export function useTipRecipients(enabled: boolean) {
  const { key, ready } = useProfileKey();
  return useQuery({
    queryKey: [...key, "recipients"],
    queryFn: ({ signal }) =>
      v2("GET /api/v2/davyflix/tips/recipients", {
        profileContext: captureProfileRequestContext() ?? undefined,
        signal,
      }),
    enabled: enabled && ready,
    staleTime: 60_000,
  });
}

export function useSendTip() {
  return useMutation({
    retry: false,
    mutationFn: (tip: { itemId: string; recipients: TipRecipient[]; message: string }) =>
      v2("POST /api/v2/davyflix/tips", {
        body: {
          item_id: tip.itemId,
          recipients: tip.recipients.map(({ user_id, profile_id }) => ({ user_id, profile_id })),
          message: tip.message,
        },
      }),
  });
}

/** The tips the active profile got for one title. */
export function useReceivedTips(itemId: string) {
  const { key, ready } = useProfileKey();
  return useQuery({
    queryKey: [...key, "item", itemId],
    queryFn: ({ signal }) =>
      v2("GET /api/v2/davyflix/tips", {
        query: { item_id: itemId },
        profileContext: captureProfileRequestContext() ?? undefined,
        signal,
      }),
    enabled: ready && !!itemId,
    staleTime: 60_000,
    // A server that cannot answer costs the page nothing but this line.
    retry: false,
  });
}

export function useDismissTip(itemId: string) {
  const queryClient = useQueryClient();
  const { key } = useProfileKey();
  return useMutation({
    mutationFn: () => v2("DELETE /api/v2/davyflix/tips/{item_id}", { path: { item_id: itemId } }),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: key });
      bumpHomeRefreshSignal(queryClient);
    },
  });
}
