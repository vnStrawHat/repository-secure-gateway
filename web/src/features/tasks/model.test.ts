import { expect, test } from "bun:test";
import { cancellable, cronText, duration, editable, jobStatusView, tasksTab } from "./model";

test("cronText reads the common shapes", () => {
  expect(cronText("30 3 * * *")).toBe("daily at 03:30");
  expect(cronText("0 4 * * *")).toBe("daily at 04:00");
  expect(cronText("* * * * *")).toBe("every minute");
  expect(cronText("*/15 * * * *")).toBe("every 15 minutes");
  expect(cronText("5 * * * *")).toBe("hourly at :05");
  expect(cronText("0 */6 * * *")).toBe("every 6 hours at :00");
  expect(cronText("0 2 * * 0")).toBe("weekly on Sunday at 02:00");
  expect(cronText("0 2 * * 1-5")).toBe("weekdays at 02:00");
  expect(cronText("0 2 1 * *")).toBe("monthly on day 1 at 02:00");
});

test("cronText leaves other shapes to the cron text", () => {
  expect(cronText("")).toBe("");
  expect(cronText("0 2 * 1 *")).toBe("");
  expect(cronText("0 2,14 * * *")).toBe("");
  expect(cronText("0 2 1 * 1")).toBe("");
  expect(cronText("@daily")).toBe("");
});

test("duration", () => {
  const t = (s: number) => new Date(Date.UTC(2026, 11, 2, 0, 0, s)).toISOString();
  expect(duration(null, null)).toBe("—");
  expect(duration(t(0), null)).toBe("—");
  expect(duration(t(0), t(0))).toBe("0 ms");
  expect(duration(t(0), t(12))).toBe("12 s");
  expect(duration(t(0), t(184))).toBe("3 min 4 s");
  expect(duration(t(0), t(3720))).toBe("1 h 2 min");
});

test("jobStatusView", () => {
  expect(jobStatusView("failed")).toEqual({ tone: "danger", label: "Failed" });
  expect(jobStatusView("odd").label).toBe("odd");
});

test("cancellable and editable", () => {
  expect(cancellable({ status: "queued", type: "blob-gc" })).toBe(true);
  expect(cancellable({ status: "running", type: "cleanup" })).toBe(true);
  expect(cancellable({ status: "succeeded", type: "cleanup" })).toBe(false);
  expect(cancellable({ status: "running", type: "repo-move-blobstore" })).toBe(false);
  expect(jobStatusView("cancelled")).toEqual({ tone: "warning", label: "Cancelled" });
  expect(editable("intel-sync:osv")).toBe(false);
  expect(editable("cleanup")).toBe(true);
});

test("tasksTab: a job filter in the URL opens the job history", () => {
  expect(tasksTab(new URLSearchParams(""))).toBe("schedules");
  expect(tasksTab(new URLSearchParams("tab=jobs"))).toBe("jobs");
  expect(tasksTab(new URLSearchParams("task=cleanup"))).toBe("jobs");
  expect(tasksTab(new URLSearchParams("status=failed"))).toBe("jobs");
});
