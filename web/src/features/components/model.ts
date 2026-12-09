import type { AffectedRange, CheckResult, ComponentVersion, Format, ImageFinding } from "@/api/types";
import type { Tone } from "@/components/StatusBadge";

const scanStates: Record<string, { tone: Tone; label: string }> = {
  pending: { tone: "neutral", label: "Scan pending" },
  scanned: { tone: "info", label: "Scanned" },
  // Not "clean": the image could not be scanned.
  "no-data": { tone: "warning", label: "Scanner database not downloaded yet" },
  unsupported: { tone: "neutral", label: "Unsupported" },
  failed: { tone: "danger", label: "Scan failed" },
};

/** Badge for an image scan state (spec 030). */
export function scanStatusView(status: string): { tone: Tone; label: string } {
  return scanStates[status] ?? { tone: "neutral", label: status || "Unknown" };
}

/**
 * Where a finding was found, short: the scanner names an OS target by the image
 * reference plus "(os version)", which is noise here; a language file stays as is.
 */
export function findingTarget(target: string | undefined): string {
  if (!target) return "—";
  const os = /@sha256:[0-9a-f]+ \((.+)\)$/.exec(target);
  return os ? os[1] : target;
}

/** The vendor's status as words: "will_not_fix" → "Will not fix"; none → "—". */
export function vendorStatus(s: string | undefined): string {
  if (!s) return "—";
  const w = s.replaceAll("_", " ");
  return w[0].toUpperCase() + w.slice(1);
}

const severityRank: Record<string, number> = { CRITICAL: 4, HIGH: 3, MEDIUM: 2, LOW: 1 };
/** What a severity column sorts by: malicious above CRITICAL, down to LOW, then unknown. */
export const severityOrder = (a: { kind?: string; severity?: string }) => (a.kind === "malicious" ? 5 : (severityRank[(a.severity || "").toUpperCase()] ?? 0));
const sev = (f: ImageFinding) => (f.severity || "UNKNOWN").toUpperCase();

/** Severities present, most severe first, with counts: the findings filter's options. */
export function severityCounts(fs: ImageFinding[] | null | undefined): { severity: string; count: number }[] {
  const m = new Map<string, number>();
  for (const f of fs ?? []) m.set(sev(f), (m.get(sev(f)) ?? 0) + 1);
  return [...m]
    .map(([severity, count]) => ({ severity, count }))
    .sort((a, b) => (severityRank[b.severity] ?? 0) - (severityRank[a.severity] ?? 0));
}

/** Findings of one severity ("" = all), most severe first, then those with a fix, then by CVSS and id. */
export function sortFindings(fs: ImageFinding[] | null | undefined, severity = ""): ImageFinding[] {
  return (fs ?? [])
    .filter((f) => !severity || sev(f) === severity)
    .sort(
      (a, b) =>
        (severityRank[sev(b)] ?? 0) - (severityRank[sev(a)] ?? 0) ||
        Number(b.has_fix) - Number(a.has_fix) ||
        (b.cvss ?? -1) - (a.cvss ?? -1) ||
        a.id.localeCompare(b.id),
    );
}

const decisions: Record<string, { tone: Tone; label: string }> = {
  allow: { tone: "positive", label: "Allowed" },
  warn: { tone: "warning", label: "Warn" },
  block: { tone: "danger", label: "Blocked" },
};

export function decisionView(action: string): { tone: Tone; label: string } {
  return decisions[action] ?? { tone: "neutral", label: action || "Unknown" };
}

const steps: Record<string, { tone: Tone; label: string }> = {
  pass: { tone: "positive", label: "Passed" },
  warn: { tone: "warning", label: "Warn" },
  block: { tone: "danger", label: "Blocked" },
  excepted: { tone: "info", label: "Exception" },
  skipped: { tone: "neutral", label: "Skipped" },
};

export function stepView(result: string): { tone: Tone; label: string } {
  return steps[result] ?? { tone: "neutral", label: result || "Unknown" };
}

export const checkTitles: Record<string, string> = {
  malicious: "Malicious packages",
  whitelist: "Repository whitelist",
  rules: "Policy rules",
};

/** Severity badge (spec 004: Critical/High/Medium/Low/Unknown); malicious advisories read "Malicious". */
export function severityView(a: { kind: string; severity: string }): { tone: Tone; label: string } {
  if (a.kind === "malicious") return { tone: "severe", label: "Malicious" };
  const s = (a.severity || "UNKNOWN").toUpperCase();
  const label = s[0] + s.slice(1).toLowerCase();
  if (s === "CRITICAL" || s === "HIGH") return { tone: "danger", label };
  if (s === "MEDIUM") return { tone: "warning", label };
  if (s === "LOW") return { tone: "info", label };
  return { tone: "neutral", label };
}

/** A stretch of affected versions as a constraint: ">= 3.0.0, < 3.0.2"; "all versions" when it has no bound. */
export function rangeText(r: AffectedRange): string {
  const from = r.introduced && r.introduced !== "0" ? `>= ${r.introduced}` : "";
  const to = r.fixed ? `< ${r.fixed}` : r.last_affected ? `<= ${r.last_affected}` : r.limit ? `< ${r.limit}` : "";
  return [from, to].filter(Boolean).join(", ") || "all versions";
}

/** The newest allowed version other than `except`: the first `allow` row in server order (newest first). */
export function newestAllowed(versions: ComponentVersion[] | null | undefined, except = ""): string | undefined {
  return (versions ?? []).find((v) => v.action === "allow" && v.version !== except)?.version;
}

/**
 * What to do about a version that is not plainly allowed: `use` is the newest
 * allowed stored version; `remedy` says who can let a blocked one through
 * (an exception, or a whitelist entry when the whitelist blocked it).
 */
export function nextStep(
  c: Pick<CheckResult, "action" | "steps">,
  versions: ComponentVersion[] | null | undefined,
  version: string,
): { use?: string; remedy?: "exception" | "whitelist" } {
  if (c.action === "allow") return {};
  const use = newestAllowed(versions, version);
  if (c.action !== "block") return { use };
  const by = (c.steps ?? []).find((s) => s.result === "block")?.check;
  return { use, remedy: by === "whitelist" ? "whitelist" : "exception" };
}

/** Formats whose coordinate has a namespace: Maven group ID, npm scope. */
export const namespaceLabel = (f: string) =>
  ({ maven: "Group ID", npm: "Scope", apk: "Source package", apt: "Source package", yum: "Architecture" })[f] ?? "";

/**
 * The namespace and name of a coordinate typed in the check form. A full
 * `group:artifact` (Maven) or `@scope/name` (npm) in the name field is split;
 * an npm scope gets its `@` (the server stores it with one).
 */
export function splitCoordinate(format: Format | string, namespace: string, name: string): { namespace: string; name: string } {
  let ns = namespace.trim();
  let n = name.trim();
  if (format === "maven" && !ns && n.includes(":")) [ns, n] = n.split(":", 2);
  if (format === "npm" && !ns && n.startsWith("@") && n.includes("/")) [ns, n] = n.split("/", 2);
  if (format === "npm" && ns && !ns.startsWith("@")) ns = `@${ns}`;
  if ((format === "apk" || format === "apt") && !ns) ns = n; // advisories name the source package; most packages are their own source
  if (!namespaceLabel(format)) ns = "";
  return { namespace: ns, name: n };
}

/** A package as users write it: `group:artifact` (Maven), `@scope/name` (npm), else the name. */
export function packageName(format: string, namespace: string, name: string): string {
  if (!namespace) return name;
  return `${namespace}${format === "maven" ? ":" : "/"}${name}`;
}

/** Link to the component screen of a repository. */
export function componentLink(repo: string, namespace: string, name: string, version = ""): string {
  const q = new URLSearchParams();
  if (namespace) q.set("namespace", namespace);
  q.set("name", name);
  if (version) q.set("version", version);
  return `/repositories/${encodeURIComponent(repo)}/components?${q}`;
}
