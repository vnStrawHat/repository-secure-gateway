-- +goose Up
CREATE TABLE auth_provider (
    id            BIGSERIAL PRIMARY KEY,
    name          TEXT NOT NULL UNIQUE CHECK (name ~ '^[a-z0-9][a-z0-9._-]{0,63}$'),
    type          TEXT NOT NULL CHECK (type IN ('ldap', 'oidc', 'saml')),
    enabled       BOOL NOT NULL DEFAULT true,
    position      INT NOT NULL DEFAULT 0,
    config        JSONB NOT NULL DEFAULT '{}', -- secrets sealed
    default_roles TEXT[] NOT NULL DEFAULT '{}',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE auth_group_mapping (
    provider_id BIGINT NOT NULL REFERENCES auth_provider ON DELETE CASCADE,
    group_name  TEXT NOT NULL,
    role_id     BIGINT NOT NULL REFERENCES role ON DELETE CASCADE,
    PRIMARY KEY (provider_id, group_name, role_id)
);

ALTER TABLE users ADD COLUMN provider_id BIGINT REFERENCES auth_provider ON DELETE RESTRICT;
ALTER TABLE users ADD COLUMN external_id TEXT;
-- Roles granted by a provider's mapping; replaced on every external sign-in and recheck.
ALTER TABLE user_role ADD COLUMN managed BOOL NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE user_role DROP COLUMN managed;
ALTER TABLE users DROP COLUMN external_id;
ALTER TABLE users DROP COLUMN provider_id;
DROP TABLE auth_group_mapping, auth_provider;
