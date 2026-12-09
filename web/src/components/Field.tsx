import { cloneElement, isValidElement, useId, type ReactElement, type ReactNode } from "react";
import { Label } from "@/components/ui/label";
import { cn } from "@/lib/utils";

type ControlProps = { id?: string; "aria-invalid"?: boolean; "aria-describedby"?: string };

/** A labelled form control with optional help text and a field error under it. */
export function Field({
  label,
  help,
  error,
  className,
  children,
}: {
  label: ReactNode;
  help?: ReactNode;
  error?: string;
  className?: string;
  children: ReactElement<ControlProps>;
}) {
  const id = useId();
  const hint = `${id}-hint`;
  const control = isValidElement(children)
    ? cloneElement(children, {
        id,
        "aria-invalid": error ? true : undefined,
        "aria-describedby": help || error ? hint : undefined,
      })
    : children;
  return (
    <div className={cn("flex min-w-0 flex-col gap-1.5 [&>[data-slot=select-trigger]]:w-full", className)}>
      <Label htmlFor={id}>{label}</Label>
      {control}
      {(error || help) && (
        <p id={hint} className={cn("text-xs", error ? "text-destructive" : "text-muted-foreground")}>
          {error || help}
        </p>
      )}
    </div>
  );
}
