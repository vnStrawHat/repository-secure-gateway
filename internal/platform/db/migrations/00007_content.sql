-- +goose Up
CREATE TABLE component (
    id         BIGSERIAL PRIMARY KEY,
    repo_id    BIGINT NOT NULL REFERENCES repository ON DELETE CASCADE,
    namespace  TEXT NOT NULL DEFAULT '',
    name       TEXT NOT NULL,
    version    TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (repo_id, namespace, name, version)
);

CREATE TABLE asset (
    id              BIGSERIAL PRIMARY KEY,
    repo_id         BIGINT NOT NULL REFERENCES repository ON DELETE CASCADE,
    path            TEXT NOT NULL,
    component_id    BIGINT REFERENCES component ON DELETE CASCADE,
    kind            TEXT NOT NULL CHECK (kind IN ('metadata', 'artifact')),
    store_id        BIGINT NOT NULL,
    sha256          TEXT NOT NULL,
    size            BIGINT NOT NULL,
    content_type    TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_verified   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_downloaded TIMESTAMPTZ,
    UNIQUE (repo_id, path),
    FOREIGN KEY (store_id, sha256) REFERENCES blob ON DELETE RESTRICT
);
CREATE INDEX asset_component ON asset (component_id);
CREATE INDEX asset_blob ON asset (store_id, sha256); -- GC's foreign-key check

-- No foreign keys: download history outlives the content it describes.
CREATE TABLE download_log (
    ts           TIMESTAMPTZ NOT NULL DEFAULT now(),
    repo_id      BIGINT NOT NULL,
    component_id BIGINT,
    asset_id     BIGINT NOT NULL,
    user_id      BIGINT,
    client_ip    TEXT NOT NULL DEFAULT ''
) PARTITION BY RANGE (ts);
CREATE INDEX download_log_component ON download_log (component_id, ts DESC);
CREATE INDEX download_log_repo ON download_log (repo_id, ts DESC);

-- +goose Down
DROP TABLE download_log, asset, component;
