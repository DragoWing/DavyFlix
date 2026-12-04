import { useCallback, useState } from "react";
import { Copy, KeyRound } from "lucide-react";
import { toast } from "sonner";

import type { StreamNode } from "@/api/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useIssueNodeKey, useUpdateNode } from "@/hooks/queries/admin/nodes";
import { useAppLanguage } from "@/i18n";

/**
 * DavyFlix fork: light transcode nodes. A transcode node with a key issued
 * here runs with only SILO_CORE_URL and SILO_NODE_KEY: no database, Redis or
 * secret key. The shared catalogs in `src/locales/` are overwritten on every
 * sync, so this text lives here, in Dutch and English.
 */
const en = {
  light: "Light node",
  legacy: "Database node",
  lightHint: "Runs with only the main server's address and its own key.",
  legacyHint:
    "No node key yet: this node reads the database and the shared secret. Generate a key to run it as a light node.",
  sources: "Sources",
  sourceLocal: "Own library mount",
  sourceCore: "Stream from the main server",
  sourceHint: "Virtual (AIOStreams) streams always come through the main server.",
  generate: "Generate key",
  replace: "Replace key",
  replaceTitle: "Replace the node key?",
  replaceDescription:
    "{name} stops working with its current key at once: its running streams fail until it restarts with the new key. Drain the node first to avoid that.",
  replaceConfirm: "Replace key",
  keyTitle: "Key for {name}",
  keyDescription:
    "Start the node with these settings. The key is shown only now; generate a new one if you lose it.",
  copy: "Copy",
  copied: "Copied",
  done: "Done",
  failed: "The key could not be generated.",
  saved: "Source access saved.",
} as const;

type Key = keyof typeof en;

const nl: Record<Key, string> = {
  light: "Lichte node",
  legacy: "Database-node",
  lightHint: "Draait met alleen het adres van de hoofdserver en een eigen sleutel.",
  legacyHint:
    "Nog geen node-sleutel: deze node leest de database en de gedeelde geheime sleutel. Maak een sleutel om hem als lichte node te draaien.",
  sources: "Bronnen",
  sourceLocal: "Eigen mediamap",
  sourceCore: "Streamen vanaf de hoofdserver",
  sourceHint: "Virtuele (AIOStreams-)streams komen altijd via de hoofdserver.",
  generate: "Sleutel maken",
  replace: "Sleutel vervangen",
  replaceTitle: "Node-sleutel vervangen?",
  replaceDescription:
    "{name} werkt meteen niet meer met de huidige sleutel: lopende streams stoppen tot de node opnieuw start met de nieuwe sleutel. Zet de node eerst op pauze (drain) om dat te voorkomen.",
  replaceConfirm: "Sleutel vervangen",
  keyTitle: "Sleutel voor {name}",
  keyDescription:
    "Start de node met deze instellingen. De sleutel is alleen nu zichtbaar; maak een nieuwe als je hem kwijtraakt.",
  copy: "Kopiëren",
  copied: "Gekopieerd",
  done: "Klaar",
  failed: "De sleutel kon niet worden gemaakt.",
  saved: "Bron-toegang opgeslagen.",
};

function useNodeKeyText() {
  const language = useAppLanguage();
  const dutch = language.toLowerCase().startsWith("nl");
  return useCallback(
    (key: Key, values?: Record<string, string>) =>
      (dutch ? nl : en)[key].replace(
        /\{(\w+)\}/g,
        (match, name: string) => values?.[name] ?? match,
      ),
    [dutch],
  );
}

/** The settings a light node starts with, for the key dialog. */
function lightNodeEnv(coreURL: string, key: string): string {
  return ["MODE=transcode", `SILO_CORE_URL=${coreURL}`, `SILO_NODE_KEY=${key}`].join("\n");
}

/** Light-node status, source access and key actions of one transcode node. */
export function DavyFlixLightNodePanel({ node }: { node: StreamNode }) {
  const text = useNodeKeyText();
  const issue = useIssueNodeKey();
  const update = useUpdateNode();
  const [confirmReplace, setConfirmReplace] = useState(false);
  const [revealed, setRevealed] = useState<string | null>(null);
  if (node.type !== "transcode") return null;
  const keyed = node.key_issued === true;
  const sourceAccess = node.source_access === "core" ? "core" : "local";
  const coreURL = typeof window === "undefined" ? "" : window.location.origin;
  const envText = revealed ? lightNodeEnv(coreURL, revealed) : "";

  const generate = () => {
    issue.reset();
    issue.mutate(node, (key) => setRevealed(key));
  };

  return (
    <div className="border-border/50 mt-4 flex flex-wrap items-center gap-x-4 gap-y-2 border-t pt-3 text-xs">
      <Badge variant={keyed ? "default" : "outline"} className="font-normal">
        <KeyRound className="me-1 h-3 w-3" aria-hidden="true" />
        {keyed ? text("light") : text("legacy")}
      </Badge>
      <span className="text-muted-foreground min-w-0 flex-1">
        {keyed ? text("lightHint") : text("legacyHint")}
      </span>
      {keyed && (
        <span className="flex items-center gap-2">
          <span className="text-muted-foreground">{text("sources")}</span>
          <Select
            value={sourceAccess}
            disabled={update.isPending}
            onValueChange={(value) =>
              update.mutate(
                { node, body: { source_access: value as "local" | "core" } },
                { onSuccess: () => toast.success(text("saved")) },
              )
            }
          >
            <SelectTrigger className="h-7 w-[220px] text-xs" title={text("sourceHint")}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="local">{text("sourceLocal")}</SelectItem>
              <SelectItem value="core">{text("sourceCore")}</SelectItem>
            </SelectContent>
          </Select>
        </span>
      )}
      <Button
        variant="outline"
        size="sm"
        className="h-7 text-xs"
        disabled={issue.isPending}
        onClick={() => (keyed ? setConfirmReplace(true) : generate())}
      >
        {keyed ? text("replace") : text("generate")}
      </Button>
      {issue.error && !revealed && <span className="text-destructive">{text("failed")}</span>}

      <ConfirmDialog
        open={confirmReplace}
        onOpenChange={setConfirmReplace}
        title={text("replaceTitle")}
        description={text("replaceDescription", { name: node.name })}
        confirmLabel={text("replaceConfirm")}
        variant="destructive"
        onConfirm={() => {
          setConfirmReplace(false);
          generate();
        }}
      />

      <Dialog
        open={revealed !== null}
        onOpenChange={(open) => {
          if (!open) setRevealed(null);
        }}
      >
        <DialogContent className="sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>{text("keyTitle", { name: node.name })}</DialogTitle>
            <DialogDescription>{text("keyDescription")}</DialogDescription>
          </DialogHeader>
          <pre className="bg-muted overflow-x-auto rounded-md p-3 font-mono text-xs break-all whitespace-pre-wrap select-all">
            {envText}
          </pre>
          <DialogFooter>
            <Button
              variant="outline"
              onClick={() => {
                void navigator.clipboard
                  ?.writeText(envText)
                  .then(() => toast.success(text("copied")));
              }}
            >
              <Copy className="me-1 h-3.5 w-3.5" aria-hidden="true" />
              {text("copy")}
            </Button>
            <Button onClick={() => setRevealed(null)}>{text("done")}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
