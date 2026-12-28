import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useLocation, useNavigate } from "react-router";

import { captureProfileRequestContext } from "@/api/client";
import { v2 } from "@/api/v2/request";
import { Button } from "@/components/ui/button";
import { themeKeys } from "@/hooks/queries/keys";
import { useAuth } from "@/hooks/useAuth";
import { useAppLanguage } from "@/i18n";

/**
 * DavyFlix fork: covers the test server for a profile that is not a beta
 * tester. The account may sign in there because of another profile, but this
 * one belongs on the normal address. Only the test server answers `blocked`.
 */
export function BetaProfileNotice() {
  const { user, profile, logout } = useAuth();
  const dutch = useAppLanguage().toLowerCase().startsWith("nl");
  const navigate = useNavigate();
  const { pathname } = useLocation();
  // Reads the response BrandingProvider loads, without asking for it, so the
  // normal server gets no extra request. A server never stops being the test
  // server, so the answer outlives a cleared cache (another account).
  const { data: branding } = useQuery({
    queryKey: themeKeys.branding(),
    queryFn: () => v2("GET /api/v2/theme/branding"),
    enabled: false,
  });
  const [testServer, setTestServer] = useState(false);
  if (branding?.davyflix_test_server && !testServer) setTestServer(true);
  const { data } = useQuery({
    queryKey: ["davyflix", "beta", user?.id, profile?.id],
    queryFn: ({ signal }) =>
      v2("GET /api/v2/davyflix/beta", {
        profileContext: captureProfileRequestContext() ?? undefined,
        signal,
      }),
    enabled: Boolean(testServer && user && profile),
    retry: false,
    staleTime: 5 * 60_000,
  });

  if (!data?.blocked || !profile || pathname.startsWith("/profiles")) return null;
  return (
    <div
      role="alertdialog"
      aria-modal="true"
      aria-labelledby="davyflix-beta-notice"
      className="bg-background fixed inset-0 z-[200] flex flex-col items-center justify-center gap-4 p-6 text-center"
    >
      <h1 id="davyflix-beta-notice" className="text-2xl font-semibold">
        {dutch ? "Dit is de beta van DavyFlix" : "This is the DavyFlix beta"}
      </h1>
      <p className="text-muted-foreground max-w-md">
        {dutch
          ? `${profile.name} gebruikt de gewone DavyFlix. Open het gewone adres, of kies een profiel dat Beta Tester is.`
          : `${profile.name} uses the normal DavyFlix. Open the normal address, or choose a profile that is a Beta Tester.`}
      </p>
      <div className="flex gap-3">
        <Button autoFocus onClick={() => navigate("/profiles")}>
          {dutch ? "Ander profiel kiezen" : "Choose another profile"}
        </Button>
        <Button variant="outline" onClick={() => void logout()}>
          {dutch ? "Uitloggen" : "Sign out"}
        </Button>
      </div>
    </div>
  );
}
