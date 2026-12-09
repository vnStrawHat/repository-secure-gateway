-- +goose Up
-- Advisories affecting stored components, and security alerts (spec 019).
CREATE TABLE finding (
    repo_id      BIGINT NOT NULL REFERENCES repository ON DELETE CASCADE,
    component_id BIGINT NOT NULL REFERENCES component ON DELETE CASCADE,
    advisory_id  TEXT NOT NULL,
    kind         TEXT NOT NULL CHECK (kind IN ('vulnerability', 'malicious')),
    severity     TEXT NOT NULL,
    cvss         NUMERIC(3,1),
    has_fix      BOOL NOT NULL,
    first_seen   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (repo_id, component_id, advisory_id)
);
CREATE INDEX finding_kind ON finding (kind);
CREATE INDEX finding_component ON finding (component_id);

CREATE TABLE alert (
    id              BIGSERIAL PRIMARY KEY,
    kind            TEXT NOT NULL CHECK (kind IN ('malicious')),
    key             TEXT NOT NULL UNIQUE, -- dedupe: <repo id>:<component id>:<advisory>
    title           TEXT NOT NULL,
    details         JSONB NOT NULL DEFAULT '{}',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    acknowledged_at TIMESTAMPTZ,
    acknowledged_by TEXT
);
CREATE INDEX alert_open ON alert (created_at DESC) WHERE acknowledged_at IS NULL;

-- Also queued after every intel load; the daily run catches new components.
INSERT INTO task (type, name, schedule, config, next_run_at)
VALUES ('intel-reevaluate', 'intel-reevaluate', '0 5 * * *', '{}', date_trunc('day', now()) + interval '1 day 5 hours');

-- +goose Down
DELETE FROM task WHERE type = 'intel-reevaluate';
DROP TABLE alert;
DROP TABLE finding;
