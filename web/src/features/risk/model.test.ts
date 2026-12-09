import { expect, test } from "bun:test";
import type { RepoRisk } from "@/api/types";
import { byMonth, findingView, sortRisk } from "./model";

const row = (repository: string, malicious: number, critical: number, high: number): RepoRisk => ({
  repository,
  format: "npm",
  components: 10,
  affected: 1,
  critical,
  high,
  medium: 0,
  low: 0,
  unknown: 0,
  malicious,
  top: null,
});

test("sortRisk: malicious, then critical, then high; input untouched", () => {
  const rows = [row("a", 0, 0, 9), row("b", 0, 2, 0), row("c", 1, 0, 0), row("d", 0, 2, 1), row("e", 0, 0, 0)];
  expect(sortRisk(rows).map((r) => r.repository)).toEqual(["c", "d", "b", "a", "e"]);
  expect(rows[0].repository).toBe("a");
  expect(sortRisk(null)).toEqual([]);
});

test("findingView", () => {
  expect(findingView("MALICIOUS")).toEqual({ tone: "severe", label: "Malicious" });
  expect(findingView("CRITICAL")).toEqual({ tone: "danger", label: "Critical" });
  expect(findingView("LOW")).toEqual({ tone: "info", label: "Low" });
  expect(findingView("UNKNOWN")).toEqual({ tone: "neutral", label: "Unknown" });
});

test("byMonth: a year per publication year, twelve months each, malicious and unknown kept apart, no date counted aside", () => {
  const r = byMonth([
    { kind: "vulnerability", severity: "CRITICAL", published: "2021-12-15T12:00:00Z" },
    { kind: "vulnerability", severity: "HIGH", published: "2021-12-19T12:00:00Z" },
    { kind: "vulnerability", severity: "MEDIUM", published: "2022-01-15T12:00:00Z" },
    { kind: "malicious", severity: "CRITICAL", published: "2022-01-16T12:00:00Z" },
    { kind: "vulnerability", severity: "", published: "2022-06-15T12:00:00Z" },
    { kind: "vulnerability", severity: "LOW" },
    { kind: "vulnerability", severity: "LOW", published: "not a date" },
  ]);
  expect(r.years).toEqual([2021, 2022]);
  expect(r.counts[2021]).toHaveLength(12);
  expect(r.counts[2021][11]).toMatchObject({ critical: 1, high: 1, medium: 0 });
  expect(r.counts[2022][0]).toMatchObject({ medium: 1, malicious: 1, critical: 0 });
  expect(r.counts[2022][5].unknown).toBe(1);
  expect(r.undated).toBe(2);
});
