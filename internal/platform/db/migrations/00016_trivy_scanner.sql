-- +goose Up
-- Spec 031: images are scanned with the Trivy CLI. The distribution data of
-- spec 030 and its scans (another result format) are dropped; pulls and
-- re-evaluation queue new scans.
DELETE FROM advisory_affected WHERE ecosystem IN ('Debian', 'Alpine');
DELETE FROM advisory WHERE ecosystem IN ('Debian', 'Alpine');
DELETE FROM intel_snapshot WHERE ecosystem IN ('Debian', 'Alpine');
DELETE FROM finding WHERE package IS NOT NULL;
DELETE FROM image_scan;
ALTER TABLE image_scan DROP COLUMN inventory;
ALTER TABLE image_scan ADD COLUMN result JSONB;
ALTER TABLE image_scan DROP CONSTRAINT image_scan_status_check;
ALTER TABLE image_scan ADD CONSTRAINT image_scan_status_check CHECK (status IN ('pending', 'scanned', 'no-data', 'unsupported', 'failed'));
-- First database download a few minutes after the first start, then daily.
INSERT INTO task (type, name, schedule, config, next_run_at)
VALUES ('scanner-db-sync', 'scanner-db-sync', '0 3 * * *', '{}', now() + interval '5 minutes') ON CONFLICT (name) DO NOTHING;

-- +goose Down
DELETE FROM task WHERE name = 'scanner-db-sync';
DELETE FROM image_scan;
ALTER TABLE image_scan DROP CONSTRAINT image_scan_status_check;
ALTER TABLE image_scan ADD CONSTRAINT image_scan_status_check CHECK (status IN ('pending', 'scanned', 'unsupported', 'failed'));
ALTER TABLE image_scan DROP COLUMN result;
ALTER TABLE image_scan ADD COLUMN inventory JSONB;
