import type { ReactNode } from "react";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { SideSheet } from "@/components/SideSheet";

/**
 * The frame of a form that creates or edits a record: a `SideSheet` around a
 * form. Only the fields scroll; the server's message, Cancel and submit stay
 * at the foot. Mount it only while open.
 */
export function FormSheet({
  title,
  description,
  submit,
  busy,
  failure,
  onSubmit,
  onClose,
  wide,
  cancel = "Cancel",
  extra,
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
  /** The label of the button that closes the sheet. */
  cancel?: string;
  /** Buttons at the start of the foot, e.g. Back. */
  extra?: ReactNode;
  children: ReactNode;
}) {
  return (
    <SideSheet
      title={title}
      description={description}
      wide={wide}
      onClose={onClose}
      onSubmit={onSubmit}
      foot={(close) => (
        <>
          {failure && (
            <Alert variant="destructive">
              <AlertDescription>{failure}</AlertDescription>
            </Alert>
          )}
          <div className="flex justify-end gap-2">
            {extra && <div className="mr-auto flex gap-2">{extra}</div>}
            <Button type="button" variant="outline" onClick={close}>
              {cancel}
            </Button>
            <Button type="submit" disabled={busy}>
              {submit}
            </Button>
          </div>
        </>
      )}
    >
      {children}
    </SideSheet>
  );
}
