-- +goose Up
-- A task is a cron schedule; each due run inserts one job (spec 007).
CREATE TABLE task (
    id          BIGSERIAL PRIMARY KEY,
    type        TEXT NOT NULL,
    name        TEXT NOT NULL UNIQUE,
    schedule    TEXT NOT NULL, -- cron, 5 fields
    config      JSONB NOT NULL DEFAULT '{}',
    enabled     BOOL NOT NULL DEFAULT true,
    next_run_at TIMESTAMPTZ    -- NULL means due now
);

CREATE TABLE job (
    id          BIGSERIAL PRIMARY KEY,
    task_id     BIGINT REFERENCES task ON DELETE SET NULL,
    type        TEXT NOT NULL,
    payload     JSONB NOT NULL DEFAULT '{}',
    status      TEXT NOT NULL CHECK (status IN ('queued', 'running', 'succeeded', 'failed')),
    run_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at  TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    error       TEXT,
    log         TEXT NOT NULL DEFAULT ''
);
CREATE INDEX job_status_run_at ON job (status, run_at);

-- +goose Down
DROP TABLE job;
DROP TABLE task;
