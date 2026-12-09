-- +goose Up
-- Shared content scopes (spec 037): named path patterns that repo privileges reference.
CREATE TABLE content_scope (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE CHECK (name ~ '^[a-z0-9][a-z0-9._-]{0,63}$'),
    description TEXT NOT NULL DEFAULT '',
    paths       TEXT[] NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE content_scope;
