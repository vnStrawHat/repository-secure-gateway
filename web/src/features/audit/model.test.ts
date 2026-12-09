import { expect, test } from "bun:test";
import { detailsText, rfc3339 } from "./model";

test("rfc3339 reads datetime-local in browser time", () => {
  expect(rfc3339("")).toBe("");
  expect(rfc3339("not a date")).toBe("");
  expect(rfc3339("2026-12-02T09:30")).toBe(new Date(2026, 11, 2, 9, 30).toISOString());
});

test("detailsText", () => {
  expect(detailsText(null)).toBe("");
  expect(detailsText({})).toBe("");
  expect(detailsText({ job: 7 })).toBe('{\n  "job": 7\n}');
});
