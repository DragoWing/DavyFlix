import {
  Building2,
  CalendarRange,
  Layers,
  LayoutGrid,
  Shuffle,
  Tag,
  Tv,
  User,
  type LucideIcon,
} from "lucide-react";

import { Button } from "@/components/ui/button";

import { LIVE_PRESETS, type LivePreset } from "./channelRule";
import { useLiveTvText } from "./messages";

const ICONS: Record<LivePreset, LucideIcon> = {
  library: Shuffle,
  genre: Tag,
  decade: CalendarRange,
  series: Tv,
  person: User,
  studio: Building2,
  collection: Layers,
};

/** DavyFlix fork: what kind of channel to start from. Nothing is made here. */
export function LiveNewChannel({
  onChoose,
  onGenres,
  onBack,
}: {
  onChoose: (preset: LivePreset | undefined) => void;
  onGenres: () => void;
  onBack: () => void;
}) {
  const text = useLiveTvText();
  return (
    <div className="surface-panel space-y-5 rounded-2xl border p-5">
      <div>
        <h2 className="text-lg font-semibold">{text("build.newTitle")}</h2>
        <p className="text-muted-foreground mt-1 text-sm">{text("preset.help")}</p>
      </div>
      <ul className="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-3">
        {LIVE_PRESETS.map((preset) => (
          <li key={preset}>
            <Card
              icon={ICONS[preset]}
              title={text(`preset.${preset}`)}
              help={text(`preset.${preset}.help`)}
              onClick={() => onChoose(preset)}
            />
          </li>
        ))}
        <li>
          <Card
            icon={LayoutGrid}
            title={text("genres.title")}
            help={text("genres.help")}
            onClick={onGenres}
          />
        </li>
      </ul>
      <div className="flex gap-2">
        <Button variant="outline" onClick={() => onChoose(undefined)}>
          {text("preset.blank")}
        </Button>
        <Button variant="ghost" onClick={onBack}>
          {text("build.cancel")}
        </Button>
      </div>
    </div>
  );
}

function Card({
  icon: Icon,
  title,
  help,
  onClick,
}: {
  icon: LucideIcon;
  title: string;
  help: string;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="hover:bg-muted focus-visible:ring-ring flex h-full w-full items-start gap-3 rounded-2xl border p-3.5 text-start focus-visible:ring-2 focus-visible:outline-none"
    >
      <span className="bg-secondary grid h-9 w-9 shrink-0 place-items-center rounded-lg">
        <Icon className="h-[18px] w-[18px]" aria-hidden="true" />
      </span>
      <span className="min-w-0">
        <span className="block text-sm font-semibold">{title}</span>
        <span className="text-muted-foreground mt-0.5 block text-xs leading-snug">{help}</span>
      </span>
    </button>
  );
}
