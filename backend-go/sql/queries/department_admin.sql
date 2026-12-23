-- Fase 6 del aislamiento por departamento (spec/16 §3.7.2): el admin de
-- departamento y el pizarrón de cada departamento.

-- name: ListAdminScope :many
-- Los departamentos que alguien administra y sus áreas (code NULL: un
-- departamento todavía sin áreas).
SELECT da.department_id, a.code
FROM department_admins da LEFT JOIN areas a ON a.department_id = da.department_id
WHERE da.user_id = $1;

-- name: ListDepartmentAdmins :many
SELECT da.department_id, u.id AS user_id, COALESCE(NULLIF(u.full_name, ''), u.username)::text AS name
FROM department_admins da JOIN users u ON u.id = da.user_id AND u.active
ORDER BY 3;

-- name: ClearDepartmentAdmins :exec
DELETE FROM department_admins WHERE department_id = $1;

-- name: AddDepartmentAdmin :exec
INSERT INTO department_admins (department_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: ListUsersAreaCodes :many
-- Las áreas de cada persona de una vez (la lista de Usuarios del admin de
-- departamento); quien no tiene áreas no sale.
SELECT upg.user_id, array_agg(DISTINCT a.code ORDER BY a.code)::text[] AS codes
FROM user_permission_groups upg
JOIN permission_groups pg ON pg.id = upg.permission_group_id AND pg.active
JOIN permission_group_areas pa ON pa.permission_group_id = pg.id
JOIN areas a ON a.id = pa.area_id
GROUP BY upg.user_id;

-- name: GetUserNotesDepartment :one
-- El pizarrón que ve alguien: el departamento de una de sus áreas (SOC primero).
SELECT d.id, d.name
FROM user_permission_groups upg
JOIN permission_groups pg ON pg.id = upg.permission_group_id AND pg.active
JOIN permission_group_areas pa ON pa.permission_group_id = pg.id
JOIN areas a ON a.id = pa.area_id AND a.active
JOIN departments d ON d.id = a.department_id
WHERE upg.user_id = $1
ORDER BY (a.id = 'a0000000-0000-4000-8000-000000000001') DESC, d.sort_order, d.name
LIMIT 1;

-- name: GetDepartmentNotes :one
SELECT n.content, n.updated_at, u.username AS last_edited_by_username
FROM department_notes n LEFT JOIN users u ON u.id = n.last_edited_by
WHERE n.department_id = $1;

-- name: UpsertDepartmentNotes :one
INSERT INTO department_notes (department_id, content, last_edited_by, updated_at)
VALUES ($1, $2, $3, now())
ON CONFLICT (department_id) DO UPDATE SET content = EXCLUDED.content, last_edited_by = EXCLUDED.last_edited_by, updated_at = now()
RETURNING *;
