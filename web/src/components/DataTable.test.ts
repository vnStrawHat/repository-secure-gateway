import { expect, test } from "bun:test";
import { compare } from "./DataTable";

test("a column sorts text without case and numbers as numbers", () => {
  expect(["b", "A", "c"].sort(compare)).toEqual(["A", "b", "c"]);
  expect(["v10", "v9", "v2"].sort(compare)).toEqual(["v2", "v9", "v10"]);
  expect([10, 9, 233370].sort(compare)).toEqual([9, 10, 233370]);
  expect(["2026-12-09T03:00:00Z", "2026-12-02T19:11:00Z"].sort(compare)[0]).toBe("2026-12-02T19:11:00Z");
});
