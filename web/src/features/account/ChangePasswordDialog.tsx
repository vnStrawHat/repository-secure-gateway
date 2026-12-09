import { useState, type FormEvent } from "react";
import { changePassword } from "@/api/endpoints";
import { Field } from "@/components/Field";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";

const empty = { current: "", next: "", again: "" };

export function ChangePasswordDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const [v, setV] = useState(empty);
  const [error, setError] = useState("");
  const [done, setDone] = useState(false);
  const [busy, setBusy] = useState(false);

  const mismatch = v.again !== "" && v.again !== v.next;
  const short = v.next !== "" && v.next.length < 12;

  function change(o: boolean) {
    if (!o) {
      setV(empty);
      setError("");
      setDone(false);
    }
    onOpenChange(o);
  }

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (mismatch || short) return;
    setBusy(true);
    setError("");
    try {
      await changePassword(v.current, v.next);
      setDone(true);
      setV(empty);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  const set = (k: keyof typeof empty) => (e: { target: { value: string } }) => setV({ ...v, [k]: e.target.value });

  return (
    <Dialog open={open} onOpenChange={change}>
      <DialogContent>
        <form onSubmit={submit} className="flex flex-col gap-4">
          <DialogHeader>
            <DialogTitle>Change password</DialogTitle>
            <DialogDescription>Your other sessions are signed out. Tokens keep working.</DialogDescription>
          </DialogHeader>
          {done && (
            <Alert>
              <AlertDescription>Password changed</AlertDescription>
            </Alert>
          )}
          {error && (
            <Alert variant="destructive">
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}
          <Field label="Current password">
            <Input type="password" autoComplete="current-password" required value={v.current} onChange={set("current")} />
          </Field>
          <Field
            label="New password"
            help="At least 12 characters."
            error={short ? "At least 12 characters." : undefined}
          >
            <Input type="password" autoComplete="new-password" required value={v.next} onChange={set("next")} />
          </Field>
          <Field label="Repeat new password" error={mismatch ? "Does not match." : undefined}>
            <Input type="password" autoComplete="new-password" required value={v.again} onChange={set("again")} />
          </Field>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => change(false)}>
              {done ? "Close" : "Cancel"}
            </Button>
            <Button type="submit" disabled={busy || mismatch || short}>
              Change password
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
