import { useState, type ReactNode } from "react";
import QRCode from "react-qr-code";
import { Check, Copy, Download, Smartphone, Tv } from "lucide-react";

import { Button } from "@/components/ui/button";

import {
  APP_DOWNLOAD_ROUTE,
  displayLink,
  formatSize,
  shortAddress,
  shortUrl,
  useAppDownloadText,
  useDavyFlixApps,
  type AppDownloadText,
  type DavyFlixAppKind,
  type DavyFlixApps,
} from "./appDownloads";

/**
 * DavyFlix fork: the two download cards for the DavyFlix Android apps (TV and
 * phone/tablet). Used on the "Take DavyFlix with you" tour step, after an
 * invitation creates an account, and on the Apps page from the user menu.
 * `compact` fits them in the tour dialog.
 */
export function AppDownloadCards({
  compact = false,
  twoColumns = false,
}: {
  compact?: boolean;
  /** Side by side from the sm breakpoint, for narrow pages. */
  twoColumns?: boolean;
}) {
  const text = useAppDownloadText();
  const { data } = useDavyFlixApps();

  return (
    <div
      className={
        twoColumns
          ? "grid gap-3 sm:grid-cols-2"
          : compact
            ? "grid gap-3"
            : "grid gap-4 lg:grid-cols-2"
      }
    >
      <TvCard text={text} apps={data} compact={compact} />
      <PhoneCard text={text} apps={data} compact={compact} />
    </div>
  );
}

function CardShell({
  icon,
  title,
  devices,
  kind,
  text,
  apps,
  compact,
  children,
}: {
  icon: ReactNode;
  title: string;
  devices: string;
  kind: DavyFlixAppKind;
  text: AppDownloadText;
  apps: DavyFlixApps | undefined;
  compact: boolean;
  children?: ReactNode;
}) {
  const asset = kind === "tv" ? apps?.tv : apps?.phone;
  const meta = apps?.version
    ? [text.version(apps.version), formatSize(asset?.size)].filter(Boolean).join(" · ")
    : text.unavailable;

  return (
    <section
      className={`border-border bg-popover/80 relative overflow-hidden rounded-2xl border ${
        compact ? "p-4" : "p-5 sm:p-6"
      }`}
    >
      <div
        aria-hidden="true"
        className="bg-primary/15 pointer-events-none absolute -end-16 -top-16 size-40 rounded-full blur-3xl"
      />
      <div className="relative flex items-start gap-3">
        <div className="bg-primary/15 text-primary grid size-11 shrink-0 place-items-center rounded-xl">
          {icon}
        </div>
        <div className="min-w-0 flex-1">
          <h3 className="text-base leading-tight font-bold tracking-tight sm:text-lg">{title}</h3>
          <p className="text-muted-foreground mt-0.5 text-xs">{devices}</p>
        </div>
      </div>
      <div className="relative mt-4 flex flex-wrap items-center gap-x-3 gap-y-2">
        <Button asChild className="h-10 rounded-xl px-4 font-semibold">
          <a href={APP_DOWNLOAD_ROUTE[kind]}>
            <Download className="me-2 size-4" aria-hidden="true" />
            {text.downloadApk}
          </a>
        </Button>
        <span className="text-muted-foreground text-xs">{meta}</span>
      </div>
      {children && <div className="relative mt-4">{children}</div>}
    </section>
  );
}

function TvCard({
  text,
  apps,
  compact,
}: {
  text: AppDownloadText;
  apps: DavyFlixApps | undefined;
  compact: boolean;
}) {
  const code = apps?.downloader_code;
  const short = apps?.tv_short_url;
  return (
    <CardShell
      icon={<Tv className="size-5" aria-hidden="true" />}
      title={text.tvTitle}
      devices={text.tvDevices}
      kind="tv"
      text={text}
      apps={apps}
      compact={compact}
    >
      <p className="text-foreground text-sm font-semibold">{text.tvStepsTitle}</p>
      <ol className="text-muted-foreground mt-2 list-decimal space-y-2 ps-5 text-sm leading-relaxed">
        <li>{text.tvStep1}</li>
        <li>
          {text.tvStep2}
          <div className="mt-1.5 flex flex-wrap items-center gap-2">
            <TypeIt value={shortAddress("tv")} text={text} />
          </div>
          {code && (
            <div className="mt-2 flex flex-wrap items-center gap-2">
              <span>{text.tvStepCode}</span>
              <TypeIt value={code} text={text} />
            </div>
          )}
          {short && (
            <div className="mt-2 flex flex-wrap items-center gap-2">
              <span>{text.tvStepShort}</span>
              <TypeIt value={displayLink(short)} text={text} />
            </div>
          )}
        </li>
        <li>{text.tvStep3}</li>
      </ol>
    </CardShell>
  );
}

function PhoneCard({
  text,
  apps,
  compact,
}: {
  text: AppDownloadText;
  apps: DavyFlixApps | undefined;
  compact: boolean;
}) {
  return (
    <CardShell
      icon={<Smartphone className="size-5" aria-hidden="true" />}
      title={text.phoneTitle}
      devices={text.phoneDevices}
      kind="phone"
      text={text}
      apps={apps}
      compact={compact}
    >
      <div className="flex items-center gap-4">
        <div className="hidden shrink-0 rounded-xl bg-white p-2 sm:block">
          <QRCode value={shortUrl("phone")} size={compact ? 84 : 112} />
        </div>
        <div className="text-muted-foreground min-w-0 space-y-2 text-sm leading-relaxed">
          <div className="flex flex-wrap items-center gap-2">
            <span className="hidden sm:inline">{text.phoneScan}</span>
            <span className="sm:hidden">{text.phoneOpen}</span>
            <TypeIt value={shortAddress("phone")} text={text} />
          </div>
          <p>{text.phoneInstall}</p>
        </div>
      </div>
    </CardShell>
  );
}

/** A value to type on the TV, with a copy button. */
function TypeIt({ value, text }: { value: string; text: AppDownloadText }) {
  const [copied, setCopied] = useState(false);
  const canCopy = typeof navigator !== "undefined" && Boolean(navigator.clipboard);

  async function copy() {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      // Copying is a convenience; the value stays visible.
    }
  }

  return (
    <span className="inline-flex max-w-full items-center gap-1">
      <code className="bg-secondary text-foreground rounded-lg px-2.5 py-1 font-mono text-sm font-semibold break-all">
        {value}
      </code>
      {canCopy && (
        <button
          type="button"
          onClick={() => void copy()}
          className="text-muted-foreground hover:text-foreground hover:bg-secondary focus-visible:ring-ring grid size-7 place-items-center rounded-md transition-colors focus-visible:ring-2 focus-visible:outline-none"
          aria-label={copied ? text.copied : text.copy}
          title={copied ? text.copied : text.copy}
        >
          {copied ? (
            <Check className="size-3.5" aria-hidden="true" />
          ) : (
            <Copy className="size-3.5" aria-hidden="true" />
          )}
        </button>
      )}
    </span>
  );
}
