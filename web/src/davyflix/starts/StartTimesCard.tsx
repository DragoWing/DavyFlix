import { useQuery } from "@tanstack/react-query";

import { v2, type V2Result } from "@/api/v2/request";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { dutchAgo } from "@/davyflix/presence/adminPresence";
import { useAuth } from "@/hooks/useAuth";

/**
 * DavyFlix fork: how long the latest films and episodes took to start and where
 * that time went (Admin → Insights → Playback). Dutch, like the other DavyFlix
 * admin texts.
 */
type Start = V2Result<"GET /api/v2/admin/davyflix/start-times">["items"][number];

const SHOWN = 20;

const DELIVERIES: Record<string, string> = {
  original_http: "Direct play",
  server_remux_hls: "Remux",
  server_remux_progressive: "Remux",
  server_transcode_hls: "Transcode",
};

/** The stages of the server's log line; one without a name here shows its own. */
const STEPS: Record<string, string> = {
  file_load_probe: "stream kiezen en controleren",
  planner_settings: "instellingen lezen",
  audio_capabilities: "geluid kiezen",
  planning: "afspeelplan maken",
  post_plan_recovery: "andere versie proberen",
  session_transport_commit: "beeld klaarzetten",
  transport_anchor: "hervatpunt zoeken",
  transport_upstream: "bron opnieuw openen",
  transport_queue: "wachten op vorige start",
  transport_route: "server kiezen",
  transport_spawn: "FFmpeg starten",
  transport_readiness: "wachten op eerste beeld van FFmpeg",
  transport_remote_ready: "wachten op transcode-server",
  transport_capability: "GPU controleren",
  transport_manifest: "wachten op eerste beeld van FFmpeg",
  response_ready: "opnieuw proberen",
  check_answer: "controle: wachten op de link van de provider",
  check_head: "controle: begin van de film lezen",
  check_tracks: "controle: sporen lezen",
};

function delivery(start: Start): string {
  if (!start.delivery) {
    return start.decision_reason
      ? `Niet gestart: ${start.decision_reason.replaceAll("_", " ")}`
      : "";
  }
  const name = DELIVERIES[start.delivery] ?? start.delivery;
  return [name, start.video, start.decision_reason?.replaceAll("_", " ")]
    .filter(Boolean)
    .join(", ");
}

const PREPARE: Record<Start["preparation"][number]["stage"], string> = {
  asked: "pagina geopend",
  started: "begonnen",
  listed: "streams gezocht",
  checked: "bekende versie gecontroleerd",
  ready: "klaar",
  failed: "mislukt",
  no_budget: "overgeslagen, te veel zoekopdrachten",
};

/** Why preparing failed; a reason without a name here shows its own. */
const NOT_PREPARED: Record<string, string> = {
  listing_failed: "geen antwoord op de zoekopdracht",
  probe_failed: "stream niet te lezen",
  probe_incomplete: "stream niet helemaal te lezen",
  recently_failed: "stream lukte net ook niet",
  gate_busy: "te druk met andere streams",
  no_exact_candidate: "geen stream gevonden",
  no_default_version: "geen versie gevonden",
  budget_expired: "duurde te lang",
};

/** How far the server got with this title before the viewer pressed Play. */
function preparation(start: Start): string {
  if (start.preparation.length === 0) return "niet gebeurd";
  return start.preparation
    .map((step) => {
      const other = step.other_version ? " (andere versie)" : "";
      const why = step.reason ? ` (${NOT_PREPARED[step.reason] ?? step.reason})` : "";
      return `${PREPARE[step.stage]}${other}${why} ${seconds(step.before_ms)}`;
    })
    .join(", ");
}

/** Why a version the device can't play as it is was converted or replaced. */
function versionSearch(search: NonNullable<Start["version_search"]>): string {
  if (search.picked) return "Zelf gekozen versie, dus geen andere gezocht";
  return `Andere versies: ${search.listed}, waarvan ${search.eligible} even goed en ${search.opened} geprobeerd`;
}

type CheckedVersion = NonNullable<Start["version_search"]>["checked"][number];

const CHECK_RESULT: Record<CheckedVersion["result"], string> = {
  plays: "speelt zonder omzetten",
  converts: "moet ook worden omgezet",
  unplayable: "speelt niet op dit apparaat",
  lacks_subtitle: "mist de gekozen ondertitel",
  worse: "andere audiotaal of resolutie",
  unavailable: "niet te openen",
};

function checkedVersion(version: CheckedVersion): string {
  const name = [version.video, gigabytes(version.size_bytes)].filter(Boolean).join(", ");
  return `${name || "Onbekend"}: ${CHECK_RESULT[version.result]}${version.detail ? ` (${version.detail})` : ""}`;
}

function steps(start: Start): string {
  return start.steps
    .map((step) => `${STEPS[step.name] ?? step.name} ${seconds(step.ms)}`)
    .join(", ");
}

/** What the player read first, and how long each part took to come. */
function requests(start: Start): string {
  return start.requests
    .map((request) => {
      const after = seconds(request.after_ms);
      const wait =
        request.wait_ms === undefined
          ? "geen antwoord"
          : `antwoord ${seconds(request.wait_ms)}${request.resolve_ms >= 100 ? ` (server ${seconds(request.resolve_ms)})` : ""}`;
      return `${place(request.range)} na ${after}, ${wait}`;
    })
    .join("; ");
}

function place(range: string | undefined): string {
  const from = range?.match(/^bytes=(\d*)-/)?.[1];
  if (from === "") return "einde";
  const bytes = Number(from ?? 0);
  return bytes === 0 ? "begin" : `op ${gigabytes(bytes)}`;
}

function seconds(ms: number | undefined): string {
  if (ms === undefined) return "–";
  return `${(ms / 1000).toLocaleString("nl-NL", { minimumFractionDigits: 1, maximumFractionDigits: 1 })} s`;
}

function gigabytes(bytes: number | undefined): string {
  if (!bytes) return "";
  return `${(bytes / 1e9).toLocaleString("nl-NL", { maximumFractionDigits: 2 })} GB`;
}

function median(starts: Start[]): number | undefined {
  const values = starts
    .flatMap((start) => (start.first_frame_ms === undefined ? [] : [start.first_frame_ms]))
    .sort((a, b) => a - b);
  return values[Math.floor(values.length / 2)];
}

export function StartTimesCard() {
  const { user } = useAuth();
  const { data } = useQuery({
    queryKey: ["davyflix", "start-times", user?.id ?? 0],
    queryFn: ({ signal }) => v2("GET /api/v2/admin/davyflix/start-times", { signal }),
    enabled: Boolean(user),
    refetchInterval: 15_000,
    refetchIntervalInBackground: false,
  });
  const starts = data?.items ?? [];
  const prepared = median(starts.filter((start) => start.prepared));
  const cold = median(starts.filter((start) => !start.prepared));

  return (
    <Card className="surface-panel mt-5 rounded-2xl border-0">
      <CardHeader className="space-y-0.5">
        <CardTitle className="text-sm font-bold">Starttijd per titel</CardTitle>
        <p className="text-muted-foreground text-xs">
          {`Van Afspelen tot het eerste beeld, sinds de laatste herstart van de server. Mediaan: ${seconds(prepared)} als de titel klaarstond, ${seconds(cold)} als dat niet zo was.`}
        </p>
      </CardHeader>
      <CardContent>
        {starts.length === 0 ? (
          <p className="text-muted-foreground text-sm">Er is nog niets gestart.</p>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Titel</TableHead>
                <TableHead className="text-end">Eerste beeld</TableHead>
                <TableHead>Stond klaar</TableHead>
                <TableHead className="text-end">Server</TableHead>
                <TableHead className="text-end">Streams zoeken</TableHead>
                <TableHead className="text-end">Link ophalen</TableHead>
                <TableHead className="text-end">Stream controleren</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {starts.slice(0, SHOWN).map((start) => (
                <TableRow key={start.attempt_id} className="tabular-nums">
                  <TableCell className="whitespace-normal">
                    <div className="w-36 sm:w-96">
                      <div className="font-medium">{start.title || start.content_id}</div>
                      {start.version ? (
                        <div className="text-xs break-all">{start.version}</div>
                      ) : null}
                      <div className="text-muted-foreground text-xs">
                        {[start.resolution, gigabytes(start.size_bytes)]
                          .filter(Boolean)
                          .join(" · ")}
                      </div>
                      <div className="text-muted-foreground text-xs">
                        {[start.live && "Live", start.client, dutchAgo(start.started_at)]
                          .filter(Boolean)
                          .join(" · ")}
                      </div>
                      <div className="text-xs">{delivery(start)}</div>
                      {start.version_search ? (
                        <div className="text-xs">
                          {versionSearch(start.version_search)}
                          <ul className="text-muted-foreground">
                            {start.version_search.checked.map((version, i) => (
                              <li key={i}>{checkedVersion(version)}</li>
                            ))}
                          </ul>
                        </div>
                      ) : null}
                      {/* A phone has no room for the columns on the right. */}
                      <div className="text-xs sm:hidden">
                        {`Server ${seconds(start.server_ms)}: zoeken ${seconds(start.listing_ms)}, link ${seconds(start.link_ms)}, controleren ${seconds(start.probe_ms)}`}
                      </div>
                      {start.steps.length > 0 ? (
                        <div className="text-muted-foreground text-xs">{`Stappen: ${steps(start)}`}</div>
                      ) : null}
                      <div className="text-muted-foreground text-xs">{`Klaarzetten, tijd vóór Afspelen: ${preparation(start)}`}</div>
                      {start.requests.length > 0 ? (
                        <div className="text-muted-foreground text-xs">{`Film ophalen: ${requests(start)}`}</div>
                      ) : null}
                    </div>
                  </TableCell>
                  <TableCell className="text-end font-semibold">
                    {seconds(start.first_frame_ms)}
                  </TableCell>
                  <TableCell>{start.prepared ? "Ja" : "Nee"}</TableCell>
                  <TableCell className="text-end">{seconds(start.server_ms)}</TableCell>
                  <TableCell className="text-end">{seconds(start.listing_ms)}</TableCell>
                  <TableCell className="text-end">{seconds(start.link_ms)}</TableCell>
                  <TableCell className="text-end">{seconds(start.probe_ms)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </CardContent>
    </Card>
  );
}
