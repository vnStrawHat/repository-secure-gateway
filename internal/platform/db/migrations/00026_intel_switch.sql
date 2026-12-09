-- +goose Up
-- Ecosystems an administrator switched off (spec 047): not synced,
-- imported or matched.
CREATE TABLE intel_ecosystem_disabled (
    ecosystem   TEXT PRIMARY KEY,
    disabled_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    disabled_by TEXT NOT NULL
);

-- +goose Down
DROP TABLE intel_ecosystem_disabled;
