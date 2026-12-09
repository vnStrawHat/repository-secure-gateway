import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { cn } from "@/lib/utils";

/**
 * A sheet from the right, as tall as the window (specs 058, 059): a ruled
 * head, a body that is the only part that scrolls, and a foot that stays put.
 * Mount it only while open: it slides in after mounting, and out before it
 * calls `onClose`. With `onSubmit` it is a form: Enter and the foot's submit
 * button call it. With `dirty`, closing asks before it drops unsaved changes.
 */
export function SideSheet({
  title,
  description,
  wide,
  mid,
  flush,
  actions,
  dirty,
  onClose,
  onSubmit,
  foot,
  children,
}: {
  title: ReactNode;
  description?: ReactNode;
  /** 672px instead of 512px. */
  wide?: boolean;
  /** 896px: a repository (spec 064). */
  mid?: boolean;
  /** The body has no padding: its content runs edge to edge, as on a page. */
  flush?: boolean;
  /** Buttons at the right of the description's row (spec 064); they wrap under it in a narrow window. */
  actions?: ReactNode;
  /** Unsaved changes inside: closing asks first. */
  dirty?: boolean;
  onClose: () => void;
  onSubmit?: () => void;
  /** The foot's content; `close` plays the exit, then `onClose` is called. */
  foot?: (close: () => void) => ReactNode;
  children: ReactNode;
}) {
  // Opened after the first paint, or the sheet would appear without its entrance.
  const [open, setOpen] = useState(false);
  useEffect(() => setOpen(true), []);
  const [asking, setAsking] = useState(false);
  const change = (o: boolean) => (!o && dirty ? setAsking(true) : setOpen(o));
  const frame = "flex min-h-0 flex-1 flex-col";
  const parts = (
    <>
      {/* The close button is over the title's row only. */}
      <SheetHeader className={cn("border-b", !actions && "pr-12")}>
        <SheetTitle className={cn(actions && "pr-8")}>{title}</SheetTitle>
        {actions ? (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
            {description && <SheetDescription className="min-w-0 flex-1 basis-64">{description}</SheetDescription>}
            <div className="ml-auto flex flex-wrap items-center gap-2">{actions}</div>
          </div>
        ) : (
          description && <SheetDescription>{description}</SheetDescription>
        )}
      </SheetHeader>
      <div className={cn("flex min-h-0 flex-1 flex-col overflow-y-auto", !flush && "gap-4 p-4")}>{children}</div>
      {foot && <SheetFooter className="gap-3 border-t">{foot(() => change(false))}</SheetFooter>}
      {/* Inside the sheet, so it is a layer of it: Escape closes the question only. */}
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title="Discard unsaved changes?"
        description="The changes made here are not saved yet."
        action="Discard changes"
        onConfirm={async () => {
          setAsking(false);
          setOpen(false);
        }}
      />
    </>
  );
  return (
    <Sheet open={open} onOpenChange={change} onOpenChangeComplete={(o) => !o && onClose()}>
      {/* The size classes carry the kit's own prefix, or they would not override it. */}
      <SheetContent
        className={cn(
          "gap-0 data-[side=right]:w-full",
          mid ? "data-[side=right]:sm:max-w-4xl" : wide ? "data-[side=right]:sm:max-w-2xl" : "data-[side=right]:sm:max-w-lg",
        )}
      >
        {onSubmit ? (
          <form
            className={frame}
            onSubmit={(e: FormEvent) => {
              e.preventDefault();
              onSubmit();
            }}
          >
            {parts}
          </form>
        ) : (
          <div className={frame}>{parts}</div>
        )}
      </SheetContent>
    </Sheet>
  );
}
