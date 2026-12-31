import { useId, useState } from "react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

import {
  setTipTarget,
  type TipRecipient,
  type TipTarget,
  useSendTip,
  useTipRecipients,
  useTipTarget,
  useTipText,
} from "./tips";

const MAX_RECIPIENTS = 20;

function recipientKey(recipient: TipRecipient) {
  return `${recipient.user_id}:${recipient.profile_id}`;
}

/** Shows the dialog setTipTarget asks for, from any card menu or title page. */
export function TipDialogHost() {
  const target = useTipTarget();
  // Keeps the title in place while the dialog closes.
  const [shown, setShown] = useState<TipTarget | null>(null);
  if (target && target !== shown) setShown(target);
  return (
    <Dialog open={!!target} onOpenChange={(open) => !open && setTipTarget(null)}>
      <DialogContent className="sm:max-w-md">
        {shown && <TipForm key={shown.itemId} target={shown} />}
      </DialogContent>
    </Dialog>
  );
}

function TipForm({ target }: { target: TipTarget }) {
  const text = useTipText();
  const id = useId();
  const [chosen, setChosen] = useState<ReadonlySet<string>>(new Set());
  const [message, setMessage] = useState("");
  const { data, isError, isLoading, refetch } = useTipRecipients(true);
  const send = useSendTip();
  const recipients = data?.items ?? [];
  const household = recipients.filter((r) => r.household);
  const others = recipients.filter((r) => !r.household);

  const toggle = (recipient: TipRecipient, on: boolean) => {
    const next = new Set(chosen);
    if (on) next.add(recipientKey(recipient));
    else next.delete(recipientKey(recipient));
    setChosen(next);
  };

  const submit = () => {
    const to = recipients.filter((r) => chosen.has(recipientKey(r)));
    send.mutate(
      { itemId: target.itemId, recipients: to, message },
      {
        onSuccess: ({ skipped }) => {
          if (skipped.length < to.length) toast.success(text.sent);
          if (skipped.length > 0) {
            toast.warning(text.skipped(skipped.map((r) => r.name).join(", ")));
          }
          setTipTarget(null);
        },
        onError: () => toast.error(text.sendFailed),
      },
    );
  };

  const row = (recipient: TipRecipient) => {
    const key = recipientKey(recipient);
    return (
      <div key={key} className="flex min-h-11 items-center gap-3">
        <Checkbox
          id={`${id}-${key}`}
          checked={chosen.has(key)}
          disabled={!chosen.has(key) && chosen.size >= MAX_RECIPIENTS}
          onCheckedChange={(on) => toggle(recipient, on === true)}
        />
        <Label htmlFor={`${id}-${key}`} className="min-w-0 flex-1 cursor-pointer truncate py-2">
          {recipient.name}
        </Label>
      </div>
    );
  };

  return (
    <form
      className="grid gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        submit();
      }}
    >
      <DialogHeader>
        <DialogTitle>{text.title(target.title)}</DialogTitle>
        <DialogDescription>{text.description}</DialogDescription>
      </DialogHeader>
      {isError ? (
        <div className="flex items-center justify-between gap-3 text-sm" role="alert">
          {text.failed}
          <Button type="button" variant="outline" size="sm" onClick={() => void refetch()}>
            {text.retry}
          </Button>
        </div>
      ) : !isLoading && recipients.length === 0 ? (
        <p className="text-muted-foreground text-sm">{text.nobody}</p>
      ) : (
        <div className="max-h-64 overflow-y-auto" aria-busy={isLoading}>
          {household.map(row)}
          {others.length > 0 && household.length > 0 && (
            <p className="text-muted-foreground mt-3 text-xs font-medium">{text.otherAccounts}</p>
          )}
          {others.map(row)}
        </div>
      )}
      <div className="grid gap-2">
        <Label htmlFor={`${id}-message`}>{text.message}</Label>
        <Input
          id={`${id}-message`}
          value={message}
          maxLength={200}
          placeholder={text.placeholder}
          onChange={(event) => setMessage(event.target.value)}
        />
      </div>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={() => setTipTarget(null)}>
          {text.cancel}
        </Button>
        <Button type="submit" disabled={chosen.size === 0 || send.isPending}>
          {text.send}
        </Button>
      </DialogFooter>
    </form>
  );
}
