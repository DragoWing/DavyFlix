import { FieldGroup } from "@/pages/admin-settings/FieldGroup";
import { SettingField } from "@/pages/admin-settings/SettingField";

import {
  APP_DOWNLOAD_SETTING_KEYS,
  DOWNLOADER_CODE_SETTING,
  TV_SHORT_URL_SETTING,
  useAppDownloadText,
} from "./appDownloads";

interface AppDownloadsForm {
  getValue: (key: string) => string;
  setValue: (key: string, value: string) => void;
  isDirty: (key: string) => boolean;
}

/**
 * DavyFlix fork: Admin → General → DavyFlix apps. Optional extras for the
 * Android TV download card; <server>/tv works without them. Saved by the
 * page's SaveBar like the other fields.
 */
export function AppDownloadsAdminFields({ form }: { form: AppDownloadsForm }) {
  const text = useAppDownloadText();
  const server = window.location.host;
  return (
    <FieldGroup
      label={text.adminGroup}
      dirty={APP_DOWNLOAD_SETTING_KEYS.some((key) => form.isDirty(key))}
    >
      <SettingField
        label={text.adminCodeLabel}
        dirty={form.isDirty(DOWNLOADER_CODE_SETTING)}
        description={text.adminCodeDescription.replaceAll("<server>", server)}
        hint="123456"
        value={form.getValue(DOWNLOADER_CODE_SETTING)}
        onChange={(v) => form.setValue(DOWNLOADER_CODE_SETTING, v)}
      />
      <SettingField
        label={text.adminShortLabel}
        dirty={form.isDirty(TV_SHORT_URL_SETTING)}
        description={text.adminShortDescription.replaceAll("<server>", server)}
        hint="https://aftv.news/123456"
        value={form.getValue(TV_SHORT_URL_SETTING)}
        onChange={(v) => form.setValue(TV_SHORT_URL_SETTING, v)}
      />
    </FieldGroup>
  );
}
