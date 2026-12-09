import type { RepoRisk } from "@/api/types";
import type { Tone } from "@/components/StatusBadge";
import { severityView } from "@/features/components/model";

/** Finding counts in display order (keys of RiskCounts / RepoRisk). */
export const severityKeys = ["malicious", "critical", "high", "medium", "low", "unknown"] as const;

/** Riskiest first: malicious, then critical, then high; ties keep server order (by name). */
export function sortRisk(rows: RepoRisk[] | null | undefined): RepoRisk[] {
  return [...(rows ?? [])].sort((a, b) => b.malicious - a.malicious || b.critical - a.critical || b.high - a.high);
}

/** Badge for a component's worst severity (MALICIOUS..UNKNOWN). */
export function findingView(severity: string): { tone: Tone; label: string } {
  return severity === "MALICIOUS"
    ? severityView({ kind: "malicious", severity })
    : severityView({ kind: "vulnerability", severity });
}

export type Dated = { kind: string; severity: string; published?: string };

type Counts = Record<(typeof severityKeys)[number], number>;

const keyOf = (a: Dated) => {
  const k = a.kind === "malicious" ? "malicious" : (a.severity || "").toLowerCase();
  return (severityKeys as readonly string[]).includes(k) ? (k as keyof Counts) : "unknown";
};

/**
 * Advisories by publication month (spec 068), in the browser's time zone like
 * the dates of a list: per year that has any, twelve months of counts by
 * severity. `undated` counts those without a usable date.
 */
export function byMonth(advisories: Dated[]): { years: number[]; counts: Record<number, Counts[]>; undated: number } {
  const counts: Record<number, Counts[]> = {};
  let undated = 0;
  for (const a of advisories) {
    const d = new Date(a.published ?? "");
    if (Number.isNaN(d.getTime())) {
      undated++;
      continue;
    }
    counts[d.getFullYear()] ??= Array.from({ length: 12 }, () => ({ malicious: 0, critical: 0, high: 0, medium: 0, low: 0, unknown: 0 }));
    counts[d.getFullYear()][d.getMonth()][keyOf(a)]++;
  }
  return { years: Object.keys(counts).map(Number).sort((a, b) => a - b), counts, undated };
}
