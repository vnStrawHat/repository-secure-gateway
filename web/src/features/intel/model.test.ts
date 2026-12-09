import { expect, test } from "bun:test";
import { changes, describeSource, importOutcome, isDistro, offWarning, records, statusView } from "./model";

test("statusView maps every intel status to an icon tone and a label", () => {
  expect(statusView("fresh")).toEqual({ tone: "positive", label: "Fresh" });
  expect(statusView("stale")).toEqual({ tone: "warning", label: "Stale" });
  expect(statusView("failed")).toEqual({ tone: "danger", label: "Failed" });
  expect(statusView("never")).toEqual({ tone: "neutral", label: "Never loaded" });
  expect(statusView("paused")).toEqual({ tone: "neutral", label: "paused" });
  expect(statusView("")).toEqual({ tone: "neutral", label: "Unknown" });
});

test("changes and records format numbers and tolerate missing fields", () => {
  expect(changes({ added: 1240, updated: 37, removed: 2 })).toBe("+1,240 · ~37 · −2");
  expect(changes({ added: 1 })).toBe("—");
  expect(records(214315)).toBe("214,315");
  expect(records(undefined)).toBe("—");
});

test("describeSource by mode", () => {
  expect(describeSource({ mode: "online", schedule: "0 4 * * *" })).toBe("Online sync, schedule 0 4 * * *");
  expect(describeSource({ mode: "import", schedule: "0 4 * * *" })).toBe(
    "Import only: files are uploaded here (no outbound connection). Schedule 0 4 * * *, used in online mode.",
  );
  expect(describeSource({ mode: "online", schedule: "" })).toBe("Online sync, schedule not set");
});

test("importOutcome", () => {
  expect(importOutcome("Go", { status: "ok" as never, records: 4862, added: 4862, updated: 0, removed: 0 })).toEqual({
    ok: true,
    text: "Go loaded · 4,862 records · +4,862 · ~0 · −0",
  });
  expect(importOutcome("Go", undefined)).toEqual({ ok: true, text: "Go loaded" });
  expect(importOutcome("npm", { status: "failed", error: "not a zip file" })).toEqual({ ok: false, text: "not a zip file" });
  expect(importOutcome("npm", { status: "failed" }).text).toBe("The npm load failed.");
});

test("an ecosystem switched off shows as Off; package ecosystems warn about malware", () => {
  expect(statusView("disabled").label).toBe("Off");
  expect(offWarning("npm")).toContain("malicious packages");
  expect(offWarning("Ubuntu")).not.toContain("malicious");
  expect(isDistro("Red Hat") && !isDistro("npm")).toBe(true);
});
