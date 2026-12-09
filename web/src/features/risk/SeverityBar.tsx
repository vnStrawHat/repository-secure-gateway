import type { ReactNode } from "react";
import { Link } from "react-router";
import { cn } from "@/lib/utils";
import { findingView, severityKeys } from "./model";

type Severity = (typeof severityKeys)[number];

/** The fill of each severity, for the bar here and the bars by month. The three red ones step down; the rest are the status tones. */
export const severityFills: Record<Severity, string> = {
  malicious: "bg-destructive",
  critical: "bg-destructive/80",
  high: "bg-destructive/55",
  medium: "bg-amber-500",
  low: "bg-(--primary-ink,var(--primary))",
  unknown: "bg-muted-foreground/50",
};

const n = (v: number) => v.toLocaleString("en-US");

/**
 * Findings by severity (spec 056): the total, one bar with a segment per
 * severity sized by its count, and the figure per severity. A count above
 * zero always has a segment at least 4px wide. `to` makes each figure a link.
 */
export function SeverityBar({
  counts,
  context,
  to,
  ...rest
}: {
  counts: Record<Severity, number>;
  /** What the total counts, after the figure: "findings on 43 stored components". */
  context: ReactNode;
  to?: string;
  "aria-label": string;
}) {
  const total = severityKeys.reduce((sum, k) => sum + counts[k], 0);
  return (
    <section {...rest} className="flex flex-col gap-4 bg-(--panel) p-4">
      <p className="flex flex-wrap items-baseline gap-x-2">
        <span className="text-2xl font-medium tabular-nums">{n(total)}</span>
        <span className="text-sm text-muted-foreground">{context}</span>
      </p>
      <div aria-hidden="true" className="flex h-3 gap-0.5 overflow-hidden rounded-sm bg-muted">
        {severityKeys.map((k) => counts[k] > 0 && <span key={k} style={{ flexGrow: counts[k] }} className={cn("min-w-1 basis-0", severityFills[k])} />)}
      </div>
      <ul className="grid grid-cols-3 gap-x-4 gap-y-2 sm:grid-cols-6">
        {severityKeys.map((k) => {
          const entry = (
            <>
              <span className="flex items-center gap-2 text-sm text-muted-foreground">
                <span aria-hidden="true" className={cn("size-2 rounded-xs", severityFills[k])} />
                {findingView(k.toUpperCase()).label}
              </span>
              <span className={cn("font-medium tabular-nums", counts[k] === 0 && "text-muted-foreground")}>{n(counts[k])}</span>
            </>
          );
          const box = "flex flex-col gap-1";
          return (
            <li key={k}>
              {to ? (
                <Link to={to} data-slot="stat" className={cn(box, "-m-2 rounded-md p-2 text-foreground hover:bg-muted")}>
                  {entry}
                </Link>
              ) : (
                <div className={box}>{entry}</div>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}
