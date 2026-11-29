import { Tv } from "lucide-react";

import ViewTransitionLink from "@/components/ViewTransitionLink";

import { useLiveTvText } from "./messages";

/** DavyFlix fork: the Live TV row of the app sidebar's Discover section. */
export function LiveTvSidebarLink({
  onNavigate,
  className,
  active,
  showLabels,
}: {
  onNavigate?: () => void;
  className: string;
  active: boolean;
  showLabels: boolean;
}) {
  const text = useLiveTvText();
  return (
    <ViewTransitionLink
      to="/live-tv"
      onClick={onNavigate}
      className={className}
      aria-current={active ? "page" : undefined}
    >
      {active && (
        <span
          className="absolute start-0 top-1/2 h-[18px] w-[3px] -translate-y-1/2 rounded-e-sm"
          style={{ background: "var(--primary)" }}
        />
      )}
      <Tv className="h-[18px] w-[18px] shrink-0" />
      <span
        className={`sidebar-fade max-w-[180px] truncate ${showLabels ? "opacity-100" : "opacity-0"}`}
      >
        {text("nav.liveTv")}
      </span>
    </ViewTransitionLink>
  );
}
