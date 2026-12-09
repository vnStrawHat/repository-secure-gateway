import type { FormEvent, ReactNode } from "react";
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
import { cn } from "@/lib/utils";

/** The frame of a form that runs an action: title, fields, the server's message, Cancel and submit. A form that creates or edits a record uses `FormSheet`. */
export function FormDialog({
  title,
  description,
  submit,
  busy,
  failure,
  onSubmit,
  onClose,
  wide,
  children,
}: {
  title: string;
  description: ReactNode;
  submit: string;
  busy: boolean;
  failure: string;
  onSubmit: () => void;
  onClose: () => void;
  /** For forms with many fields. */
  wide?: boolean;
  children: ReactNode;
}) {
  function send(e: FormEvent) {
    e.preventDefault();
    onSubmit();
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className={cn("max-h-[90vh] overflow-y-auto", wide ? "sm:max-w-2xl" : "sm:max-w-lg")}>
        <form onSubmit={send} className="flex min-w-0 flex-col gap-4">
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            <DialogDescription>{description}</DialogDescription>
          </DialogHeader>
          {children}
          {failure && (
            <Alert variant="destructive">
              <AlertDescription>{failure}</AlertDescription>
            </Alert>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" disabled={busy}>
              {submit}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
