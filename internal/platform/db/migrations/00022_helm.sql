-- +goose Up
-- Helm charts (spec 040).
ALTER TABLE repository DROP CONSTRAINT repository_format_check;
ALTER TABLE repository ADD CONSTRAINT repository_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker', 'raw', 'helm'));
ALTER TABLE cleanup_policy DROP CONSTRAINT cleanup_policy_format_check;
ALTER TABLE cleanup_policy ADD CONSTRAINT cleanup_policy_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker', 'raw', 'helm'));

-- +goose Down
ALTER TABLE cleanup_policy DROP CONSTRAINT cleanup_policy_format_check;
ALTER TABLE cleanup_policy ADD CONSTRAINT cleanup_policy_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker', 'raw'));
ALTER TABLE repository DROP CONSTRAINT repository_format_check;
ALTER TABLE repository ADD CONSTRAINT repository_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker', 'raw'));
