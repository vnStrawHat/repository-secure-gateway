import { Button } from "@/components/ui/button";
import { Combobox, ComboboxContent, ComboboxEmpty, ComboboxInput, ComboboxItem, ComboboxList, ComboboxTrigger, ComboboxValue } from "@/components/ui/combobox";
import { cn } from "@/lib/utils";

/**
 * A select with a search field as the first row of its popup (spec 066), for a
 * list too long to scan: the kit's combobox behind a 28px trigger. `all` is the
 * choice that stands for no value. A value that is not among `options` is
 * still shown and can be picked again.
 */
export function SearchSelect({
  value,
  onChange,
  options,
  all,
  search,
  mono,
  className,
  "aria-label": label,
}: {
  value: string;
  onChange: (value: string) => void;
  options: string[];
  all: string;
  /** The placeholder of the search field. */
  search: string;
  /** The values are identifiers: set in the mono face. `all` is not. */
  mono?: boolean;
  className?: string;
  "aria-label": string;
}) {
  const items = [all, ...(value && !options.includes(value) ? [value] : []), ...options];
  return (
    <Combobox items={items} value={value || all} onValueChange={(v) => onChange(!v || v === all ? "" : v)}>
      <ComboboxTrigger render={<Button variant="outline" size="sm" className={cn("justify-between gap-2 font-normal", mono && value && "font-mono text-xs", className)} />} aria-label={label}>
        <span className="truncate">
          <ComboboxValue />
        </span>
      </ComboboxTrigger>
      <ComboboxContent className="min-w-56">
        <ComboboxInput showTrigger={false} placeholder={search} aria-label={search} />
        <ComboboxEmpty>Nothing matches</ComboboxEmpty>
        <ComboboxList>
          {(item: string) => (
            <ComboboxItem key={item} value={item} className={cn(mono && item !== all && "font-mono text-xs")}>
              {item}
            </ComboboxItem>
          )}
        </ComboboxList>
      </ComboboxContent>
    </Combobox>
  );
}
