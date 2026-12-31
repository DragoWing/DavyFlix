import type { ReactNode } from "react";

import { Badge } from "@/components/overlays/OverlayBadge";
import type { ResolvedBadge } from "@/components/overlays/overlayBadgeGeometry";
import type { OverlayPreset } from "@/lib/overlays/types";

/**
 * DavyFlix: a wide card (an episode, Continue Watching) is too low to stack a
 * DavyFlix style's badges in two corners and on the edges, so each edge lays its
 * badges next to each other and wraps what does not fit.
 */
export function WideColorBadges({
  edge,
  badges,
  preset,
  inset,
  edgeInset,
  status,
}: {
  edge: "top" | "bottom";
  badges: ResolvedBadge[];
  preset: OverlayPreset;
  /** Distance to the top or bottom of the card. */
  inset: string;
  edgeInset: string;
  status?: ReactNode;
}) {
  return (
    <div
      data-overlay-edge={edge}
      className="pointer-events-none absolute inset-x-0 z-10 flex items-start"
      style={{ [edge]: 0 }}
    >
      <div
        className="flex min-w-0 flex-1 flex-wrap"
        style={{
          gap: preset.stackGap,
          paddingInline: edgeInset,
          [edge === "top" ? "paddingTop" : "paddingBottom"]: inset,
        }}
      >
        {badges.map((badge) => (
          <Badge key={badge.def.id} badge={badge} preset={preset} scalingMode="fixed" />
        ))}
      </div>
      {status}
    </div>
  );
}
