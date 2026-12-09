import type { ExceptionBody, Format, PolicyException, PolicyRule, RuleBody, RuleScope, Severity } from "@/api/types";
import type { Tone } from "@/components/StatusBadge";

export const severities: Severity[] = ["LOW", "MEDIUM", "HIGH", "CRITICAL"];

export const fixLabels = { any: "Any", available: "Fix available", none: "No fix available" } as const;

/** Rule scopes in the order the picker lists them (spec 030). */
export const scopeLabels: Record<RuleScope, string> = {
  packages: "Package downloads",
  images: "Docker image pulls",
  all: "Packages and images",
};

/** "severity ≥ HIGH or CVSS ≥ 7.0, fix available, incl. UNKNOWN". */
export function conditionSummary(r: Pick<RuleBody, "min_severity" | "min_cvss" | "fix" | "include_unknown">): string {
  const thresholds = [
    r.min_severity && `severity ≥ ${r.min_severity}`,
    r.min_cvss != null && `CVSS ≥ ${r.min_cvss.toFixed(1)}`,
  ].filter(Boolean);
  const parts = [thresholds.join(" or ") || "no threshold"];
  if (r.fix === "available") parts.push("fix available");
  if (r.fix === "none") parts.push("no fix available");
  if (r.include_unknown) parts.push("incl. UNKNOWN");
  return parts.join(", ");
}

export function actionView(a: string): { tone: Tone; label: string } {
  return a === "block" ? { tone: "danger", label: "Block" } : { tone: "warning", label: "Warn" };
}

/** The rule form's state: text inputs stay strings until the body is built. */
export type RuleDraft = Omit<RuleBody, "repository" | "min_severity" | "min_cvss"> & {
  repository: string;
  min_severity: Severity | "";
  min_cvss: string;
};

export function ruleDraft(r?: PolicyRule): RuleDraft {
  if (!r) {
    return {
      name: "",
      repository: "",
      min_severity: "",
      min_cvss: "",
      fix: "any",
      scope: "packages",
      include_unknown: false,
      action: "block",
      enabled: true,
    };
  }
  return {
    name: r.name,
    repository: r.repository ?? "",
    min_severity: r.min_severity ?? "",
    min_cvss: r.min_cvss == null ? "" : String(r.min_cvss),
    fix: r.fix,
    // Servers before spec 030 send none: every rule was a package rule.
    scope: r.scope ?? "packages",
    include_unknown: r.include_unknown,
    action: r.action,
    enabled: r.enabled,
  };
}

/** Only the writable keys (the server rejects unknown ones); empty fields become null. */
export function ruleBody(d: RuleDraft): RuleBody {
  const cvss = d.min_cvss.trim();
  return {
    name: d.name.trim(),
    repository: d.repository || null,
    min_severity: d.min_severity || null,
    min_cvss: cvss === "" ? null : Number(cvss),
    fix: d.fix,
    scope: d.scope,
    include_unknown: d.include_unknown,
    action: d.action,
    enabled: d.enabled,
  };
}

/** Exception fields that a screen or an address prefills. */
export const prefillKeys = ["repository", "format", "package", "versions", "advisory_id"] as const;

export type ExceptionDraft = { [K in (typeof prefillKeys)[number]]: string } & { reason: string; expires: string };

const formatKeys: Format[] = ["maven", "npm", "pypi", "go", "docker", "helm"];

export function exceptionDraft(q: URLSearchParams = new URLSearchParams()): ExceptionDraft {
  const format = q.get("format") ?? "";
  return {
    repository: q.get("repository") ?? "",
    format: formatKeys.includes(format as Format) ? format : "maven",
    package: q.get("package") ?? "",
    versions: q.get("versions") ?? "",
    advisory_id: q.get("advisory_id") ?? "",
    reason: "",
    expires: "",
  };
}

/** True when the query carries an "Add exception" prefill. */
export const hasPrefill = (q: URLSearchParams) => prefillKeys.some((k) => q.has(k));

/** The expiry date (YYYY-MM-DD) means "until the end of that day" in the browser's time zone. */
export function exceptionBody(d: ExceptionDraft): ExceptionBody {
  return {
    repository: d.repository || null,
    format: d.format as Format,
    package: d.package.trim(),
    versions: d.versions.trim(),
    advisory_id: d.advisory_id.trim(),
    reason: d.reason.trim(),
    expires_at: d.expires ? new Date(`${d.expires}T23:59:59`).toISOString() : null,
  };
}

/** Rows of one tab; filtered here too, so a server that ignores `expired` still splits them. */
export const exceptionsOf = (all: PolicyException[] | null | undefined, expired: boolean) =>
  (all ?? []).filter((e) => e.expired === expired);
