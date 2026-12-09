import { expect, test } from "bun:test";
import type { ComponentVersion } from "@/api/types";
import {
  componentLink,
  severityOrder,
  decisionView,
  findingTarget,
  newestAllowed,
  nextStep,
  rangeText,
  packageName,
  scanStatusView,
  severityCounts,
  severityView,
  sortFindings,
  splitCoordinate,
  stepView,
  vendorStatus,
} from "./model";

test("image scans: findings by severity, then fix, then CVSS; no-data never looks clean", () => {
  const f = (id: string, severity: string, has_fix: boolean, cvss: number | null = null) => ({
    package: "openssl 3.0.11-1~deb12u2",
    id,
    kind: "vulnerability",
    severity,
    cvss,
    has_fix,
    summary: "",
  });
  const fs = [f("a", "LOW", true), f("b", "CRITICAL", false, 9.1), f("c", "CRITICAL", true, 8), f("d", "", false), f("e", "CRITICAL", false, 9.8)];
  expect(sortFindings(fs).map((x) => x.id)).toEqual(["c", "e", "b", "a", "d"]);
  expect(sortFindings(fs, "UNKNOWN").map((x) => x.id)).toEqual(["d"]);
  expect(severityCounts(fs)).toEqual([
    { severity: "CRITICAL", count: 3 },
    { severity: "LOW", count: 1 },
    { severity: "UNKNOWN", count: 1 },
  ]);
  expect(sortFindings(null)).toEqual([]);
  expect(scanStatusView("no-data").tone).not.toBe("positive");
  expect(scanStatusView("failed").tone).toBe("danger");
  expect(vendorStatus("will_not_fix")).toBe("Will not fix");
  expect(vendorStatus(undefined)).toBe("—");
  expect(findingTarget("127.0.0.1:8080/docker-hub/library/debian@sha256:bcaa875e (debian 12.15)")).toBe("debian 12.15");
  expect(findingTarget("usr/local/lib/python3.12/site-packages/pip-24.0.dist-info/METADATA")).toBe(
    "usr/local/lib/python3.12/site-packages/pip-24.0.dist-info/METADATA",
  );
});

test("decisionView and stepView: icon tone plus label", () => {
  expect(decisionView("allow")).toEqual({ tone: "positive", label: "Allowed" });
  expect(decisionView("warn")).toEqual({ tone: "warning", label: "Warn" });
  expect(decisionView("block")).toEqual({ tone: "danger", label: "Blocked" });
  expect(decisionView("")).toEqual({ tone: "neutral", label: "Unknown" });
  expect(stepView("excepted")).toEqual({ tone: "info", label: "Exception" });
  expect(stepView("skipped")).toEqual({ tone: "neutral", label: "Skipped" });
  expect(stepView("pass").label).toBe("Passed");
});

test("severityView", () => {
  expect(severityView({ kind: "malicious", severity: "" })).toEqual({ tone: "severe", label: "Malicious" });
  expect(severityView({ kind: "vulnerability", severity: "CRITICAL" })).toEqual({ tone: "danger", label: "Critical" });
  expect(severityView({ kind: "vulnerability", severity: "MEDIUM" })).toEqual({ tone: "warning", label: "Medium" });
  expect(severityView({ kind: "vulnerability", severity: "" })).toEqual({ tone: "neutral", label: "Unknown" });
});

test("rangeText writes a stretch of affected versions as a constraint", () => {
  expect(rangeText({ introduced: "0", fixed: "2.0.1" })).toBe("< 2.0.1");
  expect(rangeText({ introduced: "3.0.0", fixed: "3.0.2" })).toBe(">= 3.0.0, < 3.0.2");
  expect(rangeText({ introduced: "1.2", last_affected: "1.4" })).toBe(">= 1.2, <= 1.4");
  expect(rangeText({ introduced: "4.0.0" })).toBe(">= 4.0.0");
  expect(rangeText({ introduced: "0" })).toBe("all versions");
});

test("newestAllowed takes the first allowed row in server order", () => {
  const v = (version: string, action: ComponentVersion["action"]) => ({ version, action, reasons: [], repository: "r" });
  const rows = [v("3.0.0", "block"), v("2.9.1", "warn"), v("2.9.0", "allow"), v("2.8.0", "allow")];
  expect(newestAllowed(rows)).toBe("2.9.0");
  expect(newestAllowed(rows, "2.9.0")).toBe("2.8.0");
  expect(newestAllowed([v("1.0.0", "block")])).toBeUndefined();
  expect(newestAllowed(null)).toBeUndefined();
});

test("nextStep", () => {
  const v = (version: string, action: ComponentVersion["action"]) => ({ version, action, reasons: [], repository: "r" });
  const rows = [v("3.0.0", "block"), v("2.9.0", "allow")];
  const step = (check: "malicious" | "whitelist" | "rules", result: "pass" | "block" | "warn" | "skipped") => ({
    check,
    result,
    detail: "",
  });
  expect(nextStep({ action: "allow", steps: [] }, rows, "2.9.0")).toEqual({});
  expect(nextStep({ action: "warn", steps: [step("rules", "warn")] }, rows, "3.0.0")).toEqual({ use: "2.9.0" });
  expect(nextStep({ action: "block", steps: [step("malicious", "pass"), step("rules", "block")] }, rows, "3.0.0")).toEqual({
    use: "2.9.0",
    remedy: "exception",
  });
  expect(
    nextStep({ action: "block", steps: [step("malicious", "pass"), step("whitelist", "block"), step("rules", "skipped")] }, [], "1.0"),
  ).toEqual({ use: undefined, remedy: "whitelist" });
  expect(nextStep({ action: "block", steps: null }, null, "1.0")).toEqual({ use: undefined, remedy: "exception" });
});

test("splitCoordinate", () => {
  expect(splitCoordinate("maven", "", "com.example:demo")).toEqual({ namespace: "com.example", name: "demo" });
  expect(splitCoordinate("maven", " com.example ", " demo ")).toEqual({ namespace: "com.example", name: "demo" });
  expect(splitCoordinate("npm", "", "@demo/colorkit")).toEqual({ namespace: "@demo", name: "colorkit" });
  expect(splitCoordinate("npm", "demo", "colorkit")).toEqual({ namespace: "@demo", name: "colorkit" });
  expect(splitCoordinate("npm", "", "colorkit")).toEqual({ namespace: "", name: "colorkit" });
  expect(splitCoordinate("pypi", "ignored", "Demo_Pkg")).toEqual({ namespace: "", name: "Demo_Pkg" });
  expect(splitCoordinate("apt", "", "curl")).toEqual({ namespace: "curl", name: "curl" });
  expect(splitCoordinate("apt", "openssl", "libssl3")).toEqual({ namespace: "openssl", name: "libssl3" });
});

test("componentLink", () => {
  expect(componentLink("npm-proxy", "@demo", "colorkit", "2.4.0")).toBe(
    "/repositories/npm-proxy/components?namespace=%40demo&name=colorkit&version=2.4.0",
  );
  expect(componentLink("go-proxy", "", "example.com/mod")).toBe("/repositories/go-proxy/components?name=example.com%2Fmod");
});

test("packageName", () => {
  expect(packageName("maven", "com.example", "demo")).toBe("com.example:demo");
  expect(packageName("npm", "@demo", "colorkit")).toBe("@demo/colorkit");
  expect(packageName("go", "", "example.com/mod")).toBe("example.com/mod");
});

test("a severity column sorts malicious above CRITICAL and unknown last", () => {
  const rows = [{ severity: "LOW" }, { kind: "malicious" }, { severity: "" }, { severity: "critical" }];
  expect(rows.sort((a, b) => severityOrder(b) - severityOrder(a))).toEqual([{ kind: "malicious" }, { severity: "critical" }, { severity: "LOW" }, { severity: "" }]);
});
