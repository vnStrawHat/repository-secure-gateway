-- +goose Up
CREATE TABLE repository (
    id            BIGSERIAL PRIMARY KEY,
    name          TEXT NOT NULL UNIQUE CHECK (name ~ '^[a-z0-9][a-z0-9._-]{0,63}$'),
    format        TEXT NOT NULL CHECK (format IN ('maven', 'npm', 'pypi', 'go', 'docker')),
    type          TEXT NOT NULL CHECK (type IN ('hosted', 'proxy', 'group')),
    blob_store_id BIGINT REFERENCES blob_store ON DELETE RESTRICT,
    status        TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'offline', 'moving', 'circuit_open')),
    config        JSONB NOT NULL DEFAULT '{}',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((type = 'group') = (blob_store_id IS NULL))  -- groups store nothing
);

CREATE TABLE group_member (
    group_id  BIGINT NOT NULL REFERENCES repository ON DELETE CASCADE,
    member_id BIGINT NOT NULL REFERENCES repository ON DELETE RESTRICT,
    position  INT NOT NULL,
    PRIMARY KEY (group_id, member_id),
    CHECK (group_id <> member_id)
);
CREATE INDEX group_member_member ON group_member (member_id);

-- +goose Down
DROP TABLE group_member, repository;
