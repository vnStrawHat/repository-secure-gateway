import type { Outbound, ScannerSettings, ScannerStatus } from "@/api/types";
import type { Tone } from "@/components/StatusBadge";

/** Only the writable keys of the scanner status (the server rejects unknown ones), trimmed. */
export const scannerBody = (s: ScannerSettings): ScannerSettings => ({
  db_repository: s.db_repository.trim(),
  java_db_repository: s.java_db_repository.trim(),
});

/** Badge for the last database sync; "" means it never ran. */
export function syncView(s: ScannerStatus["last_sync"]["status"]): { tone: Tone; label: string } {
  if (s === "ok") return { tone: "positive", label: "Succeeded" };
  if (s === "failed") return { tone: "danger", label: "Failed" };
  return { tone: "neutral", label: "Never run" };
}

/** The outbound form's state: no-proxy hosts as one text, one per line; password empty = keep. */
export type OutboundDraft = { proxy_url: string; no_proxy: string; username: string; password: string; ca_pem: string };

export function outboundDraft(o: Outbound): OutboundDraft {
  return {
    proxy_url: o.proxy_url,
    no_proxy: (o.no_proxy ?? []).join("\n"),
    username: o.username ?? "",
    password: "",
    ca_pem: o.ca_pem ?? "",
  };
}

/** The PUT body: blank lines dropped; the password only when replaced (empty keeps the stored one). */
export function outboundBody(d: OutboundDraft): Outbound {
  const body: Outbound = {
    proxy_url: d.proxy_url.trim(),
    no_proxy: d.no_proxy
      .split(/[\n,]/)
      .map((h) => h.trim())
      .filter(Boolean),
    username: d.username.trim(),
    ca_pem: d.ca_pem.trim(),
  };
  if (d.password) body.password = d.password;
  return body;
}
