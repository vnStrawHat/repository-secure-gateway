import { Check, Copy } from "lucide-react";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { copyText } from "@/lib/clipboard";
import { cn } from "@/lib/utils";

export function CopyButton({
  text,
  label = "Copy",
  ariaLabel,
  icon,
  className,
}: {
  text: string;
  label?: string;
  ariaLabel?: string;
  /** In a table row: a 24px icon button, its label a tooltip (spec 059). */
  icon?: boolean;
  className?: string;
}) {
  const [state, setState] = useState<"idle" | "done" | "failed">("idle");
  async function copy() {
    try {
      await copyText(text);
      setState("done");
    } catch {
      setState("failed");
    }
    setTimeout(() => setState("idle"), 1500);
  }
  const text_ = state === "done" ? "Copied" : state === "failed" ? "Copy failed" : label;
  if (icon) {
    return (
      <Tooltip>
        <TooltipTrigger render={<Button type="button" variant="outline" size="icon-xs" onClick={copy} aria-label={ariaLabel ?? label} className={cn("text-muted-foreground", className)} />}>
          {state === "done" ? <Check aria-hidden="true" /> : <Copy aria-hidden="true" />}
          <span className="sr-only" aria-live="polite">
            {state === "idle" ? "" : text_}
          </span>
        </TooltipTrigger>
        <TooltipContent>{text_}</TooltipContent>
      </Tooltip>
    );
  }
  return (
    <Button
      type="button"
      variant="outline"
      size="xs"
      onClick={copy}
      aria-label={ariaLabel}
      className={cn("font-normal text-muted-foreground", className)}
    >
      <span aria-live="polite">{text_}</span>
    </Button>
  );
}
