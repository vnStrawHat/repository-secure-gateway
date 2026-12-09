import { expect, test } from "bun:test";
import { outboundBody, outboundDraft, scannerBody, syncView } from "./model";

test("scannerBody sends only the two references, trimmed; syncView", () => {
  const status = {
    db_repository: " registry.example.com/scan/db:2 ",
    java_db_repository: "registry.example.com/scan/java-db:1",
    trivy: { path: "/usr/local/bin/scanner", version: "1.0" },
    db: null,
    java_db: null,
    last_sync: { at: null, status: "" as const },
  };
  expect(scannerBody(status)).toEqual({
    db_repository: "registry.example.com/scan/db:2",
    java_db_repository: "registry.example.com/scan/java-db:1",
  });
  expect(syncView("").label).toBe("Never run");
  expect(syncView("failed").tone).toBe("danger");
});

test("outboundDraft of unset settings", () => {
  expect(outboundDraft({ proxy_url: "", no_proxy: null, password_set: false })).toEqual({
    proxy_url: "",
    no_proxy: "",
    username: "",
    password: "",
    ca_pem: "",
  });
});

test("outboundBody: hosts one per line, password only when replaced", () => {
  const d = outboundDraft({ proxy_url: " http://p.example.com:3128 ", no_proxy: [".a.test", "b.test"], username: "u", password_set: true });
  expect(d.no_proxy).toBe(".a.test\nb.test");
  expect(outboundBody({ ...d, no_proxy: ".a.test\n\n  b.test , c.test\n" })).toEqual({
    proxy_url: "http://p.example.com:3128",
    no_proxy: [".a.test", "b.test", "c.test"],
    username: "u",
    ca_pem: "",
  });
  expect(outboundBody({ ...d, password: "new-secret" }).password).toBe("new-secret");
});
