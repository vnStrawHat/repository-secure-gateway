-- +goose Up
-- OpenPGP signing keys and Debian packages (spec 042).
ALTER TABLE signing_key DROP CONSTRAINT signing_key_kind_check;
ALTER TABLE signing_key ADD CONSTRAINT signing_key_kind_check CHECK (kind IN ('rsa', 'openpgp'));
ALTER TABLE repository DROP CONSTRAINT repository_format_check;
ALTER TABLE repository ADD CONSTRAINT repository_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker', 'raw', 'helm', 'apk', 'apt'));
ALTER TABLE cleanup_policy DROP CONSTRAINT cleanup_policy_format_check;
ALTER TABLE cleanup_policy ADD CONSTRAINT cleanup_policy_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker', 'raw', 'helm', 'apk', 'apt'));

-- +goose Down
ALTER TABLE cleanup_policy DROP CONSTRAINT cleanup_policy_format_check;
ALTER TABLE cleanup_policy ADD CONSTRAINT cleanup_policy_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker', 'raw', 'helm', 'apk'));
ALTER TABLE repository DROP CONSTRAINT repository_format_check;
ALTER TABLE repository ADD CONSTRAINT repository_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker', 'raw', 'helm', 'apk'));
DELETE FROM signing_key WHERE kind = 'openpgp';
ALTER TABLE signing_key DROP CONSTRAINT signing_key_kind_check;
ALTER TABLE signing_key ADD CONSTRAINT signing_key_kind_check CHECK (kind IN ('rsa'));
