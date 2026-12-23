-- Entrar con la cuenta del dominio (spec/20, 000064).

-- name: GetLdapConfig :one
SELECT * FROM ldap_config WHERE id;

-- name: UpdateLdapConfig :exec
UPDATE ldap_config SET flavor = sqlc.arg('flavor'), url = sqlc.arg('url'), verify_tls = sqlc.arg('verify_tls'),
  ca_pem = sqlc.arg('ca_pem'), bind_dn = sqlc.arg('bind_dn'), bind_password_encrypted = sqlc.narg('bind_password_encrypted'),
  base_dn = sqlc.arg('base_dn'), group_base_dn = sqlc.arg('group_base_dn'), id_attr = sqlc.arg('id_attr'), user_filter = sqlc.arg('user_filter'), username_attr = sqlc.arg('username_attr'),
  name_attr = sqlc.arg('name_attr'), email_attr = sqlc.arg('email_attr'), group_dn = sqlc.arg('group_dn'),
  timeout_seconds = sqlc.arg('timeout_seconds'), password_help_url = sqlc.arg('password_help_url'), updated_at = now()
WHERE id;

-- name: RecordLdapTest :exec
UPDATE ldap_config SET last_test_at = now(), last_test_ok = sqlc.arg('ok'), last_test = sqlc.arg('result') WHERE id;

-- name: SetLdapOptions :exec
UPDATE ldap_config SET require_rule = sqlc.arg('require_rule'), sync_enabled = sqlc.arg('sync_enabled'), updated_at = now() WHERE id;

-- name: RecordLdapSync :exec
UPDATE ldap_config SET last_sync_at = now(), last_sync = sqlc.arg('result') WHERE id;

-- name: GetUserByLdapIdentity :one
-- Por su identidad fija; si la cuenta se vinculó antes de guardarla, por el DN.
SELECT * FROM users
WHERE ldap_guid = sqlc.narg('guid') OR lower(ldap_dn) = lower(sqlc.arg('dn'))
ORDER BY (ldap_guid IS NOT DISTINCT FROM sqlc.narg('guid')) DESC LIMIT 1;

-- name: RefreshLdapIdentity :exec
-- La movieron de carpeta en el directorio, o todavía no tenía su identidad.
UPDATE users SET ldap_dn = sqlc.arg('dn'), ldap_guid = COALESCE(sqlc.narg('guid'), ldap_guid), updated_at = now()
WHERE id = sqlc.arg('id') AND auth_source = 'ldap';

-- name: LinkUserToLdap :one
-- La cuenta queda del dominio: la contraseña local y su reseteo dejan de
-- servir. Áreas, rol y grupos no se tocan (spec/20 §2).
UPDATE users SET auth_source = 'ldap', ldap_dn = sqlc.arg('dn'), ldap_guid = sqlc.narg('guid'), must_change_password = false,
  reset_password_token_hash = NULL, reset_password_expires_at = NULL, updated_at = now()
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: SetUserAuthSource :one
-- auto o local (desde la ficha del usuario o al crear el admin del setup):
-- deja de estar vinculada al directorio.
UPDATE users SET auth_source = sqlc.arg('auth_source'), ldap_dn = NULL, ldap_guid = NULL,
  ldap_department_id = NULL, ldap_pending = false, ldap_password_hash = NULL, ldap_password_verified_at = NULL, updated_at = now()
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: SaveLdapPassword :exec
-- El directorio acaba de aceptar esta contraseña: sirve si después no responde.
UPDATE users SET ldap_password_hash = sqlc.arg('hash'), ldap_password_verified_at = now()
WHERE id = sqlc.arg('id') AND auth_source = 'ldap';

-- name: ForgetLdapPassword :exec
UPDATE users SET ldap_password_hash = NULL, ldap_password_verified_at = NULL WHERE id = $1;

-- name: CreateLdapUser :one
-- Primera vez que entra alguien del dominio sin cuenta: rol user, sin áreas.
-- password_hash es aleatorio (nadie lo conoce); entra con la del dominio.
INSERT INTO users (username, email, full_name, password_hash, role, must_change_password, auth_source, ldap_dn, ldap_guid)
VALUES (sqlc.arg('username'), sqlc.arg('email'), sqlc.narg('full_name'), sqlc.arg('password_hash'), 'user', false, 'ldap', sqlc.arg('dn'), sqlc.narg('guid'))
RETURNING *;

-- name: CountLocalAdmins :one
-- Administradores activos que entran sin depender del directorio.
SELECT count(*) FROM users WHERE role = 'admin' AND active AND auth_source IN ('local', 'both');

-- name: ListLdapRules :many
SELECT r.*, d.name AS department_name,
  COALESCE(a.code, '')::text AS area_code, COALESCE(a.name, '')::text AS area_name, COALESCE(a.active, false)::bool AS area_active,
  COALESCE(l.name, '')::text AS level_name
FROM ldap_rules r
JOIN departments d ON d.id = r.department_id
LEFT JOIN areas a ON a.id = r.area_id AND a.department_id = r.department_id
LEFT JOIN levels l ON l.id = r.level_id
ORDER BY d.sort_order, d.name, r.group_name, r.id;

-- name: CreateLdapRule :one
INSERT INTO ldap_rules (group_id, group_dn, group_name, department_id, area_id, level_id, members)
VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id;

-- name: DeleteLdapRule :one
DELETE FROM ldap_rules WHERE id = $1 RETURNING group_name, department_id;

-- name: ForgetLdapDepartment :exec
-- Ya ninguna regla da ese departamento: la gente conserva sus áreas.
UPDATE users SET ldap_department_id = NULL, ldap_pending = false
WHERE ldap_department_id = sqlc.arg('department_id')::uuid
  AND NOT EXISTS (SELECT 1 FROM ldap_rules r WHERE r.department_id = sqlc.arg('department_id')::uuid);

-- name: RefreshLdapRule :exec
UPDATE ldap_rules SET group_dn = $2, group_name = $3, members = $4 WHERE id = $1;

-- name: SetUserLdapDepartment :execrows
-- 0 filas: otro ingreso o la sincronización ya lo hizo (así no se avisa dos veces).
UPDATE users SET ldap_department_id = sqlc.narg('department_id'), ldap_pending = sqlc.arg('pending'), updated_at = now()
WHERE id = sqlc.arg('id') AND ldap_department_id IS DISTINCT FROM sqlc.narg('department_id');

-- name: ListLdapPending :many
SELECT u.id, u.username, COALESCE(NULLIF(u.full_name, ''), u.username)::text AS name, u.role, d.id AS department_id, d.name AS department_name
FROM users u JOIN departments d ON d.id = u.ldap_department_id
WHERE u.ldap_pending AND u.active
  -- Una jefatura (está en todas las áreas del departamento) o una CSM ya está ubicada.
  AND NOT EXISTS (
    SELECT 1 FROM user_permission_groups upg
    JOIN permission_groups pg ON pg.id = upg.permission_group_id AND pg.active
    WHERE upg.user_id = u.id AND (pg.department_id IS NOT NULL OR 'csm' = ANY(pg.capabilities))
  )
ORDER BY d.sort_order, d.name, 3;

-- name: ClaimLdapPending :execrows
UPDATE users SET ldap_pending = false, updated_at = now()
WHERE id = sqlc.arg('id') AND ldap_pending AND ldap_department_id = sqlc.arg('department_id')::uuid;

-- name: ListLdapAccounts :many
SELECT * FROM users WHERE auth_source = 'ldap' AND active ORDER BY username;

-- name: ForgetLdapGuids :exec
-- Cambió el atributo de identidad: se vuelve a guardar en el próximo ingreso.
UPDATE users SET ldap_guid = NULL WHERE ldap_guid IS NOT NULL;

-- name: SetUserSuperAdmin :exec
-- Super admin: administrador que ve el directorio y entra con las dos contraseñas.
UPDATE users SET is_super_admin = sqlc.arg('is_super_admin'), updated_at = now() WHERE id = sqlc.arg('id');

-- name: CountSuperAdmins :one
SELECT count(*) FROM users WHERE is_super_admin AND active;
