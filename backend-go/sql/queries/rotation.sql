-- Fase 8 del roadmap (spec/02-alcance-y-roadmap.md): motor de rotación
-- unificado (rotation_cycles/rotation_slots/rotation_overrides) y work_shifts.
-- GET /api/rotation-slots, POST /api/rotation-slots y PATCH
-- /api/rotation-slots/:id no estaban en el contrato original (faltaba forma
-- de armar/pausar el rol semanal, ver 04-contratos-api.md) — agregados acá,
-- mismo patrón de gap real que las Fases 5-7.

-- name: ListRotationCyclesByTeam :many
SELECT * FROM rotation_cycles
WHERE (sqlc.narg('team_id')::uuid IS NULL OR team_id = sqlc.narg('team_id'))
ORDER BY team_id;

-- name: CreateRotationCycle :one
INSERT INTO rotation_cycles (team_id, start_day_of_week, start_time_utc, duration_days, timezone)
VALUES ($1, $2, $3, $4, $5) RETURNING *;

-- name: ListRotationSlotsByCycle :many
SELECT s.*, COALESCE(NULLIF(u.full_name, ''), u.username, c.name, '')::text AS display_name
FROM rotation_slots s
JOIN team_members m ON m.id = s.team_member_id
LEFT JOIN users u ON u.id = m.user_id
LEFT JOIN contacts c ON c.id = m.contact_id
WHERE s.cycle_id = $1
ORDER BY s.week_start_date DESC;

-- name: ListCurrentRotationSlots :many
-- Los slots que cubren `now` con su hora exacta (000029; independiente de
-- is_paused: el handler decide qué hacer con eso vía internal/rotation.Resolve).
-- Puede haber más de uno: en el legacy un rol (N2, OL) tenía a veces 2-3
-- personas a la vez, y todas están de guardia.
SELECT s.*, COALESCE(NULLIF(u.full_name, ''), u.username, c.name, '')::text AS display_name
FROM rotation_slots s
JOIN team_members m ON m.id = s.team_member_id
LEFT JOIN users u ON u.id = m.user_id
LEFT JOIN contacts c ON c.id = m.contact_id
WHERE s.cycle_id = $1
  AND s.starts_at <= sqlc.arg('now')::timestamptz
  AND s.ends_at > sqlc.arg('now')::timestamptz
ORDER BY s.starts_at DESC, display_name;

-- name: CreateRotationSlot :one
-- Ruta antigua por fechas: la guardia va del inicio del primer día al final
-- del último (la línea de tiempo usa CreateGuardSlot, con hora exacta).
INSERT INTO rotation_slots (cycle_id, team_member_id, week_start_date, week_end_date, starts_at, ends_at)
SELECT c.id, sqlc.arg('team_member_id'), sqlc.arg('week_start_date')::date, sqlc.arg('week_end_date')::date,
  sqlc.arg('week_start_date')::date::timestamp AT TIME ZONE c.timezone,
  (sqlc.arg('week_end_date')::date + 1)::timestamp AT TIME ZONE c.timezone
FROM rotation_cycles c WHERE c.id = sqlc.arg('cycle_id')
RETURNING *;

-- name: PatchRotationSlotPause :one
-- HU-5: pausar sin borrar la fila (conserva el historial del rol).
UPDATE rotation_slots SET is_paused = $2, paused_reason = $3 WHERE id = $1 RETURNING *;

-- name: ListActiveOverridesForCycle :many
SELECT * FROM rotation_overrides
WHERE cycle_id = $1
  AND start_date <= sqlc.arg('now')::timestamptz
  AND end_date > sqlc.arg('now')::timestamptz
ORDER BY start_date DESC;

-- name: CreateRotationOverride :one
INSERT INTO rotation_overrides (cycle_id, original_team_member_id, replacement_team_member_id, start_date, end_date, reason, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING *;

-- name: GetRotationOverride :one
SELECT * FROM rotation_overrides WHERE id = $1;

-- name: UpdateRotationOverride :one
-- El reemplazante tiene que ser de la misma guardia (como al crearlo).
UPDATE rotation_overrides o SET replacement_team_member_id = sqlc.arg('replacement_team_member_id')::uuid,
  start_date = sqlc.arg('start_date')::timestamptz, end_date = sqlc.arg('end_date')::timestamptz, reason = sqlc.arg('reason')::text
WHERE o.id = sqlc.arg('id')::uuid
  AND EXISTS (SELECT 1 FROM team_members m JOIN rotation_cycles c ON c.team_id = m.team_id
              WHERE m.id = sqlc.arg('replacement_team_member_id')::uuid AND c.id = o.cycle_id)
RETURNING *;

-- name: DeleteRotationOverride :execrows
DELETE FROM rotation_overrides WHERE id = $1;

-- name: GetTeamMemberDisplay :one
SELECT m.id, m.team_id, m.user_id, m.contact_id, COALESCE(NULLIF(u.full_name, ''), u.username, c.name, '')::text AS display_name
FROM team_members m
LEFT JOIN users u ON u.id = m.user_id
LEFT JOIN contacts c ON c.id = m.contact_id
WHERE m.id = $1;

-- name: ListWorkShifts :many
SELECT * FROM work_shifts
WHERE (sqlc.narg('active')::boolean IS NULL OR active = sqlc.narg('active'))
ORDER BY sort_order, start_time, name;

-- name: CreateWorkShift :one
-- Un turno nuevo queda al final del orden.
INSERT INTO work_shifts (
  rotation_cycle_id, name, start_time, end_time, timezone, shift_type,
  checklist_template_start_id, checklist_template_end_id, email_recipients, sort_order, area_id
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, (SELECT COALESCE(max(sort_order), 0) + 1 FROM work_shifts), sqlc.arg('area_id')) RETURNING *;

-- name: ReorderWorkShifts :execrows
-- El orden es la posición en la lista (legacy PUT /api/work-shifts/reorder).
UPDATE work_shifts w SET sort_order = o.n::int
FROM unnest(sqlc.arg('ids')::uuid[]) WITH ORDINALITY AS o(id, n)
WHERE w.id = o.id;

-- name: UpdateWorkShift :one
-- Administración → Turnos: editar nombre, horario, zona, destinatarios del
-- reporte de cierre y activo. Lo que no se manda queda como estaba.
UPDATE work_shifts SET
  name = COALESCE(sqlc.narg('name'), name),
  start_time = COALESCE(sqlc.narg('start_time')::time, start_time),
  end_time = COALESCE(sqlc.narg('end_time')::time, end_time),
  timezone = COALESCE(sqlc.narg('timezone'), timezone),
  email_recipients = COALESCE(sqlc.narg('email_recipients')::text[], email_recipients),
  active = COALESCE(sqlc.narg('active'), active),
  area_id = COALESCE(sqlc.narg('area_id'), area_id),
  email_include_checklist = COALESCE(sqlc.narg('email_include_checklist'), email_include_checklist),
  email_include_entries = COALESCE(sqlc.narg('email_include_entries'), email_include_entries),
  email_subject_template = COALESCE(sqlc.narg('email_subject_template'), email_subject_template)
WHERE id = sqlc.arg('id')
RETURNING *;
