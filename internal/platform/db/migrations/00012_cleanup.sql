-- +goose Up
CREATE TABLE cleanup_policy (
    id                   BIGSERIAL PRIMARY KEY,
    name                 TEXT NOT NULL UNIQUE CHECK (name ~ '^[a-z0-9][a-z0-9._-]{0,63}$'),
    format               TEXT NOT NULL CHECK (format IN ('maven', 'npm', 'pypi', 'go')),
    description          TEXT NOT NULL DEFAULT '',
    last_downloaded_days INT CHECK (last_downloaded_days BETWEEN 1 AND 3650),
    published_days       INT CHECK (published_days BETWEEN 1 AND 3650),
    path_regex           TEXT,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (last_downloaded_days IS NOT NULL OR published_days IS NOT NULL OR path_regex IS NOT NULL)
);

CREATE TABLE cleanup_policy_repo (
    policy_id BIGINT NOT NULL REFERENCES cleanup_policy ON DELETE CASCADE,
    repo_id   BIGINT NOT NULL REFERENCES repository ON DELETE CASCADE,
    PRIMARY KEY (policy_id, repo_id)
);
CREATE INDEX cleanup_policy_repo_repo ON cleanup_policy_repo (repo_id);

-- +goose Down
DROP TABLE cleanup_policy_repo, cleanup_policy;
