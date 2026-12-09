import { expect, test } from "bun:test";
import { countText, filter } from "./useSearch";

const rows = [{ name: "npm-proxy", note: "Public registry" }, { name: "maven-hosted", note: undefined }];
const text = (r: (typeof rows)[number]) => [r.name, r.note];

test("filter looks in every named string, ignoring case and outer spaces", () => {
  expect(filter(rows, "", text)).toEqual(rows);
  expect(filter(rows, "  PUBLIC ", text)).toEqual([rows[0]]);
  expect(filter(rows, "hosted", text)).toEqual([rows[1]]);
  expect(filter(rows, "docker", text)).toEqual([]);
});

test("countText says how many rows show", () => {
  expect(countText(1, 1)).toBe("1 row");
  expect(countText(4, 4)).toBe("4 rows");
  expect(countText(2, 4)).toBe("2 of 4 rows");
});
