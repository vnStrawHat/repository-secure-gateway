import type { Privilege, PrivilegeBody, PrivilegeType, Role, RoleBody, User, UserInput, UserStatus } from "@/api/types";
import type { CheckOption } from "@/components/CheckList";
import type { Tone } from "@/components/StatusBadge";
import { formatLabel, formats } from "@/features/repositories/model";

export function userStatusView(s: string): { tone: Tone; label: string } {
  return s === "active" ? { tone: "positive", label: "Active" } : { tone: "neutral", label: "Disabled" };
}

export type UserDraft = { username: string; password: string; email: string; status: UserStatus; roles: string[] };

/**
 * Edit holds only the roles an administrator manages: the server leaves a
 * sign-in provider's managed roles alone whatever is sent.
 */
export function userDraft(u?: User): UserDraft {
  return u
    ? { username: u.username, password: "", email: u.email, status: u.status, roles: u.roles.filter((r) => !u.managed_roles?.includes(r)) }
    : { username: "", password: "", email: "", status: "active", roles: [] };
}

/** "local", or the sign-in provider's type and name, e.g. "LDAP · corp". */
export const userSource = (u: User) => (u.provider ? `${u.source.toUpperCase()} · ${u.provider}` : u.source);

/** Create sends every key; edit only email, status and roles (the server rejects unknown keys). */
export function userBody(d: UserDraft, create: boolean): UserInput {
  const body = { email: d.email.trim(), status: d.status, roles: d.roles };
  return create ? { username: d.username.trim(), password: d.password, ...body } : body;
}

/** The server's password rule, checked before sending; "" when it holds. */
export function passwordProblem(pw: string): string {
  if (pw.length < 12) return "At least 12 characters.";
  if (pw.startsWith("rsg_")) return "Must not start with rsg_ (the token prefix).";
  return "";
}

export function roleDraft(r?: Role): RoleBody {
  return r
    ? { name: r.name, description: r.description, children: [...r.children], privileges: [...r.privileges] }
    : { name: "", description: "", children: [], privileges: [] };
}

/** The built-in admin role must always grant everything: its links are fixed. */
export const linksLocked = (r?: Role) => !!r && r.builtin && r.name === "admin";

export const roleBody = (d: RoleBody): RoleBody => ({ ...d, name: d.name.trim(), description: d.description.trim() });

/**
 * Picker options: every known name plus the selected ones, so a selection
 * the caller cannot list (no roles:read) stays visible and is sent back.
 */
export function options(known: { name: string; description?: string }[], selected: string[], exclude?: string): CheckOption[] {
  const hints = new Map(known.map((k) => [k.name, k.description]));
  return [...new Set([...known.map((k) => k.name), ...selected])]
    .filter((n) => n !== exclude)
    .sort()
    .map((value) => ({ value, hint: hints.get(value) || undefined }));
}

export const privilegeTypes: { key: PrivilegeType; label: string }[] = [
  { key: "repo", label: "Repository content" },
  { key: "repo-admin", label: "Repository administration" },
  { key: "system", label: "System area" },
  { key: "wildcard", label: "Pattern" },
];

export const privilegeFormats = ["*", ...formats.map((f) => f.key)];

export const areas = ["*", "repositories", "blobstores", "settings", "users", "roles", "audit", "tasks", "intel", "policy"];

export function actionsFor(t: PrivilegeType): string[] {
  if (t === "repo") return ["browse", "read", "add", "edit", "delete", "*"];
  if (t === "wildcard") return [];
  return ["read", "edit", "*"];
}

/** The privilege form's state: every attribute kept, so switching type back loses nothing typed. */
export type PrivilegeDraft = Required<PrivilegeBody>;

export function privilegeDraft(p?: Privilege): PrivilegeDraft {
  return {
    name: p?.name ?? "",
    type: p?.type ?? "repo",
    description: p?.description ?? "",
    repo: p?.repo ?? "*",
    format: p?.format ?? "*",
    area: p?.area ?? "*",
    actions: [...(p?.actions ?? [])],
    // Raw textarea lines (blank ones too, so typing round-trips); privilegeBody cleans them.
    paths: [...(p?.paths ?? [])],
    scopes: [...(p?.scopes ?? [])],
    pattern: p?.pattern ?? "",
  };
}

/** Changes the type and drops actions the new type does not allow. */
export function withType(d: PrivilegeDraft, type: PrivilegeType): PrivilegeDraft {
  const allowed = actionsFor(type);
  return { ...d, type, actions: d.actions.filter((a) => allowed.includes(a)) };
}

/** Only the attributes of the draft's type. */
export function privilegeBody(d: PrivilegeDraft): PrivilegeBody {
  const base = { name: d.name.trim(), type: d.type, description: d.description.trim() };
  switch (d.type) {
    case "repo": {
      // The server replaces attributes wholesale: no paths means the whole repository.
      const paths = cleanPaths(d.paths);
      return {
        ...base,
        repo: d.repo.trim(),
        format: d.format,
        actions: d.actions,
        ...(paths.length ? { paths } : {}),
        ...(d.scopes.length ? { scopes: d.scopes } : {}),
      };
    }
    case "repo-admin":
      return { ...base, repo: d.repo.trim(), format: d.format, actions: d.actions };
    case "system":
      return { ...base, area: d.area, actions: d.actions };
    case "wildcard":
      return { ...base, pattern: d.pattern.trim() };
  }
}

/** One line for the table, e.g. "npm-* (npm): browse, read" or "system users: read". */
export function privilegeSummary(p: PrivilegeBody): string {
  const acts = (p.actions ?? []).join(", ") || "none";
  switch (p.type) {
    case "repo": {
      const n = p.paths?.length ?? 0;
      let scope = n ? ` · ${n} ${n === 1 ? "path" : "paths"}` : "";
      if (p.scopes?.length) scope += ` · ${p.scopes.length === 1 ? "scope" : "scopes"} ${p.scopes.join(", ")}`;
      return `${p.repo} (${p.format === "*" ? "any format" : p.format}): ${acts}${scope}`;
    }
    case "repo-admin":
      return `admin of ${p.repo} (${p.format === "*" ? "any format" : p.format}): ${acts}`;
    case "system":
      return `${p.area === "*" ? "every area" : p.area}: ${acts}`;
    case "wildcard":
      return p.pattern ?? "";
  }
}

export const cleanPaths = (lines: string[]) => lines.map((l) => l.trim()).filter(Boolean);

/** Example path patterns per format, for the Paths field's help. */
export const pathExamples: Record<string, string[]> = {
  maven: ["/com/acme/**"],
  npm: ["/@acme/**"],
  pypi: ["/simple/acme-*/**", "/packages/acme-*/**"],
  go: ["/github.com/acme/**"],
  docker: ["/team-a/**"],
  helm: ["/index.yaml", "/charts/acme-*/**"],
  raw: ["/tools/**"],
  apt: ["/dists/**", "/pool/main/a/acme-*/**"],
  yum: ["/repodata/**", "/Packages/a/acme-*"],
  apk: ["/x86_64/APKINDEX.tar.gz", "/x86_64/acme-*.apk"],
};

/** The examples for one format, or for every format by name when the privilege covers any format. */
export function pathExamplesText(format: string): string {
  if (format !== "*") return (pathExamples[format] ?? []).join(", ");
  return Object.entries(pathExamples)
    .map(([f, xs]) => `${formatLabel(f)} ${xs.join(", ")}`)
    .join("; ");
}

/**
 * The server's path scope matcher (authz.PathMatch): segment by segment, with
 * `*`, `?`, `[...]` and `\` escapes inside one segment and `**` for any number
 * of segments (also none). Both must start with "/"; a malformed pattern never matches.
 */
export function pathMatch(pattern: string, path: string): boolean {
  if (!pattern.startsWith("/") || !path.startsWith("/")) return false;
  return segs(pattern.slice(1).split("/"), path.slice(1).split("/"));
}

function segs(pat: string[], s: string[]): boolean {
  if (pat.length === 0) return s.length === 0;
  if (pat[0] === "**") {
    for (let i = 0; i <= s.length; i++) if (segs(pat.slice(1), s.slice(i))) return true;
    return false;
  }
  return s.length > 0 && segRegExp(pat[0])?.test(s[0]) === true && segs(pat.slice(1), s.slice(1));
}

/** One segment of a path.Match pattern as an anchored RegExp; null when malformed. */
function segRegExp(seg: string): RegExp | null {
  const chars = [...seg];
  let i = 0;
  const lit = (c: string) => `\\u{${c.codePointAt(0)!.toString(16)}}`;
  // A class bound: "-" and "]" must be escaped (path.Match's getEsc).
  const bound = () => {
    let c = chars[i];
    if (c === undefined || c === "-" || c === "]") return null;
    if (c === "\\" && (c = chars[++i]) === undefined) return null;
    i++;
    return lit(c);
  };
  let re = "";
  while (i < chars.length) {
    const c = chars[i++];
    if (c === "*") re += ".*";
    else if (c === "?") re += ".";
    else if (c === "\\") {
      if (i >= chars.length) return null;
      re += lit(chars[i++]);
    } else if (c === "[") {
      re += "[";
      if (chars[i] === "^") {
        re += "^";
        i++;
      }
      for (let n = 0; chars[i] !== "]" || n === 0; n++) {
        const lo = bound();
        if (lo === null) return null;
        re += lo;
        if (chars[i] === "-") {
          i++;
          const hi = bound();
          if (hi === null) return null;
          re += "-" + hi;
        }
      }
      i++;
      re += "]";
    } else re += lit(c);
  }
  try {
    return new RegExp(`^${re}$`, "su");
  } catch {
    // ponytail: a reversed range ([z-a]) never matches here; in Go [^z-a] matches anything. Test box only.
    return null;
  }
}

/** The first pattern that matches path; undefined for none. */
export const matchingPattern = (patterns: string[], path: string) => patterns.find((p) => pathMatch(p, path));
