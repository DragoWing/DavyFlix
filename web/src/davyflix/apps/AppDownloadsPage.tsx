import { Link } from "react-router";
import { ArrowLeft } from "lucide-react";

import { AuthBackground } from "@/components/auth/AuthBackground";

import { AppDownloadCards } from "./AppDownloadCards";
import { useAppDownloadText } from "./appDownloads";

function PageHeader() {
  const text = useAppDownloadText();
  return (
    <header className="mb-6 max-w-2xl">
      <h1 className="text-2xl font-extrabold tracking-[-0.03em] sm:text-3xl">{text.pageTitle}</h1>
      <p className="text-muted-foreground mt-2 text-sm leading-relaxed">{text.pageIntro}</p>
    </header>
  );
}

/** DavyFlix fork: "Apps downloaden" inside the app (user menu). */
export function AppDownloadsPage() {
  return (
    <div className="mx-auto w-full max-w-6xl px-4 py-6 sm:px-6 lg:px-8">
      <PageHeader />
      <AppDownloadCards />
    </div>
  );
}

/**
 * DavyFlix fork: the same cards on a public page, /download, so the link can
 * be shared before someone has an account or signed in.
 */
export function PublicAppDownloadsPage() {
  const text = useAppDownloadText();
  return (
    <div className="auth-shell">
      <AuthBackground />
      <div className="relative z-[1] mx-auto w-full max-w-5xl py-6">
        <Link
          to="/"
          className="text-muted-foreground hover:text-foreground mb-6 inline-flex items-center gap-1.5 text-sm"
        >
          <ArrowLeft className="size-4" aria-hidden="true" />
          {text.back}
        </Link>
        <PageHeader />
        <AppDownloadCards />
      </div>
    </div>
  );
}
