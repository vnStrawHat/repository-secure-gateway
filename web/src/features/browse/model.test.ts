import { expect, test } from "bun:test";
import type { TreeNode } from "@/api/types";
import { browseLink, childQuery, contains, hasSel, levelTab, nodeSel, sameSel, selOf, selQuery, tabOf } from "./model";

const ns: TreeNode = { level: "namespace", label: "org.demo", namespace: "org.demo", count: 2 };
const bare: TreeNode = { level: "name", label: "is-odd", namespace: "", name: "is-odd", count: 3 };
const name: TreeNode = { level: "name", label: "kit", namespace: "org.demo", name: "kit", count: 1 };
const ver: TreeNode = { level: "version", label: "1.0", namespace: "org.demo", name: "kit", version: "1.0", count: 2, repository: "m1" };
const file: TreeNode = { ...ver, level: "file", label: "kit-1.0.jar", path: "org/demo/kit/1.0/kit-1.0.jar", count: 0 };

test("childQuery: the root sends no namespace, the filter only at root and namespace levels", () => {
  expect(childQuery(null, "")).toEqual({});
  expect(childQuery(null, "ki")).toEqual({ filter: "ki" });
  expect(childQuery(ns, "ki")).toEqual({ namespace: "org.demo", filter: "ki" });
  expect(childQuery(bare, "ki")).toEqual({ name: "is-odd" });
  expect(childQuery(name, "")).toEqual({ namespace: "org.demo", name: "kit" });
  expect(childQuery(ver, "")).toEqual({ namespace: "org.demo", name: "kit", version: "1.0" });
});

test("selection round-trips through the URL", () => {
  const s = nodeSel(file);
  expect(selQuery(s)).toEqual({ namespace: "org.demo", name: "kit", version: "1.0", path: "org/demo/kit/1.0/kit-1.0.jar" });
  expect(selOf(new URLSearchParams(selQuery(s)))).toEqual(s);
  expect(selQuery(nodeSel(bare))).toEqual({ name: "is-odd" });
  expect(hasSel(selOf(new URLSearchParams()))).toBe(false);
  expect(hasSel(nodeSel(ns))).toBe(true);
  expect(sameSel(nodeSel(ver), nodeSel(ver))).toBe(true);
  expect(sameSel(nodeSel(ver), nodeSel(file))).toBe(false);
});

test("contains opens the ancestors of the selection", () => {
  const s = nodeSel(file);
  expect(contains(ns, s)).toBe(true);
  expect(contains(name, s)).toBe(true);
  expect(contains(ver, s)).toBe(true);
  expect(contains(file, s)).toBe(false);
  expect(contains(ns, nodeSel(ns))).toBe(false);
  expect(contains(bare, s)).toBe(false);
  expect(contains(bare, nodeSel({ ...ver, namespace: "", name: "is-odd" }))).toBe(true);
});

test("browseLink", () => {
  expect(browseLink("npm proxy")).toBe("/browse/npm%20proxy");
  expect(browseLink("m", nodeSel(bare))).toBe("/browse/m?name=is-odd");
});

test("levelTab: a name opens Overview, a version Versions, a file Files; an unknown tab in the address is the selection's own", () => {
  expect(tabOf("files", nodeSel(name))).toBe("files");
  expect(tabOf("advisories", nodeSel(ver))).toBe("versions");
  expect(tabOf(null, nodeSel(file))).toBe("files");
  expect(levelTab(nodeSel(name))).toBe("overview");
  expect(levelTab(nodeSel(ver))).toBe("versions");
  expect(levelTab(nodeSel(file))).toBe("files");
});
