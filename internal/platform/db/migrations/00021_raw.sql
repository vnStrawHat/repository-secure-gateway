-- +goose Up
-- Raw files (spec 039).
ALTER TABLE repository DROP CONSTRAINT repository_format_check;
ALTER TABLE repository ADD CONSTRAINT repository_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker', 'raw'));
ALTER TABLE cleanup_policy DROP CONSTRAINT cleanup_policy_format_check;
ALTER TABLE cleanup_policy ADD CONSTRAINT cleanup_policy_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker', 'raw'));

-- +goose Down
ALTER TABLE cleanup_policy DROP CONSTRAINT cleanup_policy_format_check;
ALTER TABLE cleanup_policy ADD CONSTRAINT cleanup_policy_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker'));
ALTER TABLE repository DROP CONSTRAINT repository_format_check;
ALTER TABLE repository ADD CONSTRAINT repository_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker'));
