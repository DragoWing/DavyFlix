import { useAppLanguage } from "@/i18n";
import { SETTING_DEFINITIONS, SETTING_KEYS } from "@/lib/settingsContract";
import { FieldGroup } from "@/pages/admin-settings/FieldGroup";
import { SettingField } from "@/pages/admin-settings/SettingField";

import { BUFFERING_DEFAULT_KEY } from "./bufferingDefault";

const CONTRACT_DEFAULT = String(
  SETTING_DEFINITIONS[SETTING_KEYS.PLAYBACK_BUFFERING_QUALITY_MODE].defaultValue,
);

interface BufferingForm {
  getValue: (key: string) => string;
  setValue: (key: string, value: string) => void;
}

/** The stored default is JSON text; unset or unreadable means the contract's. */
function parseMode(raw: string): string {
  try {
    const value: unknown = JSON.parse(raw);
    return typeof value === "string" ? value : CONTRACT_DEFAULT;
  } catch {
    return CONTRACT_DEFAULT;
  }
}

/**
 * DavyFlix: Admin → Playback, what every profile does when playback keeps
 * buffering. With AIOStreams, lowering the quality usually means another
 * release. A profile that chose its own mode keeps it.
 */
export function BufferingDefaultAdminField({ form }: { form: BufferingForm }) {
  const dutch = useAppLanguage().toLowerCase().startsWith("nl");
  return (
    <FieldGroup label={dutch ? "Bufferen" : "Buffering"}>
      <SettingField
        label={dutch ? "Kwaliteit verlagen bij bufferen" : "Lower quality when buffering"}
        type="select"
        description={
          dutch
            ? "Standaard voor alle profielen. Bij Nooit blijft dezelfde stream spelen als een video buffert. Een profiel dat zelf iets koos bij Instellingen → Afspelen houdt die keuze."
            : "Default for every profile. With Never, the same stream keeps playing when a video buffers. A profile that chose its own mode under Settings → Playback keeps it."
        }
        options={[
          { value: "never", label: dutch ? "Nooit" : "Never" },
          { value: "ask", label: dutch ? "Eerst vragen" : "Ask first" },
          { value: "always", label: dutch ? "Automatisch" : "Automatically" },
        ]}
        value={parseMode(form.getValue(BUFFERING_DEFAULT_KEY))}
        onChange={(value) => form.setValue(BUFFERING_DEFAULT_KEY, JSON.stringify(value))}
      />
    </FieldGroup>
  );
}
