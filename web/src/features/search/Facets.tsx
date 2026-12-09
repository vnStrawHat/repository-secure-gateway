import type { Facet } from "@/api/types";
import { cn } from "@/lib/utils";

/**
 * One facet: values with their counts; clicking toggles the filter. An active
 * value the server did not list (a group, or past the top 20) stays shown so it can be cleared.
 */
export function FacetList({
  title,
  values,
  active,
  onChange,
}: {
  title: string;
  values: Facet[];
  active: string;
  onChange: (v: string) => void;
}) {
  const shown = active && !values.some((v) => v.value === active) ? [{ value: active, count: -1 }, ...values] : values;
  return (
    <fieldset className="flex min-w-0 flex-col pb-2">
      <legend className="px-4 pt-3 pb-1 text-sm font-medium">{title}</legend>
      {shown.length === 0 && <span className="px-4 py-1 text-sm text-muted-foreground">none</span>}
      {shown.map((v) => (
        <button
          key={v.value}
          type="button"
          aria-pressed={active === v.value}
          onClick={() => onChange(active === v.value ? "" : v.value)}
          className={cn(
            "flex h-7 items-center justify-between gap-2 px-4 text-left",
            active === v.value ? "bg-(--primary-ink,var(--primary))/10 text-(--primary-ink,var(--primary))" : "hover:bg-muted/50",
          )}
        >
          <span className="min-w-0 truncate font-mono text-xs">{v.value}</span>
          {v.count >= 0 && (
            <span className="font-mono text-xs text-muted-foreground tabular-nums">{v.count.toLocaleString("en-US")}</span>
          )}
        </button>
      ))}
    </fieldset>
  );
}
