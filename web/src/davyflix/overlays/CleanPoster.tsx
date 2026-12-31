import type { ReactNode } from "react";

import { Badge } from "@/components/overlays/OverlayBadge";
import type { ResolvedBadge } from "@/components/overlays/overlayBadgeGeometry";
import type { ScalingMode } from "@/components/overlays/overlayScale";
import type { OverlayPreset } from "@/lib/overlays/types";

/** Clean white: the shade behind the column of badges on the left. */
export function CleanSideScrim() {
  return (
    <div
      className="pointer-events-none absolute inset-y-0 start-0 w-2/5"
      style={{ background: "linear-gradient(to right, rgb(0 0 0 / 0.6), transparent)" }}
    />
  );
}

/**
 * Clean white on a poster: the genre sits centred along the bottom in its own
 * colour over a line of that colour, and the other bottom badges stand above it.
 */
export function CleanBottom({
  left,
  right,
  preset,
  scalingMode,
  edgeInset,
  bottomInset,
  hasProgressBar,
  children,
}: {
  left: ResolvedBadge[];
  right: ResolvedBadge[];
  preset: OverlayPreset;
  scalingMode: ScalingMode;
  edgeInset: string;
  bottomInset: string;
  /** A progress bar takes the coloured line's place. */
  hasProgressBar: boolean;
  children: (left: ResolvedBadge[], right: ResolvedBadge[]) => ReactNode;
}) {
  const isGenre = (badge: ResolvedBadge) => badge.def.id === "genre";
  // An uploaded image for the genre stays a badge.
  const genre = [...left, ...right].find((badge) => isGenre(badge) && !badge.valueImage);
  const others = (badges: ResolvedBadge[]) => badges.filter((badge) => badge !== genre);
  const color = genre?.fill?.color;
  return (
    <div
      data-overlay-edge="bottom"
      className="pointer-events-none absolute inset-x-0 bottom-0 z-10"
      style={{
        paddingInline: edgeInset,
        paddingBottom: bottomInset,
        ...(genre
          ? {
              paddingTop: `calc(${edgeInset} * 3)`,
              background: "linear-gradient(to top, rgb(0 0 0 / 0.85), transparent)",
              boxShadow: hasProgressBar || !color ? undefined : `inset 0 -3px 0 ${color}`,
            }
          : {}),
      }}
    >
      {children(others(left), others(right))}
      {genre ? (
        <div className="flex justify-center" style={{ paddingTop: edgeInset }}>
          <Badge
            badge={{ ...genre, fill: { background: "transparent", color } }}
            preset={{ ...preset, fontSize: preset.fontSize * 1.1, paddingBlock: 0 }}
            scalingMode={scalingMode}
          />
        </div>
      ) : null}
    </div>
  );
}
