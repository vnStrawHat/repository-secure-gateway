-- +goose Up
-- Cleanup criteria (spec 036): release type, keep the newest N, keep paths; Docker.
ALTER TABLE cleanup_policy
  ADD COLUMN release_type TEXT NULL CHECK (release_type IN ('prerelease', 'release')),
  ADD COLUMN retain INT NULL CHECK (retain BETWEEN 1 AND 1000),
  ADD COLUMN keep_regex TEXT NULL;
ALTER TABLE cleanup_policy DROP CONSTRAINT cleanup_policy_check;
ALTER TABLE cleanup_policy ADD CONSTRAINT cleanup_policy_check CHECK (last_downloaded_days IS NOT NULL OR published_days IS NOT NULL
  OR path_regex IS NOT NULL OR release_type IS NOT NULL OR retain IS NOT NULL);
ALTER TABLE cleanup_policy DROP CONSTRAINT cleanup_policy_format_check;
ALTER TABLE cleanup_policy ADD CONSTRAINT cleanup_policy_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker'));

-- +goose Down
DELETE FROM cleanup_policy WHERE format = 'docker' OR (last_downloaded_days IS NULL AND published_days IS NULL AND path_regex IS NULL);
ALTER TABLE cleanup_policy DROP CONSTRAINT cleanup_policy_format_check;
ALTER TABLE cleanup_policy ADD CONSTRAINT cleanup_policy_format_check CHECK (format IN ('maven', 'npm', 'pypi', 'go'));
ALTER TABLE cleanup_policy DROP CONSTRAINT cleanup_policy_check;
ALTER TABLE cleanup_policy ADD CONSTRAINT cleanup_policy_check CHECK (last_downloaded_days IS NOT NULL OR published_days IS NOT NULL OR path_regex IS NOT NULL);
ALTER TABLE cleanup_policy DROP COLUMN release_type, DROP COLUMN retain, DROP COLUMN keep_regex;
