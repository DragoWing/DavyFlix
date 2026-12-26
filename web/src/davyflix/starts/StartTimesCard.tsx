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

function seconds(ms: number | undefined): string {
  if (ms === undefined) return "–";
  return `${(ms / 1000).toLocaleString("nl-NL", { minimumFractionDigits: 1, maximumFractionDigits: 1 })} s`;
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
                <TableHead>Stond klaar</TableHead>
                <TableHead className="text-end">Eerste beeld</TableHead>
                <TableHead className="text-end">Server</TableHead>
                <TableHead className="text-end">Streams zoeken</TableHead>
                <TableHead className="text-end">Link ophalen</TableHead>
                <TableHead className="text-end">Stream controleren</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {starts.slice(0, SHOWN).map((start) => (
                <TableRow key={start.attempt_id} className="tabular-nums">
                  <TableCell>
                    <div className="max-w-72 truncate font-medium">
                      {start.title || start.content_id}
                    </div>
                    <div className="text-muted-foreground text-xs">
                      {[start.client, dutchAgo(start.started_at)].filter(Boolean).join(" · ")}
                    </div>
                  </TableCell>
                  <TableCell>{start.prepared ? "Ja" : "Nee"}</TableCell>
                  <TableCell className="text-end font-semibold">
                    {seconds(start.first_frame_ms)}
                  </TableCell>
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
