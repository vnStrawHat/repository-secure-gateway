import { expect, test } from "bun:test";
import { isSha256, pageOf, rangeText, searchLink } from "./model";

test("isSha256", () => {
  expect(isSha256("a".repeat(64))).toBe(true);
  expect(isSha256(` ${"AB".repeat(32)} `)).toBe(true);
  expect(isSha256("a".repeat(63))).toBe(false);
  expect(isSha256("g".repeat(64))).toBe(false);
});

test("pageOf", () => {
  expect(pageOf(null)).toBe(1);
  expect(pageOf("0")).toBe(1);
  expect(pageOf("x")).toBe(1);
  expect(pageOf("3")).toBe(3);
});

test("rangeText", () => {
  expect(rangeText(1, 50, 312)).toBe("1–50 of 312");
  expect(rangeText(7, 12, 312)).toBe("301–312 of 312");
  expect(rangeText(1, 0, 0)).toBe("0 of 0");
  expect(rangeText(1, 50, 1200)).toBe("1–50 of 1,200");
});

test("searchLink", () => {
  expect(searchLink(" is-odd ")).toBe("/search?q=is-odd");
  expect(searchLink("@a/b c")).toBe("/search?q=%40a%2Fb+c");
});
