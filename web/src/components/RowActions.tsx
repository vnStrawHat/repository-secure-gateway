// The actions of a table row (spec 057): one column, pinned at the end while
// the table scrolls sideways, as wide as its buttons. Neutral actions first,
// the one that removes last.
import type { ComponentProps, ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { TableCell, TableHead } from "@/components/ui/table";
import { cn } from "@/lib/utils";

// Opaque, with its own leading rule: the rows pass under it.
const pin = "sticky right-0 w-px shadow-[-1px_0_0_var(--border)]";

export function ActionsHead() {
  return (
    <TableHead className={cn(pin, "z-20 bg-(--table-head)")}>
      <span className="sr-only">Actions</span>
    </TableHead>
  );
}

export function RowActions({ className, children }: { className?: string; children: ReactNode }) {
  return (
    <TableCell className={cn(pin, "z-10 bg-background group-hover/row:bg-(--table-head)", className)}>
      <div className="flex items-center justify-end gap-1">{children}</div>
    </TableCell>
  );
}

// run: starts something (run, test, preview). warn: resets. danger: deletes, revokes, removes.
// The coloured tones sit on the kit's destructive variant and replace its colours class for class.
const tones = {
  neutral: "",
  run: "bg-(--primary-ink,var(--primary))/10 text-(--primary-ink,var(--primary)) hover:bg-(--primary-ink,var(--primary))/20 focus-visible:border-primary/40 focus-visible:ring-primary/20 dark:bg-(--primary-ink,var(--primary))/20 dark:hover:bg-(--primary-ink,var(--primary))/30 dark:focus-visible:ring-primary/40",
  warn: "bg-amber-500/10 text-amber-800 hover:bg-amber-500/20 focus-visible:border-amber-500/40 focus-visible:ring-amber-500/20 dark:bg-amber-500/15 dark:text-amber-400 dark:hover:bg-amber-500/25 dark:focus-visible:ring-amber-500/40",
  danger: "text-red-700 dark:text-destructive",
};

/** One action: a 24px icon button (spec 059). `label` is its accessible name and its tooltip; the child is the icon. */
export function RowAction({
  label,
  tone = "neutral",
  className,
  children,
  ...props
}: { label: string; tone?: keyof typeof tones } & Omit<ComponentProps<typeof Button>, "variant" | "size" | "aria-label">) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={<Button variant={tone === "neutral" ? "outline" : "destructive"} size="icon-xs" aria-label={label} className={cn(tones[tone], className)} {...props} />}
      >
        {children}
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}
