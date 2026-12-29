import { appLanguage } from "@/lib/appLocale";

/** Shown when "Sync now" outlasts its request and goes on at the server. */
export function davyflixSyncRunningText() {
  return appLanguage().startsWith("nl")
    ? "De sync loopt door op de server en kan enkele minuten duren. Je mag deze pagina sluiten."
    : "The sync goes on at the server and can take a few minutes. You can close this page.";
}
