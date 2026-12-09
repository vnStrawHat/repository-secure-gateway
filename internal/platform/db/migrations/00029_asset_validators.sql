-- +goose Up
-- The ETag and Last-Modified of the upstream answer a proxy asset was stored
-- from, sent back to ask whether it changed (spec 051). '' = none.
ALTER TABLE asset ADD COLUMN upstream_etag TEXT NOT NULL DEFAULT '',
  ADD COLUMN upstream_modified TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE asset DROP COLUMN upstream_etag, DROP COLUMN upstream_modified;
