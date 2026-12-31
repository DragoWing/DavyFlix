import { Lightbulb, X } from "lucide-react";

import { useDismissTip, useReceivedTips, useTipText } from "./tips";

/** On a title page: who recommended it to this profile, and why. */
export function ReceivedTips({ itemId }: { itemId: string }) {
  const text = useTipText();
  const { data } = useReceivedTips(itemId);
  const dismiss = useDismissTip(itemId);
  const tips = data?.items ?? [];
  if (tips.length === 0) return null;
  return (
    <div className="bg-secondary/60 flex max-w-xl items-start gap-3 rounded-lg px-3 py-2.5 text-sm">
      <Lightbulb aria-hidden="true" className="text-primary mt-0.5 size-4 shrink-0" />
      <ul className="min-w-0 flex-1 space-y-1">
        {tips.map((tip) => (
          <li key={`${tip.from_name}-${tip.sent_at}`} className="break-words">
            <span className="font-medium">{text.from(tip.from_name)}</span>
            {tip.message && <span className="text-muted-foreground">: {tip.message}</span>}
          </li>
        ))}
      </ul>
      <button
        type="button"
        aria-label={text.dismiss}
        title={text.dismiss}
        disabled={dismiss.isPending}
        onClick={() => dismiss.mutate()}
        className="text-muted-foreground hover:text-foreground focus-visible:ring-ring -m-1.5 shrink-0 cursor-pointer rounded-md p-1.5 outline-none focus-visible:ring-2"
      >
        <X aria-hidden="true" className="size-4" />
      </button>
    </div>
  );
}
