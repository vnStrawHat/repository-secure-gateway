import { expect, test } from "bun:test";
import type { PolicyException, PolicyRule } from "@/api/types";
import {
  actionView,
  conditionSummary,
  exceptionBody,
  exceptionDraft,
  exceptionsOf,
  hasPrefill,
  ruleBody,
  ruleDraft,
} from "./model";

const rule: PolicyRule = {
  id: 7,
  name: "Block high",
  repository: null,
  min_severity: "HIGH",
  min_cvss: 7,
  fix: "available",
  scope: "images",
  include_unknown: true,
  action: "block",
  enabled: true,
  created_at: "2026-12-01T00:00:00Z",
  updated_at: "2026-12-01T00:00:00Z",
};

test("conditionSummary", () => {
  expect(conditionSummary(rule)).toBe("severity ≥ HIGH or CVSS ≥ 7.0, fix available, incl. UNKNOWN");
  expect(conditionSummary({ min_severity: "CRITICAL", min_cvss: null, fix: "any", include_unknown: false })).toBe(
    "severity ≥ CRITICAL",
  );
  expect(conditionSummary({ min_severity: null, min_cvss: 9.5, fix: "none", include_unknown: false })).toBe(
    "CVSS ≥ 9.5, no fix available",
  );
  expect(conditionSummary({ min_severity: null, min_cvss: 0, fix: "any", include_unknown: false })).toBe("CVSS ≥ 0.0");
});

test("actionView", () => {
  expect(actionView("block")).toEqual({ tone: "danger", label: "Block" });
  expect(actionView("warn")).toEqual({ tone: "warning", label: "Warn" });
});

test("ruleBody keeps only writable keys and turns empty fields into null", () => {
  expect(ruleBody(ruleDraft(rule))).toEqual({
    name: "Block high",
    repository: null,
    min_severity: "HIGH",
    min_cvss: 7,
    fix: "available",
    scope: "images",
    include_unknown: true,
    action: "block",
    enabled: true,
  });
  // A rule from a server without scopes stays a package rule.
  expect(ruleBody(ruleDraft({ ...rule, scope: undefined as never })).scope).toBe("packages");
  const d = { ...ruleDraft(), name: "  Warn npm ", repository: "npm-proxy", min_cvss: " 6.5 ", action: "warn" as const };
  expect(ruleBody(d)).toEqual({
    name: "Warn npm",
    repository: "npm-proxy",
    min_severity: null,
    min_cvss: 6.5,
    fix: "any",
    scope: "packages",
    include_unknown: false,
    action: "warn",
    enabled: true,
  });
});

test("exceptionDraft reads a prefill", () => {
  const q = new URLSearchParams({ repository: "npm-proxy", format: "npm", package: "@demo/kit", versions: "2.4.0" });
  expect(hasPrefill(q)).toBe(true);
  expect(hasPrefill(new URLSearchParams("tab=expired"))).toBe(false);
  expect(exceptionDraft(q)).toEqual({
    repository: "npm-proxy",
    format: "npm",
    package: "@demo/kit",
    versions: "2.4.0",
    advisory_id: "",
    reason: "",
    expires: "",
  });
  expect(exceptionDraft(new URLSearchParams("format=bogus")).format).toBe("maven");
});

test("exceptionBody: global scope is null, expiry is the end of the chosen local day", () => {
  const d = { ...exceptionDraft(), package: " com.example:* ", reason: " vendor fix pending ", expires: "2027-01-15" };
  expect(exceptionBody(d)).toEqual({
    repository: null,
    format: "maven",
    package: "com.example:*",
    versions: "",
    advisory_id: "",
    reason: "vendor fix pending",
    expires_at: new Date("2027-01-15T23:59:59").toISOString(),
  });
  expect(exceptionBody({ ...d, expires: "" }).expires_at).toBeNull();
});

test("exceptionsOf splits by the expired flag and tolerates null", () => {
  const e = (id: number, expired: boolean) => ({ id, expired }) as PolicyException;
  expect(exceptionsOf([e(1, false), e(2, true)], true).map((x) => x.id)).toEqual([2]);
  expect(exceptionsOf(null, false)).toEqual([]);
});
