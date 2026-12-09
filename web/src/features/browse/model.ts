import type { TreeNode } from "@/api/types";

/** The selected node, as kept in the URL query. A file also carries its version's coordinate, so the tree can open to it. */
export type Sel = { namespace: string; name: string; version: string; path: string };

const fields = ["namespace", "name", "version", "path"] as const;

export const selOf = (p: URLSearchParams): Sel =>
  Object.fromEntries(fields.map((k) => [k, p.get(k) ?? ""])) as Sel;

export const nodeSel = (n: TreeNode): Sel => ({
  namespace: n.namespace,
  name: n.name ?? "",
  version: n.version ?? "",
  path: n.path ?? "",
});

/** Non-empty coordinates only: the query of GET .../node and of the browse URL. */
export const selQuery = (s: Sel): Record<string, string> =>
  Object.fromEntries(fields.filter((k) => s[k]).map((k) => [k, s[k]]));

export const hasSel = (s: Sel) => !!(s.namespace || s.name || s.path);

/** The tab of the detail column a selection opens (spec 068): each level's facts are in its own. */
export const levelTab = (s: Sel) => (s.path ? "files" : s.version ? "versions" : "overview");

/** The tab shown: the one asked for in the address when there is such a tab, else the selection's own. */
export const tabOf = (asked: string | null, s: Sel) => (asked === "overview" || asked === "versions" || asked === "files" ? asked : levelTab(s));

export const sameSel = (a: Sel, b: Sel) => fields.every((k) => a[k] === b[k]);

/**
 * The query listing a node's children (null = the root). The root sends no
 * namespace at all: a present-but-empty one would list the names without one.
 * The name filter applies at the root and namespace levels.
 */
export function childQuery(n: TreeNode | null, filter: string): Record<string, string> {
  if (!n) return filter ? { filter } : {};
  if (n.level === "namespace") return filter ? { namespace: n.namespace, filter } : { namespace: n.namespace };
  return selQuery({ ...nodeSel(n), path: "" });
}

/** Whether `sel` lies below node `n` (so the tree opens `n` on load). */
export function contains(n: TreeNode, sel: Sel): boolean {
  if (sel.namespace !== n.namespace) return false;
  switch (n.level) {
    case "namespace":
      return !!sel.name;
    case "name":
      return sel.name === n.name && !!sel.version;
    case "version":
      return sel.name === n.name && sel.version === n.version && !!sel.path;
    default:
      return false;
  }
}

/** A key unique among siblings: a namespace and a bare name can share a label, two files a base name. */
export const nodeKey = (n: TreeNode) => `${n.level}\n${n.label}\n${n.path ?? ""}\n${n.repository ?? ""}`;

/** Link to a repository's browse screen, optionally with a node selected. */
export function browseLink(repo: string, sel?: Sel): string {
  const q = sel ? new URLSearchParams(selQuery(sel)).toString() : "";
  return `/browse/${encodeURIComponent(repo)}${q ? `?${q}` : ""}`;
}
