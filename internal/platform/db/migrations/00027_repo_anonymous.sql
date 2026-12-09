-- +goose Up
-- Anonymous access is set per repository (spec 049): the global setting
-- and its built-in role go. Repositories start closed to anonymous callers.
-- The role stays, as an ordinary one, while a user, role or sign-in
-- provider still names it.
DELETE FROM setting WHERE key = 'anonymous';
DELETE FROM role WHERE name = 'anonymous' AND builtin
    AND NOT EXISTS (SELECT 1 FROM user_role ur WHERE ur.role_id = role.id)
    AND NOT EXISTS (SELECT 1 FROM role_child rc WHERE rc.child_id = role.id)
    AND NOT EXISTS (SELECT 1 FROM auth_group_mapping m WHERE m.role_id = role.id)
    AND NOT EXISTS (SELECT 1 FROM auth_provider p WHERE role.name = ANY(p.default_roles));
UPDATE role SET builtin = false, description = 'Browse and read every repository' WHERE name = 'anonymous';

-- +goose Down
INSERT INTO setting (key, value) VALUES ('anonymous', '{"enabled": false, "roles": []}') ON CONFLICT DO NOTHING;
