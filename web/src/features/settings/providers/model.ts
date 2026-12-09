import type { AuthProvider, AuthProviderBody, GroupMapping, ProviderType } from "@/api/types";

/**
 * One config key of a provider type (internal/security/external/check.go).
 * `def` is the server's default, prefilled on create; `heading` starts a group in the form.
 */
export type ConfigField = {
  key: string;
  label: string;
  kind?: "text" | "secret" | "bool" | "seconds" | "xml";
  def?: string | boolean;
  required?: boolean;
  help?: string;
  placeholder?: string;
  heading?: string;
};

export const providerTypes: { key: ProviderType; label: string; help: string }[] = [
  { key: "ldap", label: "LDAP", help: "Directory username and password, in the sign-in form and for build tools." },
  { key: "oidc", label: "OpenID Connect", help: "A sign-in button; users create tokens for build tools." },
  { key: "saml", label: "SAML", help: "A sign-in button; users create tokens for build tools." },
];

export const configFields: Record<ProviderType, ConfigField[]> = {
  ldap: [
    { key: "url", label: "URL", required: true, heading: "Connection", placeholder: "ldaps://ldap.example.com", help: "ldaps://host[:port], or ldap:// with StartTLS." },
    { key: "timeout_seconds", label: "Timeout (s)", kind: "seconds", def: "10" },
    { key: "start_tls", label: "StartTLS", kind: "bool", def: false },
    { key: "bind_dn", label: "Service account DN", placeholder: "cn=gateway,ou=services,dc=example,dc=com", help: "Used to search; empty: anonymous search." },
    { key: "bind_password", label: "Service account password", kind: "secret" },
    { key: "user_base_dn", label: "User base DN", required: true, heading: "Users", placeholder: "ou=people,dc=example,dc=com" },
    { key: "user_filter", label: "User filter", def: "(uid={username})", help: "{username} is the typed username, escaped." },
    { key: "email_attr", label: "Email attribute", def: "mail" },
    { key: "group_base_dn", label: "Group base DN", heading: "Groups", placeholder: "ou=groups,dc=example,dc=com", help: "Empty: groups are not looked up." },
    { key: "group_filter", label: "Group filter", def: "(member={dn})", help: "{dn} is the user's DN." },
    { key: "group_name_attr", label: "Group name attribute", def: "cn" },
  ],
  oidc: [
    { key: "issuer", label: "Issuer URL", required: true, heading: "Issuer", placeholder: "https://sso.example.com", help: "https; discovery at <issuer>/.well-known/openid-configuration." },
    { key: "display_name", label: "Button text", help: "Shown on the sign-in page; empty: the provider name." },
    { key: "client_id", label: "Client ID", required: true },
    { key: "client_secret", label: "Client secret", kind: "secret" },
    { key: "scopes", label: "Scopes", def: "openid profile email", help: "Space-separated; openid is always sent." },
    { key: "username_claim", label: "Username claim", def: "preferred_username", heading: "Claims", help: "Lowercased; must be a valid user name." },
    { key: "email_claim", label: "Email claim", def: "email" },
    { key: "groups_claim", label: "Groups claim", def: "groups", help: "A list of names or a single name." },
  ],
  saml: [
    { key: "idp_metadata", label: "Identity provider metadata", kind: "xml", required: true, heading: "Identity provider", placeholder: "<EntityDescriptor …>", help: "Paste the XML (at most 100 KB): entity ID, HTTP-Redirect sign-in endpoint and signing certificate." },
    { key: "display_name", label: "Button text", help: "Shown on the sign-in page; empty: the provider name." },
    { key: "sp_entity_id", label: "Gateway entity ID", help: "Empty: the SP metadata URL." },
    { key: "username_attr", label: "Username attribute", heading: "Attributes", help: "Empty: the NameID. Lowercased; must be a valid user name." },
    { key: "email_attr", label: "Email attribute", def: "email" },
    { key: "groups_attr", label: "Groups attribute", def: "groups" },
  ],
};

export type ConfigDraft = Record<string, string | boolean>;

export type ProviderDraft = {
  name: string;
  type: ProviderType;
  enabled: boolean;
  position: string;
  config: ConfigDraft;
  default_roles: string[];
  mappings: GroupMapping[];
};

/** Form values from stored config (or the defaults): secrets never prefilled, responses only say they are set. */
function configDraft(type: ProviderType, stored: AuthProvider["config"] = {}): ConfigDraft {
  return Object.fromEntries(
    configFields[type].map((f) => {
      if (f.kind === "bool") return [f.key, (stored[f.key] ?? f.def) === true];
      if (f.kind === "secret") return [f.key, ""];
      return [f.key, String(stored[f.key] ?? f.def ?? "")];
    }),
  );
}

/** A new LDAP provider at `position`, or `p` as stored. */
export function providerDraft(p?: AuthProvider, position = 0): ProviderDraft {
  if (!p) return { name: "", type: "ldap", enabled: true, position: String(position), config: configDraft("ldap"), default_roles: [], mappings: [] };
  return {
    name: p.name,
    type: p.type,
    enabled: p.enabled,
    position: String(p.position),
    config: configDraft(p.type, p.config),
    default_roles: [...p.default_roles],
    mappings: p.mappings.map((m) => ({ group: m.group, roles: [...m.roles] })),
  };
}

/** Switches the type of a new provider: its settings start over from the type's defaults. */
export const withType = (d: ProviderDraft, type: ProviderType): ProviderDraft => ({ ...d, type, config: configDraft(type) });

export const isLdaps = (url: unknown) => String(url ?? "").trim().toLowerCase().startsWith("ldaps://");

/**
 * The POST/PUT body. PUT replaces settings, mappings and default roles, so
 * everything is always sent. Secrets only when typed (empty keeps the stored
 * one); an empty number means the server default; StartTLS off for ldaps://;
 * blank mapping rows dropped.
 */
export function providerBody(d: ProviderDraft): AuthProviderBody {
  const config: AuthProviderBody["config"] = {};
  for (const f of configFields[d.type]) {
    const v = d.config[f.key];
    if (f.kind === "bool") config[f.key] = v === true && !(f.key === "start_tls" && isLdaps(d.config.url));
    else if (f.kind === "secret") {
      if (v) config[f.key] = v;
    } else if (f.kind === "seconds") {
      if (String(v).trim()) config[f.key] = Number(v);
    } else config[f.key] = String(v ?? "").trim();
  }
  return {
    name: d.name.trim(),
    type: d.type,
    enabled: d.enabled,
    position: Number(d.position) || 0,
    config,
    default_roles: d.default_roles,
    mappings: d.mappings.map((m) => ({ group: m.group.trim(), roles: m.roles })).filter((m) => m.group || m.roles.length),
  };
}

/** The stored provider with `enabled` flipped; the stored secret is kept. */
export const toggledBody = (p: AuthProvider) => providerBody({ ...providerDraft(p), enabled: !p.enabled });

/** The server drops a group without roles silently: refuse it here instead. "" when fine. */
export function mappingProblem(mappings: GroupMapping[]): string {
  const m = mappings.find((x) => x.group.trim() && x.roles.length === 0);
  return m ? `Choose at least one role for group ${m.group.trim()}.` : "";
}

/** The next free position, so a new provider comes last. */
export const nextPosition = (ps: AuthProvider[]) => Math.min(1000, Math.max(-1, ...ps.map((p) => p.position)) + 1);

export const typeLabel = (t: string) => providerTypes.find((x) => x.key === t)?.label ?? t;

/** What the list shows as the provider's address. */
export function providerTarget(p: AuthProvider): string {
  if (p.type === "ldap") return String(p.config.url ?? "");
  if (p.type === "oidc") return String(p.config.issuer ?? "");
  // The identity provider's entity ID, from the pasted metadata.
  return /entityID="([^"]+)"/.exec(String(p.config.idp_metadata ?? ""))?.[1] ?? "";
}

/** Gateway URLs to register at the identity provider; `name` may still be empty on create. */
export function callbackUrls(origin: string, type: ProviderType, name: string) {
  // Provider names are [a-z0-9._-]: nothing to escape.
  const base = `${origin}/api/v1/auth/${type}/${name.trim() || "<name>"}`;
  return { redirect: `${base}/callback`, acs: `${base}/acs`, metadata: `${base}/metadata` };
}
