-- +goose Up
-- Vulnerability and malware data per ecosystem (spec 017). A source's sync
-- schedule is its task row, named 'intel-sync:<source>'.
CREATE TABLE intel_source (
    id     BIGSERIAL PRIMARY KEY,
    name   TEXT NOT NULL UNIQUE,
    type   TEXT NOT NULL CHECK (type IN ('osv')),
    mode   TEXT NOT NULL CHECK (mode IN ('online', 'import')),
    config JSONB NOT NULL DEFAULT '{}'
);

CREATE TABLE intel_snapshot (
    id            BIGSERIAL PRIMARY KEY,
    source_id     BIGINT NOT NULL REFERENCES intel_source ON DELETE CASCADE,
    ecosystem     TEXT NOT NULL,
    loaded_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    file_sha256   TEXT NOT NULL DEFAULT '',
    record_count  INT NOT NULL DEFAULT 0,
    added_count   INT NOT NULL DEFAULT 0,
    updated_count INT NOT NULL DEFAULT 0,
    removed_count INT NOT NULL DEFAULT 0,
    status        TEXT NOT NULL CHECK (status IN ('ok', 'failed')),
    error         TEXT NOT NULL DEFAULT ''
);
CREATE INDEX intel_snapshot_latest ON intel_snapshot (source_id, ecosystem, id DESC);

CREATE TABLE advisory (
    source_id  BIGINT NOT NULL REFERENCES intel_source ON DELETE CASCADE,
    ecosystem  TEXT NOT NULL,
    id         TEXT NOT NULL,
    kind       TEXT NOT NULL CHECK (kind IN ('vulnerability', 'malicious')),
    aliases    TEXT[] NOT NULL DEFAULT '{}',
    summary    TEXT NOT NULL DEFAULT '',
    severity   TEXT NOT NULL CHECK (severity IN ('LOW', 'MEDIUM', 'HIGH', 'CRITICAL', 'UNKNOWN')),
    cvss_score NUMERIC(3,1),
    published  TIMESTAMPTZ,
    modified   TIMESTAMPTZ,
    PRIMARY KEY (source_id, ecosystem, id)
);

-- Replaced together with advisory in one transaction: no foreign key, so the
-- bulk delete and COPY stay cheap.
CREATE TABLE advisory_affected (
    source_id   BIGINT NOT NULL,
    ecosystem   TEXT NOT NULL,
    advisory_id TEXT NOT NULL,
    package     TEXT NOT NULL,
    versions    TEXT[] NOT NULL DEFAULT '{}',
    ranges      JSONB NOT NULL DEFAULT '[]',
    has_fix     BOOL NOT NULL
);
CREATE INDEX advisory_affected_package ON advisory_affected (ecosystem, package);
CREATE INDEX advisory_affected_source ON advisory_affected (source_id, ecosystem);

INSERT INTO intel_source (name, type, mode, config)
VALUES ('osv', 'osv', 'online', '{"base_url": "https://storage.googleapis.com/osv-vulnerabilities"}');
-- First sync a few minutes after the first start, then daily.
INSERT INTO task (type, name, schedule, config, next_run_at)
VALUES ('intel-sync', 'intel-sync:osv', '0 4 * * *', '{"source": "osv"}', now() + interval '5 minutes');

-- +goose Down
DELETE FROM task WHERE type = 'intel-sync';
DROP TABLE advisory_affected;
DROP TABLE advisory;
DROP TABLE intel_snapshot;
DROP TABLE intel_source;
