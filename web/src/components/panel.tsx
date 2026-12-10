// The parts of a page body (spec 055 "Page rules"): one card that runs edge to
// edge and is split into cells; 1px gaps over the border colour draw the lines
// between them, so cells never carry borders or margins of their own.
import type { ReactNode } from "react";
import { Card, CardAction, CardHeader, CardTitle } from "@/components/ui/card";
import { cn } from "@/lib/utils";

const ground = "bg-(--panel,var(--sidebar))";
const joined = "gap-px bg-border";

/** On a `Cells`: its cells one under the other at their own height, the last taking what is left. */
export const stack = "flex flex-col [&>:last-child]:flex-1";

/** Names, versions, hashes, counts, sizes and dates: mono, so columns line up. */
export const figure = "font-mono text-xs whitespace-nowrap tabular-nums";

/** The link or button that names a row: no rule until hovered (spec 059). */
export const rowLink = "font-medium no-underline underline-offset-3 hover:underline";

/** A button that reads as a link in a table: the text colour on a hairline, like `a` (spec 056). */
export const textLink = "underline decoration-current/35 underline-offset-3 hover:decoration-current";

/** The line tabs of a tabbed page: ruled below, starting at the page's padding. */
export const pageTabs = "h-9 w-full shrink-0 justify-start border-y px-4 *:flex-none *:px-2";

/** A tab's panel under `pageTabs`: its content (a Panel or a ListFrame) fills the page. */
export const tabBody = "flex min-h-0 flex-col";

/**
 * The start of a tab's content (spec 062): the tab's title and one line about
 * it, on the page's 16px edge and ruled below. `plain`: at the top of a padded
 * column (Settings), without padding or rule, and there without a title: the
 * line alone.
 */
export function TabHead({ title, plain, children }: { title?: ReactNode; plain?: boolean; children: ReactNode }) {
  return (
    <div data-slot="tab-head" className={cn("shrink-0", !plain && "border-b px-4 py-3")}>
      {title && <h2 className="text-base font-medium">{title}</h2>}
      <p className="text-sm text-muted-foreground">{children}</p>
    </div>
  );
}

/**
 * A page as tall as the window (spec 057), from lg up: its title, bars and
 * pager stay put and the rows of its `ListFrame fill` scroll. 3rem is the
 * shell's header. An alert directly in it gets the page's padding.
 */
export function Fill({ children }: { children: ReactNode }) {
  return (
    <div className="flex min-h-0 flex-1 flex-col lg:h-[calc(100svh-3rem)] lg:flex-none [&>[data-slot=alert]]:mx-4 [&>[data-slot=alert]]:mb-4 [&>[data-slot=alert]]:w-auto">
      {children}
    </div>
  );
}

/**
 * The body of a page. Give its last row `grow` so the panel fills the page.
 * `fill` (spec 066), in a `Fill` page: the panel, a row and a cell marked so
 * are bounded by the window, and a `DataTable fill` in that cell scrolls its
 * rows there.
 */
export function Panel({ fill, className, children }: { fill?: boolean; className?: string; children: ReactNode }) {
  return <Card className={cn("flex-1 gap-px rounded-none border-t bg-border py-0 ring-0", fill && "min-h-0", className)}>{children}</Card>;
}

const columns = { 1: "", 2: "lg:grid-cols-2", 3: "lg:grid-cols-3", 4: "sm:grid-cols-2 lg:grid-cols-4" };

/** A row of cells. `grow`: the last row, taking the height that is left. */
export function Cells({
  cols = 1,
  grow,
  fill,
  className,
  children,
  ...rest
}: {
  cols?: 1 | 2 | 3 | 4;
  grow?: boolean;
  /** Bounded by the window, for the cell that holds a filled list: implies `grow`. */
  fill?: boolean;
  className?: string;
  children: ReactNode;
  "aria-label"?: string;
}) {
  return (
    <div {...rest} role={rest["aria-label"] ? "group" : undefined} className={cn("grid", columns[cols], joined, (grow || fill) && "flex-1", fill && "min-h-0 lg:grid-rows-[minmax(0,1fr)]", className)}>
      {children}
    </div>
  );
}

/**
 * One cell: an optional 32px head (title, a muted note, one action), then its
 * content, padded. `flush` is for a table or a list that runs to the edges.
 */
export function Cell({
  title,
  note,
  action,
  flush,
  fill,
  className,
  body,
  children,
  ...rest
}: {
  title?: ReactNode;
  note?: ReactNode;
  action?: ReactNode;
  flush?: boolean;
  /** Bounded, in a `Cells fill`: its content scrolls inside it. */
  fill?: boolean;
  /** On the cell itself, e.g. `lg:col-span-2`. */
  className?: string;
  /** On the content under the head. */
  body?: string;
  children?: ReactNode;
  "aria-label"?: string;
}) {
  return (
    <section {...rest} className={cn("flex min-w-0 flex-col", fill && "min-h-0", ground, className)}>
      {title && (
        <CardHeader className="h-8 shrink-0 content-center items-center border-b bg-card px-4 py-0 [.border-b]:pb-0">
          <CardTitle className="truncate text-sm">
            {title} {note && <span className="font-normal text-muted-foreground">{note}</span>}
          </CardTitle>
          {action && <CardAction className="row-span-1 self-center">{action}</CardAction>}
        </CardHeader>
      )}
      <div className={cn("flex min-w-0 flex-1 flex-col", fill && "min-h-0", !flush && "gap-4 p-4", body)}>{children}</div>
    </section>
  );
}

/** A statistic: its label, the figure, and one mono line of context. */
export function Stat({ label, value, className, children }: { label: ReactNode; value: ReactNode; className?: string; children?: ReactNode }) {
  return (
    <div className={cn("flex flex-col gap-2 p-4", ground, className)}>
      <h2 className="text-sm text-muted-foreground">{label}</h2>
      <p className="text-2xl font-medium tabular-nums">{value}</p>
      {children && <div className="flex items-center gap-2 font-mono text-xs text-muted-foreground">{children}</div>}
    </div>
  );
}

/** Label and value pairs, one 32px row each, flush in a cell. */
export function Facts({ rows }: { rows: [label: ReactNode, value: ReactNode][] }) {
  return (
    <dl className="divide-y">
      {rows.map(([label, value], i) => (
        <div key={i} className="flex min-h-8 items-center justify-between gap-4 px-4 py-1">
          <dt className="shrink-0 text-muted-foreground">{label}</dt>
          <dd className="min-w-0 text-right break-words">{value}</dd>
        </div>
      ))}
    </dl>
  );
}

/** "Nothing here" inside a cell or a list. */
export function Blank({ children }: { children: ReactNode }) {
  return <p className="px-4 py-8 text-center text-sm text-muted-foreground">{children}</p>;
}
