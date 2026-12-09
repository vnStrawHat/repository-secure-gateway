-- +goose Up
-- Signing keys and Alpine packages (spec 041).
CREATE TABLE signing_key (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE CHECK (name ~ '^[a-z0-9][a-z0-9._-]{0,63}$'),
    kind        TEXT NOT NULL CHECK (kind IN ('rsa')),
    private     TEXT NOT NULL, -- sealed PEM
    public      TEXT NOT NULL, -- PEM
    fingerprint TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE repository DROP CONSTRAINT repository_format_check;
ALTER TABLE repository ADD CONSTRAINT repository_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker', 'raw', 'helm', 'apk'));
ALTER TABLE cleanup_policy DROP CONSTRAINT cleanup_policy_format_check;
ALTER TABLE cleanup_policy ADD CONSTRAINT cleanup_policy_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker', 'raw', 'helm', 'apk'));

-- +goose Down
ALTER TABLE cleanup_policy DROP CONSTRAINT cleanup_policy_format_check;
ALTER TABLE cleanup_policy ADD CONSTRAINT cleanup_policy_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker', 'raw', 'helm'));
ALTER TABLE repository DROP CONSTRAINT repository_format_check;
ALTER TABLE repository ADD CONSTRAINT repository_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker', 'raw', 'helm'));
DROP TABLE signing_key;
