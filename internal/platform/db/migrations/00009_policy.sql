-- +goose Up
-- Whitelist entries, rules and exceptions (spec 018). Whether a whitelist is
-- enforced is the repository's own whitelist_enabled setting.
CREATE TABLE whitelist_entry (
    id         BIGSERIAL PRIMARY KEY,
    repo_id    BIGINT NOT NULL REFERENCES repository ON DELETE CASCADE,
    package    TEXT NOT NULL,
    versions   TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX whitelist_entry_repo ON whitelist_entry (repo_id);

CREATE TABLE policy_rule (
    id              BIGSERIAL PRIMARY KEY,
    name            TEXT NOT NULL UNIQUE,
    repo_id         BIGINT REFERENCES repository ON DELETE CASCADE, -- NULL: global
    min_severity    TEXT CHECK (min_severity IN ('LOW', 'MEDIUM', 'HIGH', 'CRITICAL')),
    min_cvss        NUMERIC(3,1),
    fix             TEXT NOT NULL DEFAULT 'any' CHECK (fix IN ('any', 'available', 'none')),
    include_unknown BOOL NOT NULL DEFAULT false,
    action          TEXT NOT NULL CHECK (action IN ('block', 'warn')),
    enabled         BOOL NOT NULL DEFAULT true,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (min_severity IS NOT NULL OR min_cvss IS NOT NULL)
);

CREATE TABLE policy_exception (
    id          BIGSERIAL PRIMARY KEY,
    repo_id     BIGINT REFERENCES repository ON DELETE CASCADE, -- NULL: every repository
    format      TEXT NOT NULL,
    package     TEXT NOT NULL,
    versions    TEXT NOT NULL DEFAULT '',
    advisory_id TEXT NOT NULL DEFAULT '', -- '': any advisory
    reason      TEXT NOT NULL,
    approved_by TEXT NOT NULL,
    expires_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE policy_exception;
DROP TABLE policy_rule;
DROP TABLE whitelist_entry;
