import { expect, test } from "bun:test";
import type { Role, User } from "@/api/types";
import {
  linksLocked,
  matchingPattern,
  options,
  passwordProblem,
  pathExamplesText,
  pathMatch,
  privilegeBody,
  privilegeDraft,
  privilegeSummary,
  roleBody,
  roleDraft,
  userBody,
  userDraft,
  userSource,
  withType,
} from "./model";

const user: User = {
  username: "dev1",
  source: "local",
  provider: null,
  email: "dev1@example.com",
  status: "active",
  roles: ["dev-read"],
  managed_roles: [],
  created_at: "2026-12-01T00:00:00Z",
  last_login_at: null,
};

test("external user: provider shown, managed roles kept out of the edit", () => {
  const ext: User = { ...user, source: "ldap", provider: "corp", roles: ["dev-read", "ops"], managed_roles: ["dev-read"] };
  expect(userSource(ext)).toBe("LDAP · corp");
  expect(userSource(user)).toBe("local");
  expect(userBody(userDraft(ext), false).roles).toEqual(["ops"]);
});

test("userBody: create sends every key, edit only the writable ones", () => {
  const d = { ...userDraft(), username: " dev2 ", password: "a-long-password", email: " d@example.com " };
  expect(userBody(d, true)).toEqual({
    username: "dev2",
    password: "a-long-password",
    email: "d@example.com",
    status: "active",
    roles: [],
  });
  expect(userBody(userDraft(user), false)).toEqual({ email: "dev1@example.com", status: "active", roles: ["dev-read"] });
});

test("userDraft copies roles", () => {
  const d = userDraft(user);
  d.roles.push("x");
  expect(user.roles).toEqual(["dev-read"]);
});

test("passwordProblem", () => {
  expect(passwordProblem("short")).not.toBe("");
  expect(passwordProblem("rsg_0123456789ab")).not.toBe("");
  expect(passwordProblem("correct horse battery")).toBe("");
});

const admin: Role = { name: "admin", description: "", children: ["ops"], privileges: ["all"], builtin: true };

test("admin role links are locked but sent back unchanged", () => {
  expect(linksLocked(admin)).toBe(true);
  expect(linksLocked({ ...admin, name: "ops" })).toBe(false);
  expect(linksLocked({ ...admin, builtin: false })).toBe(false);
  expect(linksLocked(undefined)).toBe(false);
  const body = roleBody({ ...roleDraft(admin), description: " Everything " });
  expect(body).toEqual({ name: "admin", description: "Everything", children: ["ops"], privileges: ["all"] });
});

test("options: known plus selected, sorted, self excluded", () => {
  const known = [
    { name: "b", description: "Bee" },
    { name: "a", description: "" },
  ];
  expect(options(known, ["zz"], "b")).toEqual([{ value: "a" }, { value: "zz" }]);
  expect(options(known, ["a"])).toEqual([{ value: "a" }, { value: "b", hint: "Bee" }]);
});

test("withType drops actions the new type does not allow", () => {
  const d = { ...privilegeDraft(), actions: ["browse", "read", "delete", "*"] };
  expect(withType(d, "repo-admin").actions).toEqual(["read", "*"]);
  expect(withType(d, "system").actions).toEqual(["read", "*"]);
  expect(withType(d, "wildcard").actions).toEqual([]);
});

test("privilegeBody keeps only the type's attributes", () => {
  const d = { ...privilegeDraft(), name: " p ", repo: " npm-* ", format: "npm", area: "users", pattern: "x", actions: ["read"] };
  expect(privilegeBody(d)).toEqual({ name: "p", type: "repo", description: "", repo: "npm-*", format: "npm", actions: ["read"] });
  expect(privilegeBody({ ...d, type: "system" })).toEqual({ name: "p", type: "system", description: "", area: "users", actions: ["read"] });
  expect(privilegeBody({ ...d, type: "wildcard", pattern: " repo:npm:*:read " })).toEqual({
    name: "p",
    type: "wildcard",
    description: "",
    pattern: "repo:npm:*:read",
  });
});

test("privilegeDraft of a stored privilege without actions", () => {
  const d = privilegeDraft({ name: "w", type: "wildcard", description: "d", pattern: "system:*", builtin: false });
  expect(d.actions).toEqual([]);
  expect(d.pattern).toBe("system:*");
});

test("privilegeSummary", () => {
  expect(privilegeSummary({ name: "a", type: "repo", description: "", repo: "npm-*", format: "npm", actions: ["browse", "read"] })).toBe(
    "npm-* (npm): browse, read",
  );
  expect(privilegeSummary({ name: "a", type: "repo-admin", description: "", repo: "*", format: "*", actions: ["*"] })).toBe(
    "admin of * (any format): *",
  );
  expect(privilegeSummary({ name: "a", type: "system", description: "", area: "*", actions: ["read"] })).toBe("every area: read");
  expect(privilegeSummary({ name: "a", type: "system", description: "", area: "users" })).toBe("users: none");
  expect(privilegeSummary({ name: "a", type: "wildcard", description: "", pattern: "system:*" })).toBe("system:*");
});

test("pathMatch mirrors authz.PathMatch", () => {
  const cases: [string, string, boolean][] = [
    ["/com/acme/**", "/com/acme/lib/1.0/lib-1.0.jar", true],
    ["/com/acme/**", "/com/acme", true],
    ["/com/acme/**", "/com/acmex/lib", false],
    ["/@acme/**", "/@acme/ui/-/ui-1.0.0.tgz", true],
    ["/is-odd", "/is-odd", true],
    ["/is-odd", "/is-odd/-/is-odd-3.0.1.tgz", false],
    ["/simple/acme-*/**", "/simple/acme-core/", true],
    ["/simple/acme-*/**", "/simple/other/", false],
    ["/**/maven-metadata.xml", "/a/b/maven-metadata.xml", true],
    ["/**", "/", true],
    ["com/**", "/com/x", false],
    ["/[", "/[", false],
    // path.Match syntax inside one segment
    ["/v?", "/v1", true],
    ["/[a-c]x", "/bx", true],
    ["/[^a-c]x", "/bx", false],
    ["/\\*", "/*", true],
    ["/\\*", "/a", false],
    ["/[]a]", "/a", false],
    ["/a*", "/a/b", false],
  ];
  for (const [pat, p, want] of cases) expect([pat, p, pathMatch(pat, p)]).toEqual([pat, p, want]);
});

test("pathExamplesText names the format only for any format", () => {
  expect(pathExamplesText("pypi")).toBe("/simple/acme-*/**, /packages/acme-*/**");
  expect(pathExamplesText("*")).toStartWith("Maven /com/acme/**; npm /@acme/**; PyPI ");
});

test("matchingPattern names the first match", () => {
  expect(matchingPattern(["/is-odd", "/is-odd/**"], "/is-odd/-/is-odd-3.0.1.tgz")).toBe("/is-odd/**");
  expect(matchingPattern(["/is-odd"], "/is-number")).toBeUndefined();
});

test("privilege paths: loaded on edit, cleaned, sent only for repo", () => {
  const stored = { name: "p", type: "repo" as const, description: "", repo: "npm-*", format: "npm", actions: ["read"], paths: ["/is-odd"], builtin: false };
  const d = privilegeDraft(stored);
  expect(d.paths).toEqual(["/is-odd"]);
  expect(privilegeBody({ ...d, paths: [" /is-odd ", "", "/is-odd/**"] }).paths).toEqual(["/is-odd", "/is-odd/**"]);
  expect(privilegeBody({ ...d, paths: ["", " "] })).not.toHaveProperty("paths");
  expect(privilegeBody({ ...d, type: "repo-admin" })).not.toHaveProperty("paths");
  expect(privilegeSummary(stored)).toBe("npm-* (npm): read · 1 path");
  expect(privilegeSummary({ ...stored, paths: ["/a", "/b"] })).toBe("npm-* (npm): read · 2 paths");
  expect(privilegeSummary({ ...stored, paths: [], scopes: ["acme"] })).toBe("npm-* (npm): read · scope acme");
  expect(privilegeBody({ ...privilegeDraft(stored), scopes: ["acme", "beta"] }).scopes).toEqual(["acme", "beta"]);
  expect(privilegeBody({ ...privilegeDraft(stored), type: "system" }).scopes).toBeUndefined();
});
