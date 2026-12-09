// The parts of the settings page (specs 055, 063): in a centred column, a tab
// is its head and one frame of joined cells, one to a group of settings; a
// cell is one column of rows without rules, each a setting with its control at
// the right. The page title holds the one Save.
import { createContext, useContext, useEffect, useId, useRef, cloneElement, type ReactElement, type ReactNode } from "react";
import { Cell, Cells } from "@/components/panel";
import { CardAction, CardHeader, CardTitle } from "@/components/ui/card";
import { cn } from "@/lib/utils";

type Entry = { dirty: boolean; save: () => Promise<boolean> };

/** Set by the page: a form reports whether it has unsaved changes and how to save them. */
export const SaveContext = createContext<(id: string, entry: Entry | null) => void>(() => {});

/**
 * Joins a form to the page's Save. `id` is "<tab>/<form>"; `save` resolves
 * false when the server refused, so the page keeps "Unsaved changes".
 */
export function usePageSave(id: string, dirty: boolean, save: () => Promise<boolean>) {
  const register = useContext(SaveContext);
  const latest = useRef(save);
  latest.current = save;
  useEffect(() => {
    register(id, { dirty, save: () => latest.current() });
    return () => register(id, null);
  }, [id, dirty, register]);
}

/**
 * A group of settings (spec 063): a cell of the tab's frame, named after the
 * group, with its one action in the head. The cell is the container its rows
 * answer to.
 */
export function SettingsGroup({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <Cells>
      <Cell title={title} action={action} flush className="@container">
        {children}
      </Cell>
    </Cells>
  );
}

/** The rows of a group. A group's further card names itself with a head like the cell's. */
export function SettingsCard({
  title,
  note,
  action,
  disabled,
  children,
}: {
  title?: string;
  note?: ReactNode;
  action?: ReactNode;
  /** Read-only: every control in the card is disabled. */
  disabled?: boolean;
  children: ReactNode;
}) {
  return (
    <>
      {title && (
        <CardHeader className="h-8 shrink-0 content-center items-center border-y bg-card px-4 py-0 [.border-b]:pb-0">
          <CardTitle className="truncate text-sm">
            {title} {note && <span className="font-normal text-muted-foreground">{note}</span>}
          </CardTitle>
          {action && <CardAction className="row-span-1 self-center">{action}</CardAction>}
        </CardHeader>
      )}
      <fieldset disabled={disabled} className="grid min-w-0 py-2">
        {children}
      </fieldset>
    </>
  );
}

type ControlProps = { id?: string; "aria-invalid"?: boolean; "aria-describedby"?: string };

/**
 * One setting, one row (spec 063): label and a one-line description in small
 * type at the left, the control in the right third (below the label in a narrow
 * card). A textarea keeps its label at the top.
 */
export function SettingRow({
  label,
  description,
  error,
  children,
}: {
  label: ReactNode;
  description?: ReactNode;
  error?: string;
  children: ReactElement<ControlProps>;
}) {
  const id = useId();
  const hint = `${id}-hint`;
  return (
    <div className="flex min-w-0 flex-col gap-x-8 gap-y-1.5 px-4 py-1.5 @xl:flex-row @xl:items-center @xl:has-[textarea]:items-start">
      <div className="min-w-0 flex-1">
        <label htmlFor={id} className="text-sm font-medium">
          {label}
        </label>
        {(error || description) && (
          <p id={hint} className={cn("text-xs", error ? "text-destructive" : "text-muted-foreground")}>
            {error || description}
          </p>
        )}
      </div>
      <div className="flex w-full shrink-0 @xl:w-1/3">
        {cloneElement(children, { id, "aria-invalid": error ? true : undefined, "aria-describedby": error || description ? hint : undefined })}
      </div>
    </div>
  );
}

/** A row that is not a setting: a note, an alert or a fact. */
export function CardRow({ className, children }: { className?: string; children: ReactNode }) {
  return <div className={cn("min-w-0 px-4 py-1.5 text-sm", className)}>{children}</div>;
}
