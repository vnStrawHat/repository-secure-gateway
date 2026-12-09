-- +goose Up
-- Image scans (spec 030): the OS package inventory of an image manifest held
-- by a hosted or proxy Docker repository, keyed by the manifest digest.
CREATE TABLE image_scan (
    repo_id    BIGINT NOT NULL REFERENCES repository ON DELETE CASCADE,
    digest     TEXT NOT NULL, -- sha256 hex of the image manifest
    status     TEXT NOT NULL CHECK (status IN ('pending', 'scanned', 'unsupported', 'failed')),
    inventory  JSONB,
    error      TEXT NOT NULL DEFAULT '',
    scanned_at TIMESTAMPTZ,
    PRIMARY KEY (repo_id, digest)
);

-- The OS package an image finding comes from.
ALTER TABLE finding ADD COLUMN package TEXT;

-- Which checks a rule applies to: package downloads, image pulls, or both.
ALTER TABLE policy_rule ADD COLUMN scope TEXT NOT NULL DEFAULT 'packages' CHECK (scope IN ('packages', 'images', 'all'));

-- +goose Down
ALTER TABLE policy_rule DROP COLUMN scope;
ALTER TABLE finding DROP COLUMN package;
DROP TABLE image_scan;
