# 038: Notifications (webhooks and e-mail)

Status: Done · Updated: 2026-12-03

## Context

Phase 6 of [005](../005-implementation-plan/spec.md).
- Today the gateway tells people about events only on the Overview screen: new malicious components ([019](../019-m14-findings/spec.md)), blocked downloads and failed jobs.
- Teams want them pushed:
  - CI and chat integrations need a webhook when something is published or blocked;
  - security wants e-mail when a malicious version shows up.

## Goals / Non-goals

Goals:
- Notification channels, each either a webhook (signed HTTP POST) or e-mail (SMTP).
- Each channel subscribes to event patterns.
- Delivery happens outside the request path, with retries and a delivery log. A Test button sends a ping at once.
- SMTP settings, with a test message.

Non-goals:
- Digests or batching: one notification per event.
- Templates.
- Per-user subscriptions: channels are administered.
- Chat-specific formats: a receiver adapts the JSON.

## Design

### Events

An event has a type and a JSON payload. Sources:

| Type | Source | Payload |
|---|---|---|
| any audit action (`content.upload`, `content.delete`, `content.update`, `policy.block`, `policy.warn`, `repository.create`, `user.create`, `auth.login.failed`, `token.create`, `cleanup.run`, …) | every new audit row | `ts, actor, client_ip, target_type, target_id, details` |
| `alert.malicious` | every new malicious alert (019) | `ts, title, details` |
| `job.failed` | a job turning `failed` | `ts, job_id, type, task, error` |
| `ping` | the Test button | `{}` |

- Database triggers on `audit_log`, `alert` and `job` insert into `notification_event`, in the same transaction as the change. Nothing is lost, and nothing is sent for a rolled-back change.
- Triggers write only while at least one enabled channel exists, so the outbox stays empty when notifications are unused.
- `policy.*` audit rows repeat on every client retry. They notify once per action, repository and component every 10 minutes (`notification_throttle`).
- A channel's `events` are patterns matched with `path.Match` against the type: `content.*`, `policy.block`, `*` (everything).

### Schema (migration 00020)

```sql
notification_channel(id, name UNIQUE, kind CHECK IN ('webhook','email'), enabled BOOL,
                     url TEXT, secret TEXT /* sealed */, recipients TEXT[], events TEXT[],
                     created_at, updated_at)
notification_event(id BIGSERIAL, type TEXT, payload JSONB, created_at)          -- outbox
notification_throttle(key TEXT PRIMARY KEY, until TIMESTAMPTZ)                    -- policy.* repeats
notification_delivery(id BIGSERIAL, channel_id → notification_channel ON DELETE CASCADE,
                      event_type TEXT, payload JSONB, status CHECK IN ('pending','delivered','failed'),
                      attempts INT, next_attempt_at, last_status INT, last_error TEXT,
                      created_at, delivered_at)
```

### Delivery

- The loop `notify.Service.Run` runs in the gateway process every 5 s. It is safe with several replicas (`FOR UPDATE SKIP LOCKED`).
- Each pass:
  1. Expands up to 500 events into deliveries, one per enabled matching channel, then deletes the events.
  2. Claims up to 50 due deliveries in one statement, which moves `next_attempt_at` 2 minutes ahead as a lease, so no transaction stays open while sending. It then sends them, 8 at a time, each with a 10 s timeout.
  3. Once an hour, deletes deliveries older than 30 days and expired throttle rows.
- Deliveries are not jobs: a failing receiver must not show up as failed jobs (which would notify `job.failed` in turn).
- Disabling a channel fails its pending deliveries.
- Retries come 30 s, 2 min, 10 min, 1 h and 6 h after a failure. The sixth failure marks the delivery `failed`.
- Webhook request:
  - `POST <url>`, `Content-Type: application/json`;
  - body `{"id": <delivery id>, "event": <type>, "created_at": …, "data": <payload>}`;
  - headers `X-Rsg-Event`, `X-Rsg-Delivery`, `X-Rsg-Timestamp` (Unix seconds) and `X-Rsg-Signature: sha256=<hex HMAC-SHA256(secret, timestamp + "." + body)>`;
  - any 2xx counts as delivered; redirects are not followed (a 3xx is a failure);
  - the receiver's response body is never stored or shown, only its status. Otherwise the Test button could read internal URLs;
  - it goes through the outbound proxy and CA settings ([010](../010-m5-upstream/spec.md)). The URL must be http(s) with a host and no credentials; internal receivers are allowed.
- E-mail:
  - one plain-text message per event and recipient list;
  - subject `[rsg] <type>: <target>`, with control characters replaced (no header injection) and RFC 2047 encoding;
  - body: event, time, actor, target, then the payload as indented JSON.
- SMTP settings are stored in `setting` key `smtp`: host, port, username, password (sealed, write-only), from, and TLS (`starttls`, `tls` or `none`).
  - The mail server is reached directly, not through the outbound HTTP proxy. TLS trusts the system CAs.
  - Authentication with `none` is refused unless the host is the local machine (the password would cross the network in clear text).
  - Connections have a 10 s dial timeout and a 30 s deadline.
- Secrets:
  - The webhook secret is required (16 to 200 characters), sealed with the server key (002 §7.3) and never returned (`secret_set: true`). On update, an empty secret keeps the stored one.
  - Neither the secret nor the SMTP password appears in audit details or logs.

### API

| Route | Permission | Detail |
|---|---|---|
| `GET/POST /api/v1/notification-channels` | settings:read / edit | `{name, kind, enabled, url, secret_set, recipients, events, last_delivery}` |
| `GET/PUT/DELETE /api/v1/notification-channels/{name}` | settings:read / edit | PUT keeps the name and the kind |
| `POST /api/v1/notification-channels/{name}/test` | settings:edit | sends `ping` synchronously; `{ok, status, error, duration_ms}` |
| `GET /api/v1/notification-channels/{name}/deliveries` | settings:read | the last 100 |
| `GET/PUT /api/v1/settings/smtp` | settings:read / edit | the password is write-only |
| `POST /api/v1/settings/smtp/test` | settings:edit | `{to}` sends one message synchronously |

All changes are audited (`notification_channel.create|update|delete`, `settings.smtp.update`).

### UI

- Settings → Notifications tab (settings:read; edit with settings:edit):
  - a table of name, kind, target, events, enabled and the last delivery;
  - a create and edit dialog with kind, URL and secret (with a Generate button) or recipients, event checkboxes for common types plus custom patterns, and Enabled;
  - a Test button showing the result;
  - a Deliveries dialog listing status, attempts, last status or error, and time.
- The same tab has an E-mail section with the SMTP fields and "Send test".

## Tasks

- [x] Migration (tables, triggers), `internal/platform/notify` (channels, SMTP settings, loop, webhook, e-mail) + tests
- [x] API, OpenAPI; wiring in `cmd/rsg`
- [x] UI: Settings Notifications tab (channels, deliveries, E-mail section)
- [x] e2e: webhook receiver gets a signed `content.upload` and a `policy.block`
- [x] Docs: 001, 002, 004, 005; Handoff

## Verification

1. `scripts/test.sh -count=1` passes; UI typecheck, tests and build pass.
2. Unit tests:
   - Triggers fill the outbox only with an enabled channel, and a rolled-back change sends nothing.
   - Pattern matching works.
   - A webhook receiver checks the signature; a failing receiver is retried and finally marked `failed`.
   - The test button reports the receiver's status.
   - Secrets are never returned.
   - E-mail goes to a fake SMTP server (in the test) with STARTTLS off and with auth.
3. `scripts/e2e.sh` passes with case O9 "webhook":
   - a receiver started by the test gets a signed `content.upload` within 15 s after a Maven deploy;
   - it gets exactly one `policy.block` for three attempts at a blocked download.

## Handoff

- Done: unit tests (`internal/platform/notify`, `TestNotificationChannels`), UI checks and the e2e case pass.
- The Notifications tab has not been opened in a browser. E-mail was checked only against the fake SMTP server in `notify_test.go`.
- Event types are audit actions, so a new audit action is a new event with no code change.
- Next: nothing open.
