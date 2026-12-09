-- +goose Up
-- Job cancel (spec 034): a cancelled status, and the request a worker polls for.
ALTER TABLE job DROP CONSTRAINT job_status_check;
ALTER TABLE job ADD CONSTRAINT job_status_check CHECK (status IN ('queued', 'running', 'succeeded', 'failed', 'cancelled'));
ALTER TABLE job ADD COLUMN cancel_requested_at TIMESTAMPTZ;

-- +goose Down
UPDATE job SET status = 'failed' WHERE status = 'cancelled';
ALTER TABLE job DROP COLUMN cancel_requested_at;
ALTER TABLE job DROP CONSTRAINT job_status_check;
ALTER TABLE job ADD CONSTRAINT job_status_check CHECK (status IN ('queued', 'running', 'succeeded', 'failed'));
