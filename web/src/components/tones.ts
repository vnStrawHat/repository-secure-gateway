// The tone map (spec 057): one set of colours for statuses, row actions and
// HTTP methods. A tone is never the only signal: a badge keeps its label, a
// button its icon and label.
export type Tone = "positive" | "warning" | "danger" | "severe" | "info" | "neutral";

/** The dot of a status badge. */
export const dots: Record<Tone, string> = {
  positive: "bg-emerald-500",
  warning: "bg-amber-500",
  danger: "bg-destructive",
  severe: "bg-white",
  info: "bg-(--primary-ink,var(--primary))",
  neutral: "bg-muted-foreground/50",
};

/** Ground and text of a badge or a button in a tone; `severe` is filled, `neutral` has none. */
export const tints: Record<Tone, string> = {
  positive: "bg-emerald-500/10 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-400",
  warning: "bg-amber-500/10 text-amber-800 dark:bg-amber-500/15 dark:text-amber-400",
  danger: "bg-destructive/10 text-red-700 dark:bg-destructive/20 dark:text-destructive",
  severe: "bg-red-700 text-white",
  info: "bg-(--primary-ink,var(--primary))/10 text-(--primary-ink,var(--primary)) dark:bg-(--primary-ink,var(--primary))/20",
  neutral: "",
};
