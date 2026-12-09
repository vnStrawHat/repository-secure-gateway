import type { ReactNode } from "react";
import { Checkbox } from "@/components/ui/checkbox";
import { cn } from "@/lib/utils";

export type CheckOption = { value: string; hint?: string };

/**
 * A labelled multi-select: one checkbox per option, in a scrolling box.
 * `inline` lays short option lists (actions) out in a row without the box.
 */
export function CheckList({
  label,
  options,
  selected,
  onChange,
  disabled,
  help,
  error,
  empty = "Nothing to choose from.",
  inline,
}: {
  label: ReactNode;
  options: CheckOption[];
  selected: string[];
  onChange: (next: string[]) => void;
  disabled?: boolean;
  help?: ReactNode;
  error?: string;
  empty?: string;
  inline?: boolean;
}) {
  const toggle = (v: string, on: boolean) => onChange(on ? [...selected, v] : selected.filter((s) => s !== v));
  return (
    <fieldset className="flex min-w-0 flex-col gap-1.5" disabled={disabled} aria-invalid={error ? true : undefined}>
      <legend className="mb-1.5 text-sm leading-none font-medium">{label}</legend>
      <div
        className={cn(
          inline
            ? "flex flex-wrap gap-x-4 gap-y-1.5"
            : "flex max-h-44 flex-col gap-0.5 overflow-y-auto rounded-lg border border-input px-2.5 py-2",
          error && !inline && "border-destructive",
        )}
      >
        {options.length === 0 && <span className="text-sm text-muted-foreground">{empty}</span>}
        {options.map((o) => (
          <label key={o.value} className="flex min-w-0 items-center gap-2 py-0.5 text-sm" title={o.hint}>
            <Checkbox checked={selected.includes(o.value)} onCheckedChange={(on) => toggle(o.value, on)} />
            <span className="shrink-0 font-mono">{o.value}</span>
            {o.hint && <span className="min-w-0 truncate text-xs text-muted-foreground">{o.hint}</span>}
          </label>
        ))}
      </div>
      {(error || help) && <p className={cn("text-xs", error ? "text-destructive" : "text-muted-foreground")}>{error || help}</p>}
    </fieldset>
  );
}
