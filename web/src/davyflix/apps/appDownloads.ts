import { useQuery } from "@tanstack/react-query";

import { v2, type V2Result } from "@/api/v2/request";
import { useAppLanguage } from "@/i18n";

/**
 * DavyFlix fork: downloads for the DavyFlix Android apps. The server reads the
 * newest GitHub release (internal/davyflixapps) and serves short routes that
 * redirect to the APK: /app (= /download/phone) and /tv (= /download/tv). The
 * cards show those routes on the host this page was opened on, so no server
 * address is stored anywhere.
 */
export type DavyFlixApps = V2Result<"GET /api/v2/davyflix/apps">;
export type DavyFlixAppKind = "phone" | "tv";

export const APP_DOWNLOAD_ROUTE: Record<DavyFlixAppKind, string> = {
  phone: "/download/phone",
  tv: "/download/tv",
};
export const APP_SHORT_ROUTE: Record<DavyFlixAppKind, string> = {
  phone: "/app",
  tv: "/tv",
};

/** The in-app page with the download cards (user menu). */
export const APPS_PAGE_ROUTE = "/apps";

export function useDavyFlixApps() {
  return useQuery({
    queryKey: ["davyflix", "apps"],
    queryFn: ({ signal }) => v2("GET /api/v2/davyflix/apps", { signal }),
    staleTime: 10 * 60_000,
    retry: 1,
  });
}

/** "davyflix.example/tv": what to type, without the scheme. */
export function shortAddress(kind: DavyFlixAppKind): string {
  return `${window.location.host}${APP_SHORT_ROUTE[kind]}`;
}

/** The full short URL, for the QR code. */
export function shortUrl(kind: DavyFlixAppKind): string {
  return `${window.location.origin}${APP_SHORT_ROUTE[kind]}`;
}

/** "45 MB". */
export function formatSize(bytes: number | undefined): string {
  if (!bytes || bytes <= 0) return "";
  return `${Math.round(bytes / (1024 * 1024))} MB`;
}

/** A short link shown without its scheme: "aftv.news/123456". */
export function displayLink(url: string): string {
  return url.replace(/^https?:\/\//, "");
}

const TEXT = {
  nl: {
    menuLabel: "Apps downloaden",
    pageTitle: "DavyFlix-apps downloaden",
    pageIntro:
      "Kijk DavyFlix op je tv, telefoon of tablet. Log in met hetzelfde account; je profiel, Watchlist en voortgang gaan mee. De apps werken zichzelf bij.",
    back: "Terug naar DavyFlix",
    tvTitle: "DavyFlix voor Android TV",
    tvDevices: "NVIDIA Shield · Google TV · Chromecast met Google TV",
    phoneTitle: "DavyFlix voor Android telefoon / tablet",
    phoneDevices: "Android-telefoons en -tablets",
    downloadApk: "Download APK",
    version: (version: string) => `Versie ${version}`,
    unavailable: "Nieuwste versie van GitHub",
    tvStepsTitle: "Installeren met de Downloader-app",
    tvStep1:
      "Installeer op je tv de gratis app Downloader (van AFTVnews) uit de Google Play Store.",
    tvStep2: "Open Downloader en typ in het adresveld:",
    tvStepCode: "Of typ de Downloader-code:",
    tvStepShort: "Of gebruik de korte link:",
    tvStep3:
      "Kies Installeren. Sta de eerste keer 'Onbekende apps installeren' toe voor Downloader.",
    phoneScan: "Scan met je telefoon of open",
    phoneOpen: "Of open op je telefoon",
    phoneInstall:
      "Open het gedownloade bestand en sta 'Installeren uit deze bron' toe voor je browser.",
    copy: "Kopiëren",
    copied: "Gekopieerd",
    adminGroup: "DavyFlix-apps",
    adminCodeLabel: "Downloader-code (optioneel)",
    adminCodeDescription:
      "Code uit de Downloader-app (AFTVnews) die naar de tv-APK wijst. Maak hem op aftv.news met de link <server>/tv. De downloadkaart toont hem naast <server>/tv.",
    adminShortLabel: "Korte link voor de tv-app (optioneel)",
    adminShortDescription:
      "Een korte link (aftv.news, bit.ly, ...) naar <server>/tv, die makkelijker te typen is op een afstandsbediening.",
  },
  en: {
    menuLabel: "Download apps",
    pageTitle: "Download the DavyFlix apps",
    pageIntro:
      "Watch DavyFlix on your TV, phone, or tablet. Sign in with the same account; your profile, Watchlist, and progress come along. The apps update themselves.",
    back: "Back to DavyFlix",
    tvTitle: "DavyFlix for Android TV",
    tvDevices: "NVIDIA Shield · Google TV · Chromecast with Google TV",
    phoneTitle: "DavyFlix for Android phone / tablet",
    phoneDevices: "Android phones and tablets",
    downloadApk: "Download APK",
    version: (version: string) => `Version ${version}`,
    unavailable: "Newest version from GitHub",
    tvStepsTitle: "Install with the Downloader app",
    tvStep1:
      "On your TV, install the free Downloader app (by AFTVnews) from the Google Play Store.",
    tvStep2: "Open Downloader and type in the address field:",
    tvStepCode: "Or type the Downloader code:",
    tvStepShort: "Or use the short link:",
    tvStep3: "Choose Install. The first time, allow Downloader to install unknown apps.",
    phoneScan: "Scan with your phone or open",
    phoneOpen: "Or open on your phone",
    phoneInstall: "Open the downloaded file and allow your browser to install apps.",
    copy: "Copy",
    copied: "Copied",
    adminGroup: "DavyFlix apps",
    adminCodeLabel: "Downloader code (optional)",
    adminCodeDescription:
      "A Downloader app (AFTVnews) code pointing at the TV APK. Create it on aftv.news with the link <server>/tv. The download card shows it next to <server>/tv.",
    adminShortLabel: "Short link for the TV app (optional)",
    adminShortDescription:
      "A short link (aftv.news, bit.ly, ...) to <server>/tv that is easier to type with a remote.",
  },
};

export type AppDownloadText = (typeof TEXT)["nl"];

/** Texts in Dutch or English, following the app language. */
export function useAppDownloadText(): AppDownloadText {
  const dutch = useAppLanguage().toLowerCase().startsWith("nl");
  return dutch ? TEXT.nl : TEXT.en;
}

export const DOWNLOADER_CODE_SETTING = "branding.davyflix_downloader_code";
export const TV_SHORT_URL_SETTING = "branding.davyflix_tv_short_url";

export const APP_DOWNLOAD_SETTING_KEYS = [DOWNLOADER_CODE_SETTING, TV_SHORT_URL_SETTING];
