import type { IntelSnapshot, IntelSource } from "@/api/types";
import type { Tone } from "@/components/StatusBadge";

const statuses: Record<string, { tone: Tone; label: string }> = {
  fresh: { tone: "positive", label: "Fresh" },
  stale: { tone: "warning", label: "Stale" },
  failed: { tone: "danger", label: "Failed" },
  never: { tone: "neutral", label: "Never loaded" },
  disabled: { tone: "neutral", label: "Off" },
};

/** What switching an ecosystem off stops (spec 047); package ecosystems also carry the malware records. */
export function offWarning(ecosystem: string): string {
  const malware = ["Maven", "npm", "PyPI", "Go"].includes(ecosystem) ? " and malicious packages" : "";
  return `${ecosystem} advisories${malware} are frozen: no longer synced or re-evaluated. Findings already evaluated stay, and download rules keep blocking by the loaded data until you delete it.`;
}

/** Distributions load only when a repository names them (spec 046). */
export const isDistro = (ecosystem: string) => ["Alpine", "Debian", "Ubuntu", "AlmaLinux", "Rocky Linux", "Red Hat"].includes(ecosystem);

/** Badge for an intel status (spec 004 vocabulary); an unknown value shows as is. */
export function statusView(status: string): { tone: Tone; label: string } {
  return statuses[status] ?? { tone: "neutral", label: status || "Unknown" };
}

const n = (v: number) => v.toLocaleString("en-US");

/** "+124 · ~37 · −2": added, updated, removed of one load. */
export function changes(c: { added?: unknown; updated?: unknown; removed?: unknown }): string {
  if (typeof c.added !== "number" || typeof c.updated !== "number" || typeof c.removed !== "number") return "—";
  return `+${n(c.added)} · ~${n(c.updated)} · −${n(c.removed)}`;
}

export function records(v: unknown): string {
  return typeof v === "number" ? n(v) : "—";
}

/** One line for the source header. */
export function describeSource(s: Pick<IntelSource, "mode" | "schedule">): string {
  const schedule = s.schedule || "not set";
  return s.mode === "online"
    ? `Online sync, schedule ${schedule}`
    : `Import only: files are uploaded here (no outbound connection). Schedule ${schedule}, used in online mode.`;
}

/** The message after an import: a 200 can still carry a failed load. */
export function importOutcome(ecosystem: string, s: IntelSnapshot | undefined): { ok: boolean; text: string } {
  if (s?.status === "failed") return { ok: false, text: s.error || `The ${ecosystem} load failed.` };
  const parts = [`${ecosystem} loaded`];
  if (typeof s?.records === "number") parts.push(`${records(s.records)} records`);
  const c = changes(s ?? {});
  if (c !== "—") parts.push(c);
  return { ok: true, text: parts.join(" · ") };
}
