// The gate line (spec 056): a 2px line at the leading edge of a row that
// carries a decision. It goes with the decision's badge or label, never
// instead of it, and takes the badge's colour.
const lines: Record<string, string> = {
  block: "border-l-2 border-l-destructive",
  warn: "border-l-2 border-l-amber-500",
  allow: "border-l-2 border-l-emerald-500",
  pass: "border-l-2 border-l-emerald-500",
};

/** The line for a decision or a check result; one that decided nothing (skipped, excepted) has the border's colour. */
export const gate = (action: string) => lines[action] ?? "border-l-2 border-l-border";
