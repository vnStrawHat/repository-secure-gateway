-- +goose Up
-- RPM packages (spec 043).
ALTER TABLE repository DROP CONSTRAINT repository_format_check;
ALTER TABLE repository ADD CONSTRAINT repository_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker', 'raw', 'helm', 'apk', 'apt', 'yum'));
ALTER TABLE cleanup_policy DROP CONSTRAINT cleanup_policy_format_check;
ALTER TABLE cleanup_policy ADD CONSTRAINT cleanup_policy_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker', 'raw', 'helm', 'apk', 'apt', 'yum'));

-- +goose Down
ALTER TABLE cleanup_policy DROP CONSTRAINT cleanup_policy_format_check;
ALTER TABLE cleanup_policy ADD CONSTRAINT cleanup_policy_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker', 'raw', 'helm', 'apk', 'apt'));
ALTER TABLE repository DROP CONSTRAINT repository_format_check;
ALTER TABLE repository ADD CONSTRAINT repository_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker', 'raw', 'helm', 'apk', 'apt'));
