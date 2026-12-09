-- +goose Up
-- Partitioned by month; partitions are created ahead by db.EnsureMonthlyPartitions
-- (at startup and by the daily partition-maintenance task).
CREATE TABLE audit_log (
    id          BIGSERIAL,
    ts          TIMESTAMPTZ NOT NULL DEFAULT now(),
    actor       TEXT NOT NULL,             -- username, "anonymous" or "system"
    actor_id    BIGINT,
    client_ip   TEXT NOT NULL DEFAULT '',
    action      TEXT NOT NULL,             -- e.g. "user.create", "auth.login.failed"
    target_type TEXT NOT NULL DEFAULT '',
    target_id   TEXT NOT NULL DEFAULT '',
    details     JSONB NOT NULL DEFAULT '{}',
    PRIMARY KEY (id, ts)
) PARTITION BY RANGE (ts);
CREATE INDEX audit_log_ts ON audit_log (ts DESC);
CREATE INDEX audit_log_action ON audit_log (action, ts DESC);

-- +goose Down
DROP TABLE audit_log;
