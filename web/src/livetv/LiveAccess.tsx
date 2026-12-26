import { useState } from "react";
import { ChevronDown, Loader2 } from "lucide-react";
import { toast } from "sonner";

import { v2ErrorText } from "@/api/v2/request";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/utils";

import {
  useLiveChannels,
  useLiveProfileGroups,
  useLiveProfiles,
  useSaveLiveProfileAccess,
  type LiveProfile,
} from "./adminApi";
import { useLiveTvText } from "./messages";

/** DavyFlix fork: Settings → Live → Access per profile. */
export function LiveAccess() {
  const text = useLiveTvText();
  const profiles = useLiveProfiles();
  const [open, setOpen] = useState<string | null>(null);

  if (profiles.isLoading) {
    return <Loader2 className="text-muted-foreground mx-auto my-12 h-5 w-5 animate-spin" />;
  }
  if (profiles.isError) {
    return (
      <p className="surface-panel rounded-2xl border p-6 text-center text-sm">
        {text("build.loadFailed")}
      </p>
    );
  }
  return (
    <div className="space-y-4">
      <p className="text-muted-foreground max-w-prose text-sm">{text("access.subtitle")}</p>
      <ul className="surface-panel divide-y rounded-2xl border">
        {(profiles.data ?? []).map((profile) => {
          const key = `${profile.user_id}/${profile.profile_id}`;
          const expanded = open === key;
          return (
            <li key={key}>
              <button
                type="button"
                aria-expanded={expanded}
                onClick={() => setOpen(expanded ? null : key)}
                className="focus-visible:ring-ring flex w-full items-center gap-3 rounded-2xl p-4 text-start focus-visible:ring-2 focus-visible:outline-none"
              >
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm font-medium">
                    {profile.name}
                    <span className="text-muted-foreground ms-2 text-xs font-normal">
                      {profile.username}
                      {profile.is_child ? ` · ${text("access.child")}` : ""}
                    </span>
                  </span>
                  <span className="text-muted-foreground block text-xs">
                    {text("access.summary", {
                      channels: profile.channel_ids.length,
                      hidden: profile.hidden_groups,
                    })}
                  </span>
                </span>
                <ChevronDown
                  className={cn("h-4 w-4 transition-transform", expanded && "rotate-180")}
                  aria-hidden="true"
                />
              </button>
              {expanded ? <ProfileAccess profile={profile} onSaved={() => setOpen(null)} /> : null}
            </li>
          );
        })}
      </ul>
    </div>
  );
}

function ProfileAccess({ profile, onSaved }: { profile: LiveProfile; onSaved: () => void }) {
  const text = useLiveTvText();
  const channels = useLiveChannels();
  const groups = useLiveProfileGroups(profile, true);
  const save = useSaveLiveProfileAccess();
  // Only what the admin touched; everything else keeps the server's answer.
  const [allowed, setAllowed] = useState<Record<string, boolean>>({});
  const [hidden, setHidden] = useState<Record<string, boolean>>({});
  const [filter, setFilter] = useState("");

  const groupList = groups.data?.groups ?? [];
  const isHidden = (id: string, stored: boolean) => hidden[id] ?? stored;
  const q = filter.trim().toLowerCase();
  const shown = q ? groupList.filter((g) => g.name.toLowerCase().includes(q)) : groupList;
  const setShown = (next: boolean) =>
    setHidden((h) => ({ ...h, ...Object.fromEntries(shown.map((g) => [g.id, next])) }));

  const onSave = () =>
    save.mutate(
      {
        profile,
        body: {
          channels: Object.entries(allowed).map(([channel_id, value]) => ({
            channel_id,
            allowed: value,
          })),
          hidden_groups: groupList.filter((g) => isHidden(g.id, g.hidden)).map((g) => g.id),
        },
      },
      {
        onSuccess: () => {
          toast.success(text("access.saved"));
          onSaved();
        },
        onError: (error) =>
          toast.error(text("access.saveFailed"), {
            description: v2ErrorText(error, text("access.saveFailed")),
          }),
      },
    );

  return (
    <div className="space-y-5 px-4 pb-4">
      <fieldset className="space-y-2">
        <legend className="text-sm font-medium">{text("access.channels")}</legend>
        {(channels.data ?? []).length === 0 ? (
          <p className="text-muted-foreground text-sm">{text("build.empty")}</p>
        ) : (
          <ul className="grid gap-x-6 sm:grid-cols-2">
            {(channels.data ?? []).map((channel) => (
              <li key={channel.id}>
                <label className="flex items-center gap-2.5 py-1 text-sm">
                  <input
                    type="checkbox"
                    className="accent-primary h-4 w-4"
                    checked={allowed[channel.id] ?? profile.channel_ids.includes(channel.id)}
                    onChange={(e) => setAllowed((a) => ({ ...a, [channel.id]: e.target.checked }))}
                  />
                  <span className="text-muted-foreground tabular-nums">{channel.number}</span>
                  <span className="truncate">{channel.name}</span>
                </label>
              </li>
            ))}
          </ul>
        )}
      </fieldset>

      <fieldset className="space-y-2">
        <legend className="text-sm font-medium">{text("access.groups")}</legend>
        {!profile.has_iptv ? (
          <p className="text-muted-foreground text-sm">{text("access.groups.none")}</p>
        ) : groups.isLoading ? (
          <Loader2 className="text-muted-foreground h-4 w-4 animate-spin" />
        ) : groups.isError || (groups.data?.unavailable && groupList.length === 0) ? (
          <p className="text-muted-foreground text-sm">{text("access.groups.unavailable")}</p>
        ) : (
          <>
            <div className="flex flex-wrap items-center gap-2">
              <Input
                type="search"
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
                placeholder={text("access.groups.search")}
                aria-label={text("access.groups.search")}
                className="h-8 w-56"
              />
              <Button type="button" size="sm" variant="ghost" onClick={() => setShown(false)}>
                {text("access.groups.showAll")}
              </Button>
              <Button type="button" size="sm" variant="ghost" onClick={() => setShown(true)}>
                {text("access.groups.hideAll")}
              </Button>
            </div>
            <ul className="grid max-h-80 gap-x-6 overflow-y-auto sm:grid-cols-2">
              {shown.map((g) => (
                <li key={g.id}>
                  <label className="flex items-center gap-2.5 py-1 text-sm">
                    <input
                      type="checkbox"
                      className="accent-primary h-4 w-4"
                      checked={!isHidden(g.id, g.hidden)}
                      onChange={(e) => setHidden((h) => ({ ...h, [g.id]: !e.target.checked }))}
                    />
                    <span className="truncate">{g.name}</span>
                    <span className="text-muted-foreground text-xs">{g.channel_count}</span>
                  </label>
                </li>
              ))}
            </ul>
          </>
        )}
      </fieldset>

      {/* Without the group list a save would clear every hidden group. */}
      <Button onClick={onSave} disabled={save.isPending || !groups.isSuccess}>
        {save.isPending ? (
          <Loader2 className="me-1.5 h-4 w-4 animate-spin" aria-hidden="true" />
        ) : null}
        {text("settings.save")}
      </Button>
    </div>
  );
}
