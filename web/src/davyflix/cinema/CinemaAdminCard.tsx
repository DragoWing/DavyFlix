import { useMutation, useQuery } from "@tanstack/react-query";
import { useId, useState } from "react";
import { toast } from "sonner";

import { v2 } from "@/api/v2/request";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import {
  useAdminSensitiveStatus,
  useAdminServerSettings,
  useUpdateServerSettings,
} from "@/hooks/queries/admin/settings";
import { useAppLanguage } from "@/i18n";
import { FieldGroup } from "@/pages/admin-settings/FieldGroup";
import { SETTINGS_BUTTON } from "@/pages/admin-settings/SettingField";

/** internal/config/davyflix_cinema_settings.go */
const WEBHOOK_SETTING = "davyflix_cinema.webhook_url";
const DEVICES_SETTING = "davyflix_cinema.devices";

const BLUEPRINT_URL =
  "https://github.com/DragoWing/DavyFlix/blob/main/deploy/davyflix/home-assistant/README.md";

const en = {
  title: "Cinema mode (Home Assistant)",
  description:
    "The lamps dim when you press Play, come up softly on pause, and come back at the credits of a film or when you stop.",
  webhook: "Home Assistant webhook",
  webhookHelp: "The address of the automation you made from the DavyFlix blueprint. ",
  webhookLink: "How to set it up",
  saved: "Saved. Enter a new address to replace it.",
  save: "Save",
  remove: "Remove",
  test: "Test lamps",
  tested: "Test sent. The lamps should dim for a few seconds.",
  devices: "Screens the lamps follow",
  devicesHelp: "Only choose screens in the room of the lamps.",
  noDevices: "No screen has been used yet.",
  devicesFailed: "The screens could not be loaded.",
  unknown: "Unknown device",
  failed: "That did not work.",
};

const nl: typeof en = {
  title: "Bioscoopstand (Home Assistant)",
  description:
    "De lampen dimmen bij Afspelen, gaan zacht aan bij pauze en weer aan bij de aftiteling van een film of als je stopt.",
  webhook: "Webhook van Home Assistant",
  webhookHelp: "Het adres van de automatisering die je met de DavyFlix-blueprint maakt. ",
  webhookLink: "Zo stel je het in",
  saved: "Opgeslagen. Vul een nieuw adres in om het te vervangen.",
  save: "Opslaan",
  remove: "Verwijderen",
  test: "Lampen testen",
  tested: "Test verstuurd. De lampen horen een paar tellen te dimmen.",
  devices: "Schermen die de lampen volgen",
  devicesHelp: "Kies alleen schermen in de kamer van de lampen.",
  noDevices: "Er is nog geen scherm gebruikt.",
  devicesFailed: "De schermen konden niet worden geladen.",
  unknown: "Onbekend apparaat",
  failed: "Dat is niet gelukt.",
};

interface CinemaDevice {
  id: string;
  name: string;
}

function parseDevices(value: string | undefined): CinemaDevice[] {
  try {
    const list: unknown = JSON.parse(value || "[]");
    return Array.isArray(list) ? (list as CinemaDevice[]) : [];
  } catch {
    return [];
  }
}

/**
 * DavyFlix fork: Admin → Playback, the lamps in Home Assistant follow the
 * chosen screens (internal/davyflixcinema). Saves by itself, because the test
 * needs what is saved.
 */
export function CinemaAdminCard() {
  const { data: settings } = useAdminServerSettings();
  // A server from before cinema mode does not know the setting.
  if (settings?.[DEVICES_SETTING] === undefined) return null;
  return <CinemaFields chosen={parseDevices(settings[DEVICES_SETTING])} />;
}

function CinemaFields({ chosen }: { chosen: CinemaDevice[] }) {
  const text = useAppLanguage().toLowerCase().startsWith("nl") ? nl : en;
  const id = useId();
  const { data: sensitive } = useAdminSensitiveStatus();
  const update = useUpdateServerSettings();
  const [webhook, setWebhook] = useState("");
  const screens = useQuery({
    queryKey: ["davyflix", "cinema-devices"],
    queryFn: ({ signal }) => v2("GET /api/v2/admin/davyflix/cinema/devices", { signal }),
    staleTime: 60_000,
  });
  const fail = (error: unknown) =>
    toast.error(error instanceof Error && error.message ? error.message : text.failed);
  const test = useMutation({
    retry: false,
    mutationFn: () => v2("POST /api/v2/admin/davyflix/cinema/test"),
    onSuccess: () => toast.success(text.tested),
    onError: fail,
  });

  const configured = sensitive?.configured.includes(WEBHOOK_SETTING) ?? false;
  const chosenIds = new Set(chosen.map((device) => device.id));
  const seen = (screens.data?.items ?? []).map((device) => ({
    id: device.id,
    name: device.name || device.platform || text.unknown,
    detail: device.profiles.join(", "),
  }));
  // The chosen screens first; one that was not used lately stays in the list.
  const rows = [
    ...chosen.map((device) => seen.find((s) => s.id === device.id) ?? { ...device, detail: "" }),
    ...seen.filter((device) => !chosenIds.has(device.id)),
  ];

  const save = (values: Record<string, string>) =>
    update.mutateAsync(values).then(() => setWebhook(""), fail);
  const choose = (device: CinemaDevice, on: boolean) => {
    const next = chosen.filter((other) => other.id !== device.id);
    if (on) next.push({ id: device.id, name: device.name });
    update.mutateAsync({ [DEVICES_SETTING]: JSON.stringify(next) }).catch(fail);
  };

  return (
    <FieldGroup label={text.title} description={text.description}>
      <div className="space-y-3 px-4 py-4 sm:px-5">
        <div>
          <label htmlFor={`${id}-webhook`} className="text-sm font-medium">
            {text.webhook}
          </label>
          <p className="text-muted-foreground mt-1 text-[13px]">
            {text.webhookHelp}
            <a
              className="text-primary underline"
              href={BLUEPRINT_URL}
              target="_blank"
              rel="noreferrer"
            >
              {text.webhookLink}
            </a>
          </p>
        </div>
        <form
          className="flex flex-wrap gap-2"
          onSubmit={(event) => {
            event.preventDefault();
            save({ [WEBHOOK_SETTING]: webhook.trim() });
          }}
        >
          <Input
            id={`${id}-webhook`}
            className="min-w-56 flex-1"
            value={webhook}
            autoComplete="off"
            spellCheck={false}
            placeholder={configured ? text.saved : "http://homeassistant.local:8123/api/webhook/…"}
            onChange={(event) => setWebhook(event.target.value)}
          />
          <Button
            type="submit"
            variant="outline"
            className={SETTINGS_BUTTON}
            disabled={!webhook.trim() || update.isPending}
          >
            {text.save}
          </Button>
          {configured && (
            <>
              <Button
                type="button"
                variant="outline"
                className={SETTINGS_BUTTON}
                disabled={test.isPending}
                onClick={() => test.mutate()}
              >
                {text.test}
              </Button>
              <Button
                type="button"
                variant="ghost"
                disabled={update.isPending}
                onClick={() => save({ [WEBHOOK_SETTING]: "" })}
              >
                {text.remove}
              </Button>
            </>
          )}
        </form>
      </div>
      <div className="px-4 py-4 sm:px-5">
        <h4 className="text-sm font-medium">{text.devices}</h4>
        <p className="text-muted-foreground mt-1 text-[13px]">
          {screens.isError
            ? text.devicesFailed
            : screens.data && rows.length === 0
              ? text.noDevices
              : text.devicesHelp}
        </p>
        <ul className="mt-2 max-h-80 overflow-y-auto">
          {rows.map((device) => (
            <li key={device.id} className="flex min-h-12 items-center justify-between gap-4 py-1.5">
              <span id={`${id}-${device.id}`} className="min-w-0 text-sm">
                <span className="block truncate">{device.name}</span>
                {device.detail && (
                  <span className="text-muted-foreground block truncate text-xs">
                    {device.detail}
                  </span>
                )}
              </span>
              <Switch
                aria-labelledby={`${id}-${device.id}`}
                checked={chosenIds.has(device.id)}
                disabled={update.isPending}
                onCheckedChange={(on) => choose(device, on)}
              />
            </li>
          ))}
        </ul>
      </div>
    </FieldGroup>
  );
}
