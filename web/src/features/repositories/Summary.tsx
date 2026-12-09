import type { ReactNode } from "react";
import { Link } from "react-router";
import type { Repository } from "@/api/types";
import { Cell, Facts, figure } from "@/components/panel";
import { formatLabel, repoLink, repoUrl, versionPolicies, writePolicies } from "./model";

const ttl = (m: number) => (m === -1 ? "never" : `${m} min`);

/** Key facts of a repository as a definition list (create review, Overview). */
export function summary(r: Repository): [string, string][] {
  const rows: [string, string][] = [
    ["Name", r.name],
    ["Format · type", `${formatLabel(r.format)} · ${r.type}`],
    ["URL", repoUrl(r.name)],
    ["Anonymous access", r.anonymous ? "on: browse and download without signing in" : "off"],
  ];
  if (r.type !== "group") rows.push(["Blob store", r.blob_store ?? "—"]);
  if (r.type === "proxy" && r.proxy) {
    const p = r.proxy;
    rows.push(
      ["Upstream", p.url],
      ["Upstream credentials", p.username ? `${p.username} · password ${p.password || p.password_set ? "set" : "not set"}` : "none"],
      ["TTLs", `artifact ${ttl(p.content_ttl_minutes)} · metadata ${ttl(p.metadata_ttl_minutes)} · not-found ${ttl(p.negative_ttl_minutes)}`],
      [
        "Path filter",
        p.path_filter
          ? `${p.path_filter.mode}: ${p.path_filter.patterns.filter((s) => s.trim()).join(", ")}`
          : "none",
      ],
    );
    if (r.cache_invalidated_at) rows.push(["Cache invalidated", new Date(r.cache_invalidated_at).toLocaleString()]);
  }
  if (r.type === "hosted" && r.hosted) {
    rows.push(["Overwrite policy", writePolicies.find((w) => w.key === r.hosted!.write_policy)?.label ?? r.hosted.write_policy]);
    if (r.format === "maven") {
      rows.push(["Version policy", versionPolicies.find((v) => v.key === r.hosted!.version_policy)?.label ?? "—"]);
    }
  }
  if (r.type === "group") rows.push(["Members", (r.members ?? []).join(", ") || "none"]);
  return rows;
}

/** The key facts as a cell (create review, Overview). `groups`: the groups that contain the repository, as a last row. */
export function Summary({ repo, title = "Configuration", groups }: { repo: Repository; title?: string; groups?: string[] }) {
  const rows: [ReactNode, ReactNode][] = summary(repo).map(([k, v]) => [k, <span className="font-mono text-xs">{v}</span>]);
  if (groups) {
    rows.push([
      "Groups",
      groups.length ? (
        <span className="inline-flex flex-wrap justify-end gap-x-3">
          {groups.map((g) => (
            <Link key={g} to={repoLink(g)} className={figure}>
              {g}
            </Link>
          ))}
        </span>
      ) : (
        <span className="font-mono text-xs">none</span>
      ),
    ]);
  }
  return (
    <Cell title={title} flush>
      <Facts rows={rows} />
    </Cell>
  );
}
