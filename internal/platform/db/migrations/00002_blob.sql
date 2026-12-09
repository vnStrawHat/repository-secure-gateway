-- +goose Up
CREATE TABLE blob_store (
    id         BIGSERIAL PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE,
    type       TEXT NOT NULL CHECK (type IN ('file', 's3')),
    config     JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Assets reference (store_id, sha256) with ON DELETE RESTRICT: that foreign
-- key is what keeps GC from deleting a referenced blob (spec 007).
CREATE TABLE blob (
    store_id     BIGINT NOT NULL REFERENCES blob_store,
    sha256       TEXT NOT NULL,
    size         BIGINT NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_touched TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (store_id, sha256)
);
CREATE INDEX blob_last_touched ON blob (last_touched);

-- +goose Down
DROP TABLE blob;
DROP TABLE blob_store;
