-- +goose Up
-- One gateway account per identity at a provider (LDAP DN, OIDC subject, SAML NameID).
CREATE UNIQUE INDEX users_provider_identity ON users (provider_id, external_id) WHERE external_id IS NOT NULL;

-- +goose Down
DROP INDEX users_provider_identity;
