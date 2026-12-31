import { CircleSlash } from "lucide-react";

import { unavailableNote } from "./unavailable";

/** DavyFlix: on the page of a title without streams, why Play will not work. */
export function UnavailableNote({ type }: { type: string | undefined }) {
  return (
    <p
      role="note"
      className="bg-secondary/60 flex max-w-xl items-start gap-3 rounded-lg px-3 py-2.5 text-sm"
    >
      <CircleSlash aria-hidden="true" className="text-destructive mt-0.5 size-4 shrink-0" />
      {unavailableNote(type)}
    </p>
  );
}
