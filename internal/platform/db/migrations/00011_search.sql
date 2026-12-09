-- +goose Up
-- pg_trgm is a trusted extension: the database owner may create it.
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE INDEX component_name_trgm ON component USING gin (lower(name) gin_trgm_ops);
CREATE INDEX asset_sha256 ON asset (sha256);
CREATE INDEX component_version ON component (version);

-- +goose Down
DROP INDEX component_version;
DROP INDEX asset_sha256;
DROP INDEX component_name_trgm;
