-- +goose Up
CREATE TABLE users (
    id            BIGSERIAL PRIMARY KEY,
    username      TEXT NOT NULL UNIQUE CHECK (username = lower(username) AND username <> ''),
    source        TEXT NOT NULL DEFAULT 'local' CHECK (source IN ('local', 'ldap', 'oidc', 'saml')),
    password_hash TEXT,
    email         TEXT NOT NULL DEFAULT '',
    status        TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_login_at TIMESTAMPTZ
);

CREATE TABLE user_token (
    id           BIGSERIAL PRIMARY KEY,
    user_id      BIGINT NOT NULL REFERENCES users ON DELETE CASCADE,
    name         TEXT NOT NULL,
    token_hash   BYTEA NOT NULL UNIQUE,         -- sha256 of the full token
    hint         TEXT NOT NULL,                 -- last 4 characters, for display
    scopes       JSONB NOT NULL DEFAULT '{}',
    expires_at   TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ,
    UNIQUE (user_id, name)
);

CREATE TABLE session (
    id_hash      BYTEA PRIMARY KEY,             -- sha256 of the cookie value
    user_id      BIGINT NOT NULL REFERENCES users ON DELETE CASCADE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at   TIMESTAMPTZ NOT NULL
);
CREATE INDEX session_expires ON session (expires_at);

CREATE TABLE privilege (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE,
    type        TEXT NOT NULL CHECK (type IN ('repo', 'repo-admin', 'system', 'wildcard')),
    attrs       JSONB NOT NULL DEFAULT '{}',
    description TEXT NOT NULL DEFAULT '',
    builtin     BOOL NOT NULL DEFAULT false
);

CREATE TABLE role (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    builtin     BOOL NOT NULL DEFAULT false
);

CREATE TABLE role_child (
    role_id  BIGINT NOT NULL REFERENCES role ON DELETE CASCADE,
    child_id BIGINT NOT NULL REFERENCES role ON DELETE CASCADE,
    PRIMARY KEY (role_id, child_id),
    CHECK (role_id <> child_id)
);

CREATE TABLE role_privilege (
    role_id      BIGINT NOT NULL REFERENCES role ON DELETE CASCADE,
    privilege_id BIGINT NOT NULL REFERENCES privilege ON DELETE CASCADE,
    PRIMARY KEY (role_id, privilege_id)
);

CREATE TABLE user_role (
    user_id BIGINT NOT NULL REFERENCES users ON DELETE CASCADE,
    role_id BIGINT NOT NULL REFERENCES role ON DELETE CASCADE,
    PRIMARY KEY (user_id, role_id)
);

-- Built-in privileges and roles. "admin" can do everything; "anonymous" is
-- what unauthenticated users get when anonymous access is enabled.
INSERT INTO privilege (name, type, attrs, description, builtin) VALUES
    ('all', 'wildcard', '{"pattern": "*"}', 'Everything', true),
    ('repo-all-read', 'repo', '{"repo": "*", "format": "*", "actions": ["browse", "read"]}', 'Browse and read every repository', true);
INSERT INTO role (name, description, builtin) VALUES
    ('admin', 'Full access', true),
    ('anonymous', 'Granted to unauthenticated users when anonymous access is enabled', true);
INSERT INTO role_privilege
    SELECT r.id, p.id FROM role r, privilege p
    WHERE (r.name, p.name) IN (('admin', 'all'), ('anonymous', 'repo-all-read'));
INSERT INTO setting (key, value) VALUES ('anonymous', '{"enabled": false, "roles": ["anonymous"]}');

-- +goose Down
DELETE FROM setting WHERE key = 'anonymous';
DROP TABLE user_role, role_privilege, role_child, role, privilege, session, user_token, users;
