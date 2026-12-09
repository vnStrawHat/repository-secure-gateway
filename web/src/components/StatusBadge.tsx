import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";
import { dots, tints, type Tone } from "./tones";

export type { Tone };

/** A status (spec 057): a dot and a text label on the tint of its tone, never colour alone. `severe` (malicious, critical) is filled. */
export function StatusBadge({ tone, label, className }: { tone: Tone; label: string; className?: string }) {
  return (
    <Badge variant="outline" className={cn("whitespace-nowrap", tone !== "neutral" && "border-transparent", tints[tone], className)}>
      <span aria-hidden="true" className={cn("size-1.5 rounded-full", dots[tone])} />
      {label}
    </Badge>
  );
}
