import type { JobStatus } from "@/api/types";
import type { Tone } from "@/components/StatusBadge";

const days = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"];
const num = (s: string) => /^\d+$/.test(s);
const two = (s: string) => s.padStart(2, "0");

/**
 * A 5-field cron schedule in plain words for the common shapes ("daily at
 * 03:30"); "" for anything else (the cron text is always shown beside it).
 */
export function cronText(expr: string): string {
  const f = expr.trim().split(/\s+/);
  if (f.length !== 5) return "";
  const [m, h, dom, mon, dow] = f;
  if (mon !== "*") return "";
  const step = (s: string) => /^\*\/\d+$/.test(s) && s.slice(2);
  const any = (...xs: string[]) => xs.every((x) => x === "*");
  if (any(m, h, dom, dow)) return "every minute";
  if (step(m) && any(h, dom, dow)) return `every ${step(m)} minutes`;
  if (!num(m)) return "";
  const at = `${two(h)}:${two(m)}`;
  if (any(h, dom, dow)) return `hourly at :${two(m)}`;
  if (step(h) && any(dom, dow)) return `every ${step(h)} hours at :${two(m)}`;
  if (!num(h)) return "";
  if (any(dom, dow)) return `daily at ${at}`;
  if (dom === "*" && num(dow) && Number(dow) <= 7) return `weekly on ${days[Number(dow)]} at ${at}`;
  if (dom === "*" && dow === "1-5") return `weekdays at ${at}`;
  if (num(dom) && dow === "*") return `monthly on day ${dom} at ${at}`;
  return "";
}

const statuses: Record<string, { tone: Tone; label: string }> = {
  queued: { tone: "neutral", label: "Queued" },
  running: { tone: "info", label: "Running" },
  succeeded: { tone: "positive", label: "Succeeded" },
  failed: { tone: "danger", label: "Failed" },
  cancelled: { tone: "warning", label: "Cancelled" },
};

export function jobStatusView(s: JobStatus | string): { tone: Tone; label: string } {
  return statuses[s] ?? { tone: "neutral", label: s || "Unknown" };
}

export const jobStatuses: JobStatus[] = ["queued", "running", "succeeded", "failed", "cancelled"];

/** Whether a job can be cancelled: queued or running, and not a blob store move (spec 034). */
export function cancellable(j: { status: JobStatus | string; type: string }): boolean {
  return (j.status === "queued" || j.status === "running") && j.type !== "repo-move-blobstore";
}

/** Intel sync schedules are set on the intel source. */
export function editable(taskName: string): boolean {
  return !taskName.startsWith("intel-sync:");
}

/** How long a job ran: "850 ms", "12 s", "3 min 4 s", "1 h 2 min"; "—" before it started or while it runs. */
export function duration(started: string | null, finished: string | null): string {
  if (!started || !finished) return "—";
  const ms = new Date(finished).getTime() - new Date(started).getTime();
  if (ms < 1000) return `${Math.max(0, ms)} ms`;
  const s = Math.round(ms / 1000);
  if (s < 60) return `${s} s`;
  if (s < 3600) return `${Math.floor(s / 60)} min ${s % 60} s`;
  return `${Math.floor(s / 3600)} h ${Math.floor((s % 3600) / 60)} min`;
}

/** The tab a URL opens (spec 057): a link that carries a job filter means the job history. */
export function tasksTab(params: URLSearchParams): "schedules" | "jobs" {
  return params.get("tab") === "jobs" || params.has("task") || params.has("status") ? "jobs" : "schedules";
}
