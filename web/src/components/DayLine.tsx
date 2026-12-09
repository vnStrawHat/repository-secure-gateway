import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { day } from "@/lib/dates";

/**
 * One count per day as a line (spec 069): `counts` oldest first, the last
 * being today. One series, so no legend: the cell's title names it. A day
 * shows its date and count on hover; `label` says the whole to a screen
 * reader, and the totals beside the plot are its text view.
 */
export function DayLine({ counts, unit, label }: { counts: number[]; unit: string; label: string }) {
  const n = counts.length;
  const max = Math.max(1, ...counts);
  // The baseline, the top, and the middle where it is a whole count.
  const ticks = max % 2 ? [0, max] : [0, max / 2, max];
  const date = (i: number) => {
    const d = new Date();
    d.setDate(d.getDate() - (n - 1 - i));
    return day(d.toISOString());
  };
  return (
    <div className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-2 gap-y-1">
      <div aria-hidden="true" className="relative h-24 min-w-4 font-mono text-xs text-muted-foreground tabular-nums">
        {ticks.map((t) => (
          <span key={t} className="absolute right-0 translate-y-1/2 leading-none" style={{ bottom: `${(t / max) * 100}%` }}>
            {t}
          </span>
        ))}
      </div>
      <div role="img" aria-label={label} className="relative h-24">
        {ticks.map((t) => (
          <div key={t} className="absolute inset-x-0 border-t" style={{ bottom: `${(t / max) * 100}%` }} />
        ))}
        {/* A day is one unit wide and its point sits at its middle, under the column that shows it. */}
        <svg viewBox={`0 0 ${n} ${max}`} preserveAspectRatio="none" className="absolute inset-0 size-full overflow-visible text-(--primary-ink,var(--primary))">
          <polyline
            points={counts.map((v, i) => `${i + 0.5},${max - v}`).join(" ")}
            fill="none"
            stroke="currentColor"
            strokeWidth="2"
            strokeLinejoin="round"
            strokeLinecap="round"
            vectorEffect="non-scaling-stroke"
          />
        </svg>
        <div className="absolute inset-0 grid" style={{ gridTemplateColumns: `repeat(${n}, minmax(0, 1fr))` }}>
          {counts.map((v, i) => (
            <Tooltip key={i}>
              <TooltipTrigger delay={0} render={<div className="group relative" />}>
                <span className="absolute inset-y-0 left-1/2 w-px bg-muted-foreground/40 opacity-0 group-hover:opacity-100" />
                <span
                  className="absolute left-1/2 size-2 -translate-x-1/2 translate-y-1/2 rounded-full bg-(--primary-ink,var(--primary)) opacity-0 ring-2 ring-(--panel,var(--sidebar)) group-hover:opacity-100"
                  style={{ bottom: `${(v / max) * 100}%` }}
                />
              </TooltipTrigger>
              <TooltipContent className="flex-col items-start gap-0.5">
                <span className="font-medium">{date(i)}</span>
                <span className="tabular-nums">
                  {v.toLocaleString("en-US")} {unit}
                  {v === 1 ? "" : "s"}
                </span>
              </TooltipContent>
            </Tooltip>
          ))}
        </div>
      </div>
      <div aria-hidden="true" className="col-start-2 flex justify-between font-mono text-xs text-muted-foreground">
        <span>{date(0)}</span>
        <span>today</span>
      </div>
    </div>
  );
}
