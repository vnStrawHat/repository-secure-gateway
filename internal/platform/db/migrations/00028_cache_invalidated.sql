-- +goose Up
-- Proxy metadata verified before this time is stale (spec 050).
ALTER TABLE repository ADD COLUMN cache_invalidated_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE repository DROP COLUMN cache_invalidated_at;
