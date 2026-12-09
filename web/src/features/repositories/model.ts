import type { Format, MoveProgress, RepoStatus, RepoType, Repository, Whitelist, WritePolicy, VersionPolicy } from "@/api/types";
import type { Tone } from "@/components/StatusBadge";
import { bytes } from "@/lib/bytes";

/** The move progress line, e.g. "Moving to s3-main: 12 files (3.4 MiB) left". */
export function moveLine(p: MoveProgress): string {
  const n = p.remaining_files;
  return `Moving to ${p.blob_store}: ${n} ${n === 1 ? "file" : "files"} (${bytes(p.remaining_bytes)}) left`;
}

export const formats: { key: Format; label: string; desc: string }[] = [
  { key: "maven", label: "Maven", desc: "Java and JVM artifacts. Hosted, proxy, group." },
  { key: "npm", label: "npm", desc: "JavaScript packages. Hosted, proxy, group." },
  { key: "pypi", label: "PyPI", desc: "Python packages. Hosted, proxy, group." },
  { key: "go", label: "Go", desc: "Go modules. Proxy and group only." },
  { key: "docker", label: "Docker", desc: "Container images. Hosted, proxy, group." },
  { key: "helm", label: "Helm", desc: "Kubernetes charts. Hosted, proxy, group." },
  { key: "apt", label: "Debian", desc: "Debian and Ubuntu packages (apt) with a signed release. Hosted, proxy, group." },
  { key: "yum", label: "RPM", desc: "Red Hat family packages (dnf, yum) with a signed repomd.xml. Hosted, proxy, group." },
  { key: "apk", label: "Alpine", desc: "Alpine Linux packages (apk) with a signed index. Hosted, proxy, group." },
  { key: "raw", label: "Raw", desc: "Any files: tools, installers, fixtures. Hosted, proxy, group." },
];

export const types: { key: RepoType; label: string; desc: string }[] = [
  { key: "hosted", label: "Hosted", desc: "Stores what your teams publish." },
  { key: "proxy", label: "Proxy", desc: "Caches an upstream registry, with checks on every version." },
  { key: "group", label: "Group", desc: "One URL over several repositories, looked up in order." },
];

export const canHost = (f: Format) => f !== "go";

/** Formats with package coordinates: policy, whitelist and advisories apply. */
export const hasPolicy = (f: string) => f !== "raw";

/** The advisory ecosystems an OS package repository may name (spec 044); empty for other formats. */
export const intelEcosystems = (f: string): string[] =>
  ({ apk: ["Alpine"], apt: ["Debian", "Ubuntu"], yum: ["AlmaLinux", "Rocky Linux", "Red Hat"] })[f] ?? [];

/** Formats whose indexes the gateway signs (specs 041-043). */
export const signed = (f: string) => f === "apk" || f === "apt" || f === "yum";

/** The signing key kind a format needs. */
export const keyKind = (f: string) => (f === "apt" || f === "yum" ? "openpgp" : "rsa");

/** The PEM blocks in a text, or the whole trimmed text when it has none. */
export function pemBlocks(text: string): string[] {
  const blocks = text.match(/-----BEGIN [^-]+-----[\s\S]*?-----END [^-]+-----/g);
  if (blocks) return blocks;
  return text.trim() ? [text.trim()] : [];
}

export const formatLabel = (f: string) => formats.find((x) => x.key === f)?.label ?? f;

/** Repository states in the order the list shows them (spec 004 vocabulary). */
export const states: { key: RepoStatus; label: string; tone: Tone }[] = [
  { key: "active", label: "Online", tone: "positive" },
  { key: "offline", label: "Offline", tone: "neutral" },
  { key: "circuit_open", label: "Circuit open", tone: "warning" },
  // Still readable and writable (spec 028); only Set offline/online waits.
  { key: "moving", label: "Moving", tone: "warning" },
];

export function stateOf(s: string | undefined): { label: string; tone: Tone } {
  const x = states.find((x) => x.key === s);
  return x ? { label: x.label, tone: x.tone } : { label: s || "Unknown", tone: "neutral" };
}

export const writePolicies: { key: WritePolicy; label: string }[] = [
  { key: "allow_once", label: "Deny overwrite (recommended)" },
  { key: "allow", label: "Allow overwrite" },
  { key: "deny", label: "Read-only" },
];

export const versionPolicies: { key: VersionPolicy; label: string }[] = [
  { key: "release", label: "Release only" },
  { key: "snapshot", label: "Snapshot only" },
  { key: "mixed", label: "Mixed" },
];

export const namePattern = /^[a-z0-9][a-z0-9._-]{0,63}$/;

/** Where a repository opens (spec 061): the Repositories list with its sheet, on a tab if one is named. */
export const repoLink = (name: string, tab?: string) => `/repositories?repo=${encodeURIComponent(name)}${tab ? `&tab=${tab}` : ""}`;

/** Public URL of a repository: <origin>/repo/<name>/. */
export function repoUrl(name: string, origin = window.location.origin): string {
  return `${origin}/repo/${name}/`;
}

/** Hosted formats with an index the gateway keeps (spec 050). */
const indexed = ["maven", "npm", "pypi", "helm", "apk", "apt", "yum"];

/** Repository actions of spec 050: proxy both, hosted rebuild (formats with an index), group invalidate. */
export function maintenance(r: Pick<Repository, "type" | "format">): { invalidate: boolean; rebuild: boolean } {
  return { invalidate: r.type !== "hosted", rebuild: r.type === "proxy" || (r.type === "hosted" && indexed.includes(r.format)) };
}

/** A new repository draft with the server defaults filled in. */
export function newDraft(format: Format, type: RepoType, blobStore: string): Repository {
  const r: Repository = { name: "", format, type, whitelist_enabled: false, anonymous: false };
  if (type === "group") r.members = [];
  else r.blob_store = blobStore;
  if (type === "proxy") {
    r.proxy = { url: "", content_ttl_minutes: 1440, metadata_ttl_minutes: 30, negative_ttl_minutes: 60, username: "" };
  }
  if (signed(format)) r.signing = { key: "", ...(type === "proxy" ? { upstream_keys: [] } : {}) };
  if (format === "yum" && type === "proxy") r.signing!.upstream_check = "repodata";
  if (format === "apt" && type !== "proxy") r.apt = { ...(type === "hosted" ? { distribution: "stable" } : {}), architectures: ["amd64"] };
  if (type === "hosted") {
    r.hosted = { write_policy: "allow_once", ...(format === "maven" ? { version_policy: "release" } : {}) };
  }
  return r;
}

/**
 * toBody is the request body for POST and PUT: only the model's writable
 * keys (the server rejects unknown ones), the section of the repository's
 * type, and the proxy password only when one was typed (empty keeps it).
 */
export function toBody(r: Repository): Repository {
  const b: Repository = {
    name: r.name,
    format: r.format,
    type: r.type,
    whitelist_enabled: r.whitelist_enabled ?? false,
    anonymous: r.anonymous ?? false,
  };
  if (r.signing) {
    b.signing = { key: r.signing.key };
    if (r.type === "proxy") b.signing.upstream_keys = pemBlocks((r.signing.upstream_keys ?? []).join("\n"));
    if (r.type === "proxy" && r.format === "yum") b.signing.upstream_check = r.signing.upstream_check ?? "repodata";
  }
  if (r.intel && r.type !== "group" && r.intel.release.trim()) {
    b.intel = { ecosystem: r.intel.ecosystem, release: r.intel.release.trim() };
  }
  if (r.apt && r.type !== "proxy") {
    b.apt = { architectures: r.apt.architectures.map((a) => a.trim()).filter(Boolean) };
    if (r.type === "hosted") b.apt.distribution = (r.apt.distribution ?? "").trim();
  }
  if (r.type === "group") {
    b.members = r.members ?? [];
    return b;
  }
  b.blob_store = r.blob_store;
  if (r.type === "proxy" && r.proxy) {
    const p = r.proxy;
    b.proxy = {
      url: p.url.trim(),
      content_ttl_minutes: p.content_ttl_minutes,
      metadata_ttl_minutes: p.metadata_ttl_minutes,
      negative_ttl_minutes: p.negative_ttl_minutes,
      username: (p.username ?? "").trim(),
    };
    if (p.password) b.proxy.password = p.password;
    if (p.path_filter) {
      b.proxy.path_filter = {
        mode: p.path_filter.mode,
        patterns: p.path_filter.patterns.map((s) => s.trim()).filter(Boolean),
      };
    }
  }
  if (r.type === "hosted" && r.hosted) {
    b.hosted = { write_policy: r.hosted.write_policy };
    if (r.format === "maven" && r.hosted.version_policy) b.hosted.version_policy = r.hosted.version_policy;
  }
  return b;
}

/** Same request body: used to tell whether a draft has unsaved changes. */
export const sameBody = (a: Repository, b: Repository) => JSON.stringify(toBody(a)) === JSON.stringify(toBody(b));

/** Field errors for the first form problems found before calling the API. */
export function localErrors(r: Repository): Record<string, string> {
  const e: Record<string, string> = {};
  if (!namePattern.test(r.name)) e.name = "Lowercase letters, digits, '.', '_' and '-'; starts with a letter or digit.";
  if (r.type !== "group" && !r.blob_store) e.blob_store = "Required.";
  if (signed(r.format) && !r.signing?.key) e["signing.key"] = "Choose the key that signs this repository's indexes.";
  if (r.type === "proxy" && !/^https?:\/\/[^/]+/.test(r.proxy?.url.trim() ?? "")) e["proxy.url"] = "An absolute http(s) URL.";
  return e;
}

/**
 * The whitelist PUT body: trimmed entries, blank rows dropped. The tab saves
 * this same value as its draft, so `entries[i]` field errors match the rows.
 */
export function whitelistBody(w: Whitelist): Whitelist {
  return {
    enabled: w.enabled,
    entries: (w.entries ?? [])
      .map((e) => ({ package: e.package.trim(), versions: e.versions.trim() }))
      .filter((e) => e.package || e.versions),
  };
}

export const sameWhitelist = (a: Whitelist, b: Whitelist) =>
  JSON.stringify(whitelistBody(a)) === JSON.stringify(whitelistBody(b));
