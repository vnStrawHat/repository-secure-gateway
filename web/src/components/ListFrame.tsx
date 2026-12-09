import type { ReactNode } from "react";
import { TableFrame } from "@/components/ui/table";
import { cn } from "@/lib/utils";

// From lg up: the table's own container scrolls, under a head that stays.
// An empty table gives its room to the "nothing here" line below it.
const filled =
  "lg:flex lg:min-h-0 lg:flex-1 lg:flex-col lg:[&>[data-slot=table-container]]:min-h-0 lg:[&>[data-slot=table-container]]:flex-1 lg:[&>[data-slot=table-container]]:overflow-y-auto lg:[&>[data-slot=table-container]:has(tbody:empty)]:flex-none lg:[&_thead]:sticky lg:[&_thead]:top-0 lg:[&_thead]:z-20";

/**
 * The frame of a list (spec 055): edge to edge, ruled above and below only; a
 * 40px bar with the search, the filters and, at its right, the list's action
 * (28px controls; spec 064), the table, then a
 * 40px bar with the count and a note at its left and the pager at its right
 * (spec 059). A bar with nothing to show is left out.
 * `inset`: inside a cell or a card, which rules it above; its foot keeps a rule
 * below, in a 41st pixel, so its upper rule is where a framed list's is.
 * `fill` (spec 057): the frame takes the height it is given; the bars and the
 * table head stay put and the rows scroll. Its parents must bound the height
 * (`Fill`).
 */
export function ListFrame({
  bar,
  count,
  pager,
  note,
  inset,
  fill,
  className,
  children,
  ...rest
}: {
  bar?: ReactNode;
  count?: ReactNode;
  pager?: ReactNode;
  /** A hint in the foot, after the count. */
  note?: ReactNode;
  inset?: boolean;
  fill?: boolean;
  className?: string;
  children: ReactNode;
  "aria-label"?: string;
}) {
  return (
    <TableFrame {...rest} role="region" className={cn("rounded-none border-x-0", inset && "border-y-0", fill && filled, className)}>
      {bar && <div className="flex min-h-10 shrink-0 flex-wrap items-center gap-2 border-b bg-muted/30 px-4 py-1">{bar}</div>}
      {children}
      {(pager || note || count !== undefined) && (
        <div className={cn("relative mt-auto flex h-10 shrink-0 items-center gap-3 border-t bg-muted/30 px-4 text-sm text-muted-foreground", inset && "h-[41px] border-b")}>
          {count !== undefined && <span className="font-mono text-xs whitespace-nowrap tabular-nums">{count}</span>}
          <span className="mr-auto min-w-0 truncate">{note}</span>
          {pager}
        </div>
      )}
    </TableFrame>
  );
}
