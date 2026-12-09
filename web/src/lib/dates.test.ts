import { expect, test } from "bun:test";
import { ago, stamp } from "./dates";

const now = Date.parse("2026-12-02T12:00:00Z");
const before = (ms: number) => new Date(now - ms).toISOString();

test("ago picks minutes, hours or days", () => {
  expect(ago(null, now)).toBe("—");
  expect(ago(before(30_000), now)).toBe("just now");
  expect(ago(before(-3_600_000), now)).toBe("just now"); // future: clock skew
  expect(ago(before(5 * 60_000), now)).toBe("5 min ago");
  expect(ago(before(59 * 60_000), now)).toBe("59 min ago");
  expect(ago(before(31 * 3_600_000), now)).toBe("31 h ago");
  expect(ago(before(72 * 3_600_000), now)).toBe("3 d ago");
});

test("stamp is local date and time", () => {
  expect(stamp(undefined)).toBe("—");
  expect(stamp(before(0))).toMatch(/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}$/);
});
