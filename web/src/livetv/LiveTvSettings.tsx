import { useId, useState, type SubmitEvent } from "react";
import { Link, useSearchParams } from "react-router";
import { CheckCircle2, Loader2, Trash2, XCircle } from "lucide-react";
import { toast } from "sonner";

import { v2ErrorText } from "@/api/v2/request";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { PageHeader } from "@/components/page/PageHeader";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useIsActingAdmin } from "@/hooks/useIsActingAdmin";
import { cn } from "@/lib/utils";

import {
  useDeleteIptvSource,
  useIptvSource,
  useSaveIptvSource,
  useTestIptvSource,
  type IptvSource,
  type IptvSourceUpdate,
  type IptvTestResult,
} from "./api";
import { LiveAccess } from "./LiveAccess";
import { LiveChannels } from "./LiveChannels";
import { useLiveTvText } from "./messages";
import { formatDate } from "./time";

type Kind = "xtream" | "m3u";

interface FormState {
  kind: Kind;
  serverUrl: string;
  username: string;
  password: string;
  m3uUrl: string;
  xmltvUrl: string;
  clearXmltv: boolean;
}

function initialForm(source: IptvSource | undefined): FormState {
  return {
    kind: source?.kind === "m3u" ? "m3u" : "xtream",
    serverUrl: source?.server_url ?? "",
    username: source?.username ?? "",
    password: "",
    m3uUrl: "",
    xmltvUrl: "",
    clearXmltv: false,
  };
}

/**
 * The update body: secrets left empty are omitted so the stored ones stay,
 * which lets a profile change its server address without retyping the
 * password.
 */
function toBody(form: FormState): IptvSourceUpdate {
  const body: IptvSourceUpdate = { kind: form.kind };
  if (form.kind === "xtream") {
    body.server_url = form.serverUrl.trim();
    body.username = form.username.trim();
    if (form.password !== "") body.password = form.password;
  } else if (form.m3uUrl.trim() !== "") {
    body.m3u_url = form.m3uUrl.trim();
  }
  if (form.xmltvUrl.trim() !== "") {
    body.xmltv_url = form.xmltvUrl.trim();
  } else if (form.clearXmltv) {
    body.xmltv_url = "";
  }
  return body;
}

const TABS = ["source", "channels", "access"] as const;
type Tab = (typeof TABS)[number];

/**
 * DavyFlix fork: Settings → Live. Every profile manages its own IPTV login
 * here; an admin also builds the DavyFlix Live channels and sets who sees what.
 */
export default function LiveTvSettings() {
  const text = useLiveTvText();
  const isAdmin = useIsActingAdmin();
  const [params, setParams] = useSearchParams();
  const wanted = params.get("tab") as Tab | null;
  const tab: Tab = isAdmin && wanted && TABS.includes(wanted) ? wanted : "source";

  return (
    <div className="space-y-6">
      <PageHeader
        title={text("settings.title")}
        subtitle={tab === "source" ? text("settings.subtitle") : undefined}
      />
      {isAdmin ? (
        <div role="tablist" className="bg-muted inline-flex max-w-full flex-wrap rounded-xl p-1">
          {TABS.map((key) => (
            <button
              key={key}
              type="button"
              role="tab"
              aria-selected={tab === key}
              onClick={() => setParams({ tab: key }, { replace: true })}
              className={cn(
                "focus-visible:ring-ring rounded-lg px-3 py-1.5 text-sm font-medium transition-colors focus-visible:ring-2 focus-visible:outline-none",
                tab === key
                  ? "bg-background shadow-sm"
                  : "text-muted-foreground hover:text-foreground",
              )}
            >
              {text(`tabs.${key}`)}
            </button>
          ))}
        </div>
      ) : null}
      {tab === "channels" ? <LiveChannels /> : tab === "access" ? <LiveAccess /> : <SourceTab />}
    </div>
  );
}

function SourceTab() {
  const source = useIptvSource();
  if (source.isLoading) {
    return (
      <div className="flex justify-center py-16">
        <Loader2 className="text-muted-foreground h-5 w-5 animate-spin" aria-hidden="true" />
      </div>
    );
  }
  // A saved or removed source remounts the form with fresh, empty secrets.
  return <SourceForm key={source.data?.updated_at ?? "none"} stored={source.data} />;
}

function SourceForm({ stored }: { stored: IptvSource | undefined }) {
  const text = useLiveTvText();
  const save = useSaveIptvSource();
  const remove = useDeleteIptvSource();
  const test = useTestIptvSource();
  const [form, setForm] = useState<FormState>(() => initialForm(stored));
  const [result, setResult] = useState<IptvTestResult | null>(null);
  const [confirmRemove, setConfirmRemove] = useState(false);
  const ids = {
    server: useId(),
    username: useId(),
    password: useId(),
    m3u: useId(),
    xmltv: useId(),
  };

  const configured = stored?.configured === true;
  const sameKind = configured && stored?.kind === form.kind;
  const set = <K extends keyof FormState>(key: K, value: FormState[K]) => {
    setForm((prev) => ({ ...prev, [key]: value }));
    setResult(null);
  };

  const onSubmit = (event: SubmitEvent<HTMLFormElement>) => {
    event.preventDefault();
    save.mutate(toBody(form), {
      onSuccess: () => {
        toast.success(text("settings.saved"));
      },
      onError: (error) =>
        toast.error(text("settings.saveFailed"), {
          description: v2ErrorText(error, text("settings.saveFailed")),
        }),
    });
  };

  const onTest = () => {
    setResult(null);
    test.mutate(toBody(form), {
      onSuccess: setResult,
      onError: (error) =>
        setResult({
          ok: false,
          message: v2ErrorText(error, text("settings.testFailed")),
          channel_count: 0,
          category_count: 0,
          has_guide: false,
        } as IptvTestResult),
    });
  };

  return (
    <>
      <form onSubmit={onSubmit} className="surface-panel space-y-5 rounded-2xl border p-5">
        <fieldset className="space-y-2">
          <legend className="text-sm font-medium">{text("settings.kind")}</legend>
          <div className="bg-muted inline-flex rounded-xl p-1">
            {(["xtream", "m3u"] as const).map((kind) => (
              <button
                key={kind}
                type="button"
                aria-pressed={form.kind === kind}
                onClick={() => set("kind", kind)}
                className={cn(
                  "focus-visible:ring-ring rounded-lg px-3 py-1.5 text-sm font-medium transition-colors focus-visible:ring-2 focus-visible:outline-none",
                  form.kind === kind
                    ? "bg-background shadow-sm"
                    : "text-muted-foreground hover:text-foreground",
                )}
              >
                {text(kind === "xtream" ? "settings.kind.xtream" : "settings.kind.m3u")}
              </button>
            ))}
          </div>
        </fieldset>

        {form.kind === "xtream" ? (
          <>
            <Field
              id={ids.server}
              label={text("settings.serverUrl")}
              help={text("settings.serverUrl.help")}
            >
              <Input
                id={ids.server}
                value={form.serverUrl}
                onChange={(e) => set("serverUrl", e.target.value)}
                inputMode="url"
                autoComplete="url"
                spellCheck={false}
                required
              />
            </Field>
            <div className="grid gap-5 sm:grid-cols-2">
              <Field id={ids.username} label={text("settings.username")}>
                <Input
                  id={ids.username}
                  value={form.username}
                  onChange={(e) => set("username", e.target.value)}
                  autoComplete="off"
                  spellCheck={false}
                  required
                />
              </Field>
              <Field
                id={ids.password}
                label={text("settings.password")}
                help={sameKind && stored?.has_password ? text("settings.password.keep") : undefined}
              >
                <Input
                  id={ids.password}
                  type="password"
                  value={form.password}
                  onChange={(e) => set("password", e.target.value)}
                  autoComplete="new-password"
                  required={!(sameKind && stored?.has_password)}
                />
              </Field>
            </div>
          </>
        ) : (
          <Field
            id={ids.m3u}
            label={text("settings.m3uUrl")}
            help={
              sameKind && stored?.has_m3u_url
                ? text("settings.m3uUrl.keep", { host: stored.m3u_host ?? "" })
                : undefined
            }
          >
            <Input
              id={ids.m3u}
              value={form.m3uUrl}
              onChange={(e) => set("m3uUrl", e.target.value)}
              inputMode="url"
              spellCheck={false}
              required={!(sameKind && stored?.has_m3u_url)}
            />
          </Field>
        )}

        <Field
          id={ids.xmltv}
          label={text("settings.xmltvUrl")}
          help={
            stored?.has_xmltv_url && !form.clearXmltv
              ? text("settings.xmltvUrl.help", { host: stored.xmltv_host ?? "" })
              : text("settings.xmltvUrl.helpEmpty")
          }
        >
          <Input
            id={ids.xmltv}
            value={form.xmltvUrl}
            onChange={(e) => set("xmltvUrl", e.target.value)}
            inputMode="url"
            spellCheck={false}
          />
        </Field>
        {stored?.has_xmltv_url && !form.clearXmltv ? (
          <Button
            type="button"
            variant="link"
            size="sm"
            className="-mt-3 px-0"
            onClick={() => set("clearXmltv", true)}
          >
            {text("settings.clearXmltv")}
          </Button>
        ) : null}

        {result ? <TestResult result={result} /> : null}

        <div className="flex flex-wrap items-center gap-2 pt-1">
          <Button type="submit" disabled={save.isPending}>
            {save.isPending ? (
              <Loader2 className="me-1.5 h-4 w-4 animate-spin" aria-hidden="true" />
            ) : null}
            {text(save.isPending ? "settings.saving" : "settings.save")}
          </Button>
          <Button type="button" variant="secondary" onClick={onTest} disabled={test.isPending}>
            {test.isPending ? (
              <Loader2 className="me-1.5 h-4 w-4 animate-spin" aria-hidden="true" />
            ) : null}
            {text(test.isPending ? "settings.testing" : "settings.test")}
          </Button>
          {configured ? (
            <>
              <Button asChild variant="ghost">
                <Link to="/live-tv">{text("settings.goToLiveTv")}</Link>
              </Button>
              <Button
                type="button"
                variant="ghost"
                className="text-destructive ms-auto"
                onClick={() => setConfirmRemove(true)}
              >
                <Trash2 className="me-1.5 h-4 w-4" aria-hidden="true" />
                {text("settings.remove")}
              </Button>
            </>
          ) : null}
        </div>
        {configured && stored?.updated_at ? (
          <p className="text-muted-foreground text-xs">
            {text("settings.updated", { date: formatDate(stored.updated_at) })}
          </p>
        ) : null}
      </form>

      <ConfirmDialog
        open={confirmRemove}
        onOpenChange={setConfirmRemove}
        title={text("settings.remove")}
        description={text("settings.removeConfirm")}
        confirmLabel={text("settings.remove")}
        variant="destructive"
        isPending={remove.isPending}
        onConfirm={() =>
          remove.mutate(undefined, {
            onSuccess: () => {
              setConfirmRemove(false);
              toast.success(text("settings.removed"));
            },
          })
        }
      />
    </>
  );
}

function Field({
  id,
  label,
  help,
  children,
}: {
  id: string;
  label: string;
  help?: string;
  children: React.ReactNode;
}) {
  return (
    <div className="space-y-1.5">
      <Label htmlFor={id}>{label}</Label>
      {children}
      {help ? <p className="text-muted-foreground text-xs">{help}</p> : null}
    </div>
  );
}

function TestResult({ result }: { result: IptvTestResult }) {
  const text = useLiveTvText();
  const Icon = result.ok ? CheckCircle2 : XCircle;
  return (
    <div
      role="status"
      className={cn(
        "flex items-start gap-3 rounded-xl border p-3 text-sm",
        result.ok
          ? "border-emerald-500/40 bg-emerald-500/10"
          : "border-destructive/40 bg-destructive/10",
      )}
    >
      <Icon
        className={cn(
          "mt-0.5 h-4 w-4 shrink-0",
          result.ok ? "text-emerald-500" : "text-destructive",
        )}
        aria-hidden="true"
      />
      <div className="space-y-0.5">
        <p className="font-medium">{text(result.ok ? "settings.testOk" : "settings.testFailed")}</p>
        <p className="text-muted-foreground">
          {result.ok
            ? text("settings.testSummary", {
                channels: result.channel_count,
                categories: result.category_count,
              })
            : result.message}
        </p>
        {result.account_status ? (
          <p className="text-muted-foreground">
            {text("settings.account.status", { status: result.account_status })}
          </p>
        ) : null}
        {result.expires_at ? (
          <p className="text-muted-foreground">
            {text("settings.account.expires", { date: formatDate(result.expires_at) })}
          </p>
        ) : null}
        {result.max_connections ? (
          <p className="text-muted-foreground">
            {text("settings.account.connections", {
              active: result.active_connections ?? 0,
              max: result.max_connections,
            })}
          </p>
        ) : null}
      </div>
    </div>
  );
}
