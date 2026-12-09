import type { SecurityAlert } from "@/api/types";
import type { Tone } from "@/components/StatusBadge";
import { componentLink, namespaceLabel, packageName } from "@/features/components/model";

/** Where a signed-in user lands: Overview with `policy:read`, else Repositories. */
export function landingPath(can: (perm: string) => boolean): string {
  return can("policy:read") ? "/overview" : "/repositories";
}

export function alertView(severity: string): { tone: Tone; label: string } {
  return severity === "critical" ? { tone: "severe", label: "Critical" } : { tone: "warning", label: "Warning" };
}

const alertLinks: Record<SecurityAlert["kind"], string> = {
  malicious: "Review exposure",
  intel: "Open intel sources",
  circuit: "Open repository",
  scanner: "Open scanner settings",
};

export const alertLinkText = (kind: string) => alertLinks[kind as SecurityAlert["kind"]] ?? "Open";

/**
 * A blocked component as the audit log writes it, `<format>:<namespace/>name@version`,
 * read back into a label and a link to the component screen. Only Maven and npm
 * have a namespace (a Go module path has slashes of its own). Null when unreadable.
 */
export function blockedComponent(repository: string, s: string): { label: string; link: string } | null {
  const colon = s.indexOf(":");
  const at = s.lastIndexOf("@");
  if (!repository || colon < 1 || at <= colon + 1 || at === s.length - 1) return null;
  const format = s.slice(0, colon);
  const version = s.slice(at + 1);
  let name = s.slice(colon + 1, at);
  let namespace = "";
  const slash = name.indexOf("/");
  if (namespaceLabel(format) && slash > 0) [namespace, name] = [name.slice(0, slash), name.slice(slash + 1)];
  if (!name) return null;
  return {
    label: `${packageName(format, namespace, name)} ${version}`,
    link: componentLink(repository, namespace, name, version),
  };
}

/** A count as a whole percentage of the total; a non-zero count is never "0%". */
export function share(count: number, total: number): string {
  if (!total) return "—";
  const pct = Math.round((count * 100) / total);
  return count > 0 && pct === 0 ? "<1%" : `${pct}%`;
}
