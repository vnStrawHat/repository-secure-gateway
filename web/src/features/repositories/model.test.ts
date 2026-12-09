import { expect, test } from "bun:test";
import type { Repository } from "@/api/types";
import { hasPolicy, intelEcosystems, keyKind, localErrors, maintenance, moveLine, newDraft, pemBlocks, sameBody, sameWhitelist, toBody, whitelistBody, repoLink } from "./model";
import { snippet } from "./snippets";

test("moveLine", () => {
  expect(moveLine({ moving: true, blob_store: "s3-main", remaining_files: 12, remaining_bytes: 3.5 * 1024 * 1024 })).toBe(
    "Moving to s3-main: 12 files (3.5 MiB) left",
  );
  expect(moveLine({ moving: true, blob_store: "b", remaining_files: 1, remaining_bytes: 10 })).toBe("Moving to b: 1 file (10 B) left");
});

test("whitelistBody trims entries and drops blank rows; sameWhitelist ignores the difference", () => {
  const draft = {
    enabled: true,
    entries: [
      { package: " @demo/* ", versions: " >=1.0.0 " },
      { package: "", versions: "  " },
      { package: "", versions: "<2" },
    ],
  };
  expect(whitelistBody(draft)).toEqual({
    enabled: true,
    entries: [
      { package: "@demo/*", versions: ">=1.0.0" },
      { package: "", versions: "<2" },
    ],
  });
  expect(whitelistBody({ enabled: false, entries: null })).toEqual({ enabled: false, entries: [] });
  expect(sameWhitelist(draft, whitelistBody(draft))).toBe(true);
  expect(sameWhitelist(draft, { ...draft, enabled: false })).toBe(false);
});

const loc = { protocol: "https:", host: "gw.example.com" };

test("toBody keeps only writable keys of the repository's type", () => {
  const loaded = {
    ...newDraft("npm", "proxy", "file-default"),
    name: "npm-up",
    status: "active",
    can_edit: true,
    proxy: { ...newDraft("npm", "proxy", "").proxy!, url: " https://up.example.com/ ", username: "u", password_set: true },
  } as Repository;
  const b = toBody(loaded);
  expect(b).toEqual({
    anonymous: false,
    name: "npm-up",
    format: "npm",
    type: "proxy",
    whitelist_enabled: false,
    blob_store: "file-default",
    proxy: {
      url: "https://up.example.com/",
      content_ttl_minutes: 1440,
      metadata_ttl_minutes: 30,
      negative_ttl_minutes: 60,
      username: "u",
    },
  });
  // A typed password is sent; blank pattern lines are dropped.
  loaded.proxy!.password = "s3cret";
  loaded.proxy!.path_filter = { mode: "block", patterns: ["@corp/**", " ", ""] };
  expect(toBody(loaded).proxy).toMatchObject({ password: "s3cret", path_filter: { mode: "block", patterns: ["@corp/**"] } });
});

test("toBody for groups and hosted", () => {
  const g = { ...newDraft("npm", "group", "x"), name: "g", members: ["b", "a"] };
  expect(toBody(g)).toEqual({ name: "g", format: "npm", type: "group", whitelist_enabled: false, anonymous: false, members: ["b", "a"] });
  expect(toBody({ ...g, anonymous: true }).anonymous).toBe(true); // per repository (spec 049)
  const h = { ...newDraft("npm", "hosted", "fs"), name: "h", hosted: { write_policy: "deny" as const, version_policy: "release" as const } };
  expect(toBody(h).hosted).toEqual({ write_policy: "deny" });
  expect(toBody({ ...newDraft("maven", "hosted", "fs"), name: "m" }).hosted).toEqual({
    write_policy: "allow_once",
    version_policy: "release",
  });
});

test("sameBody and localErrors", () => {
  const a = { ...newDraft("pypi", "proxy", "fs"), name: "p" };
  expect(sameBody(a, { ...a, status: "offline" })).toBe(true);
  expect(sameBody(a, { ...a, proxy: { ...a.proxy!, url: "https://x/" } })).toBe(false);
  expect(Object.keys(localErrors({ ...a, name: "Bad" })).sort()).toEqual(["name", "proxy.url"]);
});

test("snippets follow spec 013", () => {
  expect(snippet({ name: "npm-up", format: "npm", type: "proxy" }, "alice", loc)).toEqual({
    file: ".npmrc",
    text: "registry=https://gw.example.com/repo/npm-up/\n//gw.example.com/repo/npm-up/:_authToken=<YOUR_TOKEN>",
  });
  expect(snippet({ name: "py", format: "pypi", type: "group" }, "alice", loc).text).toBe(
    "[global]\nindex-url = https://alice:<YOUR_TOKEN>@gw.example.com/repo/py/simple/",
  );
  expect(snippet({ name: "go", format: "go", type: "proxy" }, "alice", loc).text).toStartWith(
    "GOPROXY=https://alice:<YOUR_TOKEN>@gw.example.com/repo/go/\n",
  );
  expect(snippet({ name: "files", format: "raw", type: "hosted" }, "alice", loc).text).toBe(
    "curl -u alice:<YOUR_TOKEN> -T ./file.tar.gz https://gw.example.com/repo/files/tools/file.tar.gz\ncurl -u alice:<YOUR_TOKEN> -O https://gw.example.com/repo/files/tools/file.tar.gz",
  );
  expect(snippet({ name: "files", format: "raw", type: "group" }, "alice", loc).text).not.toContain("-T");
  expect(snippet({ name: "charts", format: "helm", type: "group" }, "alice", loc).text).toStartWith(
    "helm repo add charts https://gw.example.com/repo/charts/ --username alice --password <YOUR_TOKEN>",
  );
  const mvn = snippet({ name: "m", format: "maven", type: "hosted" }, "alice", loc).text;
  expect(mvn).toContain("<mirrorOf>*</mirrorOf>");
  expect(mvn).toContain("<password><YOUR_TOKEN></password>");
  expect(mvn).toContain("<distributionManagement>");
  expect(snippet({ name: "m", format: "maven", type: "proxy" }, "alice", loc).text).not.toContain("distribution");
  expect(snippet({ name: "d", format: "docker", type: "proxy" }, "alice", loc).text).toContain(
    "docker pull gw.example.com/d/<image>:<tag>",
  );
});

test("apk drafts carry a signing section; proxies split pasted keys into PEM blocks", () => {
  const pem = (n: string) => `-----BEGIN PUBLIC KEY-----\n${n}\n-----END PUBLIC KEY-----`;
  const d = newDraft("apk", "proxy", "default");
  expect(d.signing).toEqual({ key: "", upstream_keys: [] });
  expect(localErrors({ ...d, name: "alpine", proxy: { ...d.proxy!, url: "https://x/" } })["signing.key"]).toBeDefined();
  const body = toBody({ ...d, signing: { key: "k", upstream_keys: [`junk\n${pem("A")}\n\n${pem("B")}\n`] } });
  expect(body.signing).toEqual({ key: "k", upstream_keys: [pem("A"), pem("B")] });
  expect(toBody({ ...newDraft("apk", "hosted", "default"), signing: { key: "k" } }).signing).toEqual({ key: "k" });
  expect(newDraft("npm", "hosted", "default").signing).toBeUndefined();
  expect(pemBlocks("  not pem  ")).toEqual(["not pem"]);
  expect(snippet({ name: "alpine", format: "apk", type: "group", signing: { key: "main" } }, "alice", loc).text).toStartWith(
    "wget -O /etc/apk/keys/main.rsa.pub https://gw.example.com/repo/alpine/main.rsa.pub",
  );
});

test("apt drafts carry the apt section (not on proxies) and an OpenPGP key kind", () => {
  const h = newDraft("apt", "hosted", "default");
  expect(h.apt).toEqual({ distribution: "stable", architectures: ["amd64"] });
  expect(newDraft("apt", "group", "default").apt).toEqual({ architectures: ["amd64"] });
  expect(newDraft("apt", "proxy", "default").apt).toBeUndefined();
  expect(keyKind("apt")).toBe("openpgp");
  expect(keyKind("apk")).toBe("rsa");
  const body = toBody({ ...h, signing: { key: "k" }, apt: { distribution: " stable ", architectures: ["amd64", "", "arm64"] } });
  expect(body.apt).toEqual({ architectures: ["amd64", "arm64"], distribution: "stable" });
  const text = snippet({ name: "deb", format: "apt", type: "hosted", signing: { key: "main" }, apt: { distribution: "stable", architectures: [] } }, "alice", loc).text;
  expect(text).toContain("[signed-by=/etc/apt/keyrings/main.asc] https://alice:<YOUR_TOKEN>@gw.example.com/repo/deb/ stable main");
});

test("yum proxies carry the upstream check; snippets write a .repo file", () => {
  const p = newDraft("yum", "proxy", "default");
  expect(p.signing).toEqual({ key: "", upstream_keys: [], upstream_check: "repodata" });
  expect(newDraft("yum", "hosted", "default").signing).toEqual({ key: "" });
  expect(keyKind("yum")).toBe("openpgp");
  const body = toBody({ ...p, signing: { key: "k", upstream_keys: [], upstream_check: "packages" } });
  expect(body.signing?.upstream_check).toBe("packages");
  expect(toBody({ ...newDraft("yum", "hosted", "default"), signing: { key: "k" } }).signing).toEqual({ key: "k" });
  const s = snippet({ name: "el9", format: "yum", type: "proxy", signing: { key: "main" } }, "alice", loc);
  expect(s.file).toBe("/etc/yum.repos.d/el9.repo");
  expect(s.text).toContain("baseurl=https://alice:<YOUR_TOKEN>@gw.example.com/repo/el9/");
  expect(s.text).toContain("gpgkey=https://alice:<YOUR_TOKEN>@gw.example.com/repo/el9/main.asc");
});

test("OS package repositories carry the advisory release, not on groups", () => {
  expect(intelEcosystems("yum")).toEqual(["AlmaLinux", "Rocky Linux", "Red Hat"]);
  expect(intelEcosystems("npm")).toEqual([]);
  expect(hasPolicy("apt")).toBe(true);
  expect(hasPolicy("raw")).toBe(false);
  const h = { ...newDraft("apt", "hosted", "default"), signing: { key: "k" } };
  expect(toBody({ ...h, intel: { ecosystem: "Debian", release: " 12 " } }).intel).toEqual({ ecosystem: "Debian", release: "12" });
  expect(toBody({ ...h, intel: { ecosystem: "Debian", release: "" } }).intel).toBeUndefined();
  const g = { ...newDraft("apt", "group", "default"), signing: { key: "k" } };
  expect(toBody({ ...g, intel: { ecosystem: "Debian", release: "12" } }).intel).toBeUndefined();
});

test("maintenance actions: proxy both, hosted rebuild where there is an index, group invalidate", () => {
  expect(maintenance({ type: "proxy", format: "docker" })).toEqual({ invalidate: true, rebuild: true });
  expect(maintenance({ type: "hosted", format: "npm" })).toEqual({ invalidate: false, rebuild: true });
  expect(maintenance({ type: "hosted", format: "raw" })).toEqual({ invalidate: false, rebuild: false });
  expect(maintenance({ type: "group", format: "maven" })).toEqual({ invalidate: true, rebuild: false });
});

test("a repository opens in the list's sheet, on a tab if one is named", () => {
  expect(repoLink("npm-proxy")).toBe("/repositories?repo=npm-proxy");
  expect(repoLink("npm-proxy", "cleanup")).toBe("/repositories?repo=npm-proxy&tab=cleanup");
});
