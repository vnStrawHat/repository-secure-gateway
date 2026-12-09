import { ChevronLeft, ChevronRight } from "lucide-react";
import { useState } from "react";
import { Cell } from "@/components/panel";
import { Button } from "@/components/ui/button";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import { byMonth, findingView, severityKeys, type Dated } from "./model";
import { severityFills } from "./SeverityBar";

const names = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
const full = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];
const label = (k: string) => findingView(k.toUpperCase()).label;

/**
 * Advisories by month (spec 068): twelve bars, the months of one year by
 * publication date, each stacked by severity with the worst at the baseline,
 * in the fills of `SeverityBar`. It opens on the latest year that has any and
 * steps through the years that do. The list beside it is its table view.
 */
export function SeverityMonths({ advisories }: { advisories: Dated[] }) {
  const { years, counts, undated } = byMonth(advisories);
  const [picked, setPicked] = useState<number>();
  const year = picked ?? years[years.length - 1];
  const at = years.indexOf(year);
  const months = counts[year] ?? [];
  const sum = (m: Record<string, number>) => severityKeys.reduce((n, k) => n + m[k], 0);
  const max = Math.max(1, ...months.map(sum));
  // The baseline, the top, and the middle where it is a whole count.
  const ticks = max % 2 ? [0, max] : [0, max / 2, max];
  const shown = severityKeys.filter((k) => years.some((y) => counts[y].some((m) => m[k] > 0)));
  return (
    <Cell
      title="Advisories by month"
      note={year}
      action={
        years.length > 1 && (
          <span className="flex gap-1">
            <Button variant="outline" size="icon-xs" aria-label="Earlier year" disabled={at <= 0} onClick={() => setPicked(years[at - 1])}>
              <ChevronLeft aria-hidden="true" />
            </Button>
            <Button variant="outline" size="icon-xs" aria-label="Later year" disabled={at >= years.length - 1} onClick={() => setPicked(years[at + 1])}>
              <ChevronRight aria-hidden="true" />
            </Button>
          </span>
        )
      }
      body="gap-3"
    >
      {years.length === 0 ? (
        <p className="text-sm text-muted-foreground">No advisory of this package has a publication date</p>
      ) : (
        <div className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-2 gap-y-1">
          <div aria-hidden="true" className="relative h-32 min-w-4 font-mono text-xs text-muted-foreground tabular-nums">
            {ticks.map((t) => (
              <span key={t} className="absolute right-0 translate-y-1/2 leading-none" style={{ bottom: `${(t / max) * 100}%` }}>
                {t}
              </span>
            ))}
          </div>
          <div className="relative h-32">
            {ticks.map((t) => (
              <div key={t} aria-hidden="true" className="absolute inset-x-0 border-t" style={{ bottom: `${(t / max) * 100}%` }} />
            ))}
            <ol aria-label={`Advisories published in ${year}, by month`} className="relative grid h-full grid-cols-12">
              {months.map((m, i) => {
                const n = sum(m);
                const parts = severityKeys.filter((k) => m[k] > 0);
                return (
                  <li key={i} className="flex min-w-0">
                    {n > 0 && (
                      <Tooltip>
                        <TooltipTrigger
                          delay={0}
                          render={
                            <button
                              type="button"
                              aria-label={`${full[i]} ${year}: ${parts.map((k) => `${m[k]} ${label(k)}`).join(", ")}`}
                              className="flex min-w-0 flex-1 flex-col justify-end rounded-sm px-1 outline-none hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring/50"
                            />
                          }
                        >
                          {/* Worst first in the list, so reversed it sits on the baseline. 2px of the surface between segments. */}
                          <span className="mx-auto flex w-full max-w-6 flex-col-reverse gap-0.5 overflow-hidden rounded-t-sm" style={{ height: `${(n / max) * 100}%` }}>
                            {parts.map((k) => (
                              <span key={k} style={{ flexGrow: m[k] }} className={cn("min-h-0.5 basis-0", severityFills[k])} />
                            ))}
                          </span>
                        </TooltipTrigger>
                        <TooltipContent className="flex-col items-start gap-0.5">
                          <span className="font-medium">
                            {full[i]} {year}
                          </span>
                          {parts.map((k) => (
                            <span key={k} className="tabular-nums">
                              {label(k)} {m[k]}
                            </span>
                          ))}
                        </TooltipContent>
                      </Tooltip>
                    )}
                  </li>
                );
              })}
            </ol>
          </div>
          <div aria-hidden="true" className="col-start-2 grid grid-cols-12 text-center font-mono text-xs text-muted-foreground">
            {names.map((n) => (
              <span key={n} className="truncate">
                {n}
              </span>
            ))}
          </div>
        </div>
      )}
      <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
        {shown.map((k) => (
          <li key={k} className="flex items-center gap-1.5">
            <span aria-hidden="true" className={cn("size-2 rounded-xs", severityFills[k])} />
            {label(k)}
          </li>
        ))}
        {undated > 0 && <li>{undated} without a date</li>}
      </ul>
    </Cell>
  );
}
