-- +goose Up
-- Notifications (spec 038): channels, the event outbox filled by triggers, deliveries.
CREATE TABLE notification_channel (
    id         BIGSERIAL PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE CHECK (name ~ '^[a-z0-9][a-z0-9._-]{0,63}$'),
    kind       TEXT NOT NULL CHECK (kind IN ('webhook', 'email')),
    enabled    BOOLEAN NOT NULL DEFAULT true,
    url        TEXT NOT NULL DEFAULT '',
    secret     TEXT NOT NULL DEFAULT '', -- sealed
    recipients TEXT[] NOT NULL DEFAULT '{}',
    events     TEXT[] NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE notification_event (
    id         BIGSERIAL PRIMARY KEY,
    type       TEXT NOT NULL,
    payload    JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE notification_delivery (
    id              BIGSERIAL PRIMARY KEY,
    channel_id      BIGINT NOT NULL REFERENCES notification_channel ON DELETE CASCADE,
    event_type      TEXT NOT NULL,
    payload         JSONB NOT NULL,
    status          TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'delivered', 'failed')),
    attempts        INT NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_status     INT,
    last_error      TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    delivered_at    TIMESTAMPTZ
);
CREATE INDEX notification_delivery_due ON notification_delivery (next_attempt_at) WHERE status = 'pending';
CREATE INDEX notification_delivery_channel ON notification_delivery (channel_id, id DESC);

-- Repeated policy decisions (every client retry) notify once per 10 minutes.
CREATE TABLE notification_throttle (
    key   TEXT PRIMARY KEY,
    until TIMESTAMPTZ NOT NULL
);

-- +goose StatementBegin
CREATE FUNCTION notify_event(ev_type TEXT, payload JSONB) RETURNS void AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM notification_channel WHERE enabled) THEN
        INSERT INTO notification_event (type, payload) VALUES (ev_type, payload);
    END IF;
END $$ LANGUAGE plpgsql;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION audit_notify() RETURNS trigger AS $$
DECLARE n INT;
BEGIN
    IF NOT EXISTS (SELECT 1 FROM notification_channel WHERE enabled) THEN
        RETURN NULL;
    END IF;
    IF NEW.action LIKE 'policy.%' THEN
        INSERT INTO notification_throttle (key, until)
        VALUES (NEW.action || ' ' || coalesce(NEW.details->>'repository', '') || ' ' || NEW.target_id, now() + interval '10 minutes')
        ON CONFLICT (key) DO UPDATE SET until = EXCLUDED.until WHERE notification_throttle.until < now();
        GET DIAGNOSTICS n = ROW_COUNT;
        IF n = 0 THEN
            RETURN NULL;
        END IF;
    END IF;
    PERFORM notify_event(NEW.action, jsonb_build_object('ts', NEW.ts, 'actor', NEW.actor, 'client_ip', NEW.client_ip,
        'target_type', NEW.target_type, 'target_id', NEW.target_id, 'details', NEW.details));
    RETURN NULL;
END $$ LANGUAGE plpgsql;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION alert_notify() RETURNS trigger AS $$
BEGIN
    PERFORM notify_event('alert.' || NEW.kind, jsonb_build_object('ts', NEW.created_at, 'title', NEW.title, 'details', NEW.details));
    RETURN NULL;
END $$ LANGUAGE plpgsql;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION job_notify() RETURNS trigger AS $$
BEGIN
    PERFORM notify_event('job.failed', jsonb_build_object('ts', coalesce(NEW.finished_at, now()), 'job_id', NEW.id, 'type', NEW.type,
        'task', (SELECT name FROM task WHERE id = NEW.task_id), 'error', NEW.error));
    RETURN NULL;
END $$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER audit_notify AFTER INSERT ON audit_log FOR EACH ROW EXECUTE FUNCTION audit_notify();
CREATE TRIGGER alert_notify AFTER INSERT ON alert FOR EACH ROW EXECUTE FUNCTION alert_notify();
CREATE TRIGGER job_notify AFTER UPDATE OF status ON job FOR EACH ROW
    WHEN (NEW.status = 'failed' AND OLD.status IS DISTINCT FROM 'failed') EXECUTE FUNCTION job_notify();

-- +goose Down
DROP TRIGGER job_notify ON job;
DROP TRIGGER alert_notify ON alert;
DROP TRIGGER audit_notify ON audit_log;
DROP FUNCTION job_notify();
DROP FUNCTION alert_notify();
DROP FUNCTION audit_notify();
DROP FUNCTION notify_event(TEXT, JSONB);
DROP TABLE notification_throttle;
DROP TABLE notification_delivery;
DROP TABLE notification_event;
DROP TABLE notification_channel;
