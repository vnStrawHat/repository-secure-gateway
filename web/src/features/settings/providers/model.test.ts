import { expect, test } from "bun:test";
import type { AuthProvider } from "@/api/types";
import {
  callbackUrls,
  mappingProblem,
  nextPosition,
  providerBody,
  providerDraft,
  providerTarget,
  toggledBody,
  withType,
} from "./model";

const stored: AuthProvider = {
  name: "corp",
  type: "ldap",
  enabled: true,
  position: 5,
  config: {
    url: "ldaps://ldap.example.com",
    start_tls: false,
    bind_dn: "cn=svc,dc=example,dc=com",
    bind_password_set: true,
    user_base_dn: "ou=people,dc=example,dc=com",
    user_filter: "(uid={username})",
    email_attr: "mail",
    group_base_dn: "ou=groups,dc=example,dc=com",
    group_filter: "(member={dn})",
    group_name_attr: "cn",
    timeout_seconds: 10,
  },
  default_roles: ["viewer"],
  mappings: [{ group: "developers", roles: ["dev-read", "dev-write"] }],
  users: 3,
};

test("create: server defaults prefilled, timeout a number, no password key when empty", () => {
  const d = providerDraft(undefined, 7);
  expect(d.position).toBe("7");
  expect(d.config.user_filter).toBe("(uid={username})");
  const b = providerBody({ ...d, name: " corp ", config: { ...d.config, url: " ldap://h:389 ", start_tls: true, user_base_dn: "dc=x" } });
  expect(b.name).toBe("corp");
  expect(b.position).toBe(7);
  expect(b.config.url).toBe("ldap://h:389");
  expect(b.config.start_tls).toBe(true);
  expect(b.config.timeout_seconds).toBe(10);
  expect("bind_password" in b.config).toBe(false);
});

test("edit round trip: no secret echoed, no read-only keys, password sent only when typed", () => {
  const b = providerBody(providerDraft(stored));
  expect(b).toEqual({
    name: "corp",
    type: "ldap",
    enabled: true,
    position: 5,
    config: {
      url: "ldaps://ldap.example.com",
      start_tls: false,
      bind_dn: "cn=svc,dc=example,dc=com",
      user_base_dn: "ou=people,dc=example,dc=com",
      user_filter: "(uid={username})",
      email_attr: "mail",
      group_base_dn: "ou=groups,dc=example,dc=com",
      group_filter: "(member={dn})",
      group_name_attr: "cn",
      timeout_seconds: 10,
    },
    default_roles: ["viewer"],
    mappings: [{ group: "developers", roles: ["dev-read", "dev-write"] }],
  });
  const d = providerDraft(stored);
  expect(providerBody({ ...d, config: { ...d.config, bind_password: "new secret" } }).config.bind_password).toBe("new secret");
});

test("StartTLS is off for ldaps://, empty timeout falls back to the server default", () => {
  const d = providerDraft(stored);
  const b = providerBody({ ...d, config: { ...d.config, start_tls: true, timeout_seconds: " " } });
  expect(b.config.start_tls).toBe(false);
  expect("timeout_seconds" in b.config).toBe(false);
});

test("toggle keeps settings, mappings and default roles (PUT replaces them)", () => {
  const b = toggledBody(stored);
  expect(b.enabled).toBe(false);
  expect(b.mappings).toEqual(stored.mappings);
  expect(b.default_roles).toEqual(["viewer"]);
  expect(Object.keys(b.config).some((k) => k.includes("password"))).toBe(false);
});

test("OIDC: type switch resets settings to the type's defaults; client secret write-only", () => {
  const d = withType({ ...providerDraft(), name: "sso", mappings: [{ group: "g", roles: ["r"] }] }, "oidc");
  expect(d.mappings).toEqual([{ group: "g", roles: ["r"] }]);
  const b = providerBody({ ...d, config: { ...d.config, issuer: " https://sso.example.com ", client_id: "gw" } });
  expect(b.type).toBe("oidc");
  expect(b.config).toEqual({
    issuer: "https://sso.example.com",
    display_name: "",
    client_id: "gw",
    scopes: "openid profile email",
    username_claim: "preferred_username",
    email_claim: "email",
    groups_claim: "groups",
  });
  const p: AuthProvider = { ...stored, type: "oidc", config: { ...b.config, client_secret_set: true } };
  expect("client_secret" in toggledBody(p).config).toBe(false);
  expect(providerTarget(p)).toBe("https://sso.example.com");
});

test("SAML: metadata kept as pasted (trimmed), target is the IdP entity ID", () => {
  const xml = '<EntityDescriptor entityID="https://idp.example.com/meta">…</EntityDescriptor>';
  const d = withType(providerDraft(), "saml");
  const b = providerBody({ ...d, name: "saml1", config: { ...d.config, idp_metadata: `\n${xml}\n` } });
  expect(b.config).toEqual({
    idp_metadata: xml,
    display_name: "",
    sp_entity_id: "",
    username_attr: "",
    email_attr: "email",
    groups_attr: "groups",
  });
  expect(providerTarget({ ...stored, type: "saml", config: b.config })).toBe("https://idp.example.com/meta");
});

test("callbackUrls", () => {
  expect(callbackUrls("https://gw.example.com", "oidc", " sso ").redirect).toBe("https://gw.example.com/api/v1/auth/oidc/sso/callback");
  expect(callbackUrls("https://gw.example.com", "saml", "").acs).toBe("https://gw.example.com/api/v1/auth/saml/<name>/acs");
});

test("mappings: blank rows dropped, groups trimmed, a group without roles refused", () => {
  const d = { ...providerDraft(stored), mappings: [{ group: "  ops ", roles: ["admin"] }, { group: " ", roles: [] }] };
  expect(providerBody(d).mappings).toEqual([{ group: "ops", roles: ["admin"] }]);
  expect(mappingProblem(d.mappings)).toBe("");
  expect(mappingProblem([{ group: "qa", roles: [] }])).toBe("Choose at least one role for group qa.");
});

test("nextPosition", () => {
  expect(nextPosition([])).toBe(0);
  expect(nextPosition([stored, { ...stored, position: 2 }])).toBe(6);
});
