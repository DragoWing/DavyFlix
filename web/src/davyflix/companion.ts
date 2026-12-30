import { useAppLanguage } from "@/i18n";

/**
 * The footer of a recap written from the episodes' descriptions alone, because
 * no subtitles could be read for them. It lives here because `src/locales/` is
 * overwritten on every upstream sync.
 */
export function useDescriptionsFooter(): string {
  return useAppLanguage().toLowerCase().startsWith("nl")
    ? "AI-samenvatting van de afleveringsbeschrijvingen; er zijn geen ondertitels gevonden."
    : "AI summary of the episode descriptions; no subtitles were found.";
}

/** True when nothing behind "Previously on" was read from subtitles. */
export function onlyDescriptions(items: { events?: unknown[] | null }[] | undefined): boolean {
  return items !== undefined && items.length > 0 && items.every((item) => !item.events?.length);
}
