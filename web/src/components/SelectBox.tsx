import { Children, Fragment, isValidElement, type ReactNode } from "react";
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useFieldsetDisabled } from "@/hooks/use-fieldset-disabled";
import { cn } from "@/lib/utils";

type OptionProps = { value: string; disabled?: boolean; children: ReactNode };

/** One choice of a `SelectBox`. It renders nothing itself: the box reads its props. */
export function Option(_: OptionProps) {
  return null;
}

function options(children: ReactNode): OptionProps[] {
  return Children.toArray(children).flatMap((c) =>
    !isValidElement(c) ? [] : c.type === Fragment ? options((c.props as { children?: ReactNode }).children) : [c.props as OptionProps],
  );
}

/**
 * A select (spec 059): the kit's `Select` with the shape of a plain one:
 * `value`, `onChange(value)` and `Option` children. It is as wide as its
 * value unless `className` says otherwise; a `Field` stretches it. It follows
 * a disabled `<fieldset>` around it.
 */
export function SelectBox({
  value,
  onChange,
  size,
  className,
  disabled,
  required,
  children,
  ...trigger
}: {
  value: string | undefined;
  onChange: (value: string) => void;
  size?: "sm" | "default";
  className?: string;
  disabled?: boolean;
  required?: boolean;
  children: ReactNode;
  id?: string;
  "aria-label"?: string;
  "aria-invalid"?: boolean;
  "aria-describedby"?: string;
}) {
  const items = options(children);
  const [ref, off] = useFieldsetDisabled<HTMLButtonElement>();
  return (
    <Select
      items={items.map((o) => ({ value: o.value, label: o.children }))}
      value={value ?? ""}
      onValueChange={(v) => onChange(v as string)}
      disabled={disabled || off}
      required={required}
    >
      <SelectTrigger ref={ref} size={size} className={cn("max-w-full", className)} {...trigger}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent alignItemWithTrigger={false} align="start">
        <SelectGroup>
          {items.map((o) => (
            <SelectItem key={o.value} value={o.value} disabled={o.disabled}>
              {o.children}
            </SelectItem>
          ))}
        </SelectGroup>
      </SelectContent>
    </Select>
  );
}
