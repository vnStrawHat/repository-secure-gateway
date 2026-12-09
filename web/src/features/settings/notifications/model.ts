import type { NotificationChannel } from "@/api/types";

/** Event patterns offered as checkboxes; anything else goes in "Other patterns". */
export const commonEvents: { value: string; hint: string }[] = [
  { value: "content.upload", hint: "a package or image is published" },
  { value: "content.delete", hint: "content is deleted" },
  { value: "policy.block", hint: "a download is blocked" },
  { value: "policy.warn", hint: "a download is allowed with a warning" },
  { value: "alert.malicious", hint: "a malicious version is found" },
  { value: "job.failed", hint: "a task run fails" },
  { value: "auth.login.failed", hint: "a sign-in fails" },
  { value: "*", hint: "every event" },
];

export type ChannelDraft = {
  name: string;
  kind: NotificationChannel["kind"];
  enabled: boolean;
  url: string;
  secret: string;
  recipients: string;
  events: string[];
  other: string;
};

const common = new Set(commonEvents.map((e) => e.value));

export function channelDraft(c?: NotificationChannel): ChannelDraft {
  const events = c?.events ?? ["content.upload", "policy.block"];
  return {
    name: c?.name ?? "",
    kind: c?.kind ?? "webhook",
    enabled: c?.enabled ?? true,
    url: c?.url ?? "",
    secret: "",
    recipients: (c?.recipients ?? []).join("\n"),
    events: events.filter((e) => common.has(e)),
    other: events.filter((e) => !common.has(e)).join("\n"),
  };
}

const lines = (s: string) =>
  s
    .split(/[\n,]/)
    .map((l) => l.trim())
    .filter(Boolean);

/** Only the kind's fields; an empty secret keeps the stored one. */
export function channelBody(d: ChannelDraft): NotificationChannel {
  const events = [...new Set([...d.events, ...lines(d.other)])];
  const base = {
    name: d.name.trim(),
    kind: d.kind,
    enabled: d.enabled,
    events,
  };
  if (d.kind === "email") return { ...base, url: "", recipients: lines(d.recipients) };
  return {
    ...base,
    url: d.url.trim(),
    recipients: [],
    ...(d.secret ? { secret: d.secret } : {}),
  };
}

/** A random 32-character secret for a new webhook. */
export function newSecret(): string {
  const b = new Uint8Array(24);
  crypto.getRandomValues(b);
  return btoa(String.fromCharCode(...b)).replace(/[+/=]/g, (c) => ({ "+": "-", "/": "_", "=": "" })[c]!);
}

export const channelTarget = (c: NotificationChannel) => (c.kind === "webhook" ? c.url : (c.recipients ?? []).join(", "));
