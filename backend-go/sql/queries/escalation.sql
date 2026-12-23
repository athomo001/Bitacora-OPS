-- ===== Servicios (módulo SOC) =====

-- name: ListServices :many
SELECT s.*, o.name AS organization_name, o.active AS organization_active FROM services s JOIN organizations o ON o.id = s.organization_id
WHERE (sqlc.narg('organization_id')::uuid IS NULL OR s.organization_id = sqlc.narg('organization_id'))
  AND (sqlc.narg('active')::boolean IS NULL OR s.active = sqlc.narg('active'))
  -- Solo los clientes de los departamentos de quien mira (spec/16 §3.7.1); NULL = todos.
  AND (sqlc.narg('department_ids')::uuid[] IS NULL OR o.all_departments
    OR EXISTS (SELECT 1 FROM organization_departments od WHERE od.organization_id = o.id AND od.department_id = ANY(sqlc.narg('department_ids')::uuid[])))
ORDER BY o.name, s.name;

-- name: GetService :one
SELECT * FROM services WHERE id = $1;

-- name: CreateService :one
INSERT INTO services (organization_id, name, code) VALUES ($1, $2, $3) RETURNING *;

-- name: UpdateService :one
UPDATE services SET
  name = COALESCE(sqlc.narg('name'), name),
  code = COALESCE(sqlc.narg('code'), code),
  active = COALESCE(sqlc.narg('active'), active)
WHERE id = $1 RETURNING *;

-- name: DeleteUnusedService :execrows
-- Borra un servicio creado por error: solo si nada lo usa. Con historia se
-- desactiva, para no perder a qué servicio pertenecía cada registro.
DELETE FROM services s WHERE s.id = $1
  AND NOT EXISTS (SELECT 1 FROM entries x WHERE x.service_id = s.id)
  AND NOT EXISTS (SELECT 1 FROM tickets x WHERE x.service_id = s.id)
  AND NOT EXISTS (SELECT 1 FROM escalation_policies x WHERE x.service_id = s.id)
  AND NOT EXISTS (SELECT 1 FROM escalation_incidents x WHERE x.service_id = s.id)
  AND NOT EXISTS (SELECT 1 FROM maintenance_windows x WHERE x.service_id = s.id)
  AND NOT EXISTS (SELECT 1 FROM maintenance_window_series x WHERE x.service_id = s.id)
  AND NOT EXISTS (SELECT 1 FROM report_history x WHERE x.service_id = s.id);

-- ===== Políticas y pasos =====

-- name: ListPolicies :many
SELECT * FROM escalation_policies
WHERE (sqlc.narg('service_id')::uuid IS NULL OR service_id = sqlc.narg('service_id'))
  AND (sqlc.narg('asset_id')::uuid IS NULL OR asset_id = sqlc.narg('asset_id'))
  AND (sqlc.narg('territorial_unit_id')::uuid IS NULL OR territorial_unit_id = sqlc.narg('territorial_unit_id'))
ORDER BY id;

-- name: GetPolicy :one
SELECT * FROM escalation_policies WHERE id = $1;

-- name: CreatePolicy :one
INSERT INTO escalation_policies (service_id, asset_id, territorial_unit_id, area_id) VALUES ($1, $2, $3, sqlc.arg('area_id')) RETURNING *;

-- name: SetPolicyArea :one
-- El área dueña de la política (9e): esa área la ve y su jefatura la edita.
UPDATE escalation_policies SET area_id = sqlc.arg('area_id') WHERE id = sqlc.arg('id') RETURNING *;

-- name: ListPolicyAreas :many
-- Las áreas marcadas de cada política (000081): la ven además de su área dueña.
SELECT policy_id, area_id FROM escalation_policy_areas WHERE policy_id = ANY(sqlc.arg('policy_ids')::uuid[]);

-- name: SetPolicyAreas :exec
WITH del AS (
  DELETE FROM escalation_policy_areas
  WHERE policy_id = sqlc.arg('policy_id')::uuid AND NOT area_id = ANY(sqlc.arg('area_ids')::uuid[])
)
INSERT INTO escalation_policy_areas (policy_id, area_id)
SELECT sqlc.arg('policy_id')::uuid, unnest(sqlc.arg('area_ids')::uuid[])
ON CONFLICT DO NOTHING;

-- name: DeletePolicy :execrows
DELETE FROM escalation_policies WHERE id = $1;

-- name: ListPolicySteps :many
SELECT st.*, t.name AS team_name, t.kind AS team_kind FROM escalation_steps st JOIN teams t ON t.id = st.team_id
WHERE st.policy_id = ANY(sqlc.arg('policy_ids')::uuid[])
ORDER BY st.policy_id, st.step_order;

-- name: AddPolicyStep :one
INSERT INTO escalation_steps (policy_id, step_order, team_id, mode, wait_before_escalate_minutes, title)
VALUES ($1, $2, $3, $4, $5, sqlc.narg('title')) RETURNING *;

-- name: DeletePolicyStep :execrows
DELETE FROM escalation_steps WHERE policy_id = $1 AND step_order = $2;

-- ===== Resolución =====

-- name: FindPolicyByService :one
SELECT id FROM escalation_policies WHERE service_id = $1 AND active;

-- name: FindPolicyByAsset :one
SELECT id FROM escalation_policies WHERE asset_id = $1 AND active;

-- name: GetAssetForResolve :one
SELECT a.id, a.name, a.territorial_unit_id FROM assets a WHERE a.id = $1 AND a.active;

-- name: ListUnitAncestors :many
-- Camino desde la unidad hacia la raíz (ltree @>), de la más específica a la
-- menos: es el orden en que se busca política o cobertura (HU-1).
SELECT anc.id, anc.name, anc.code, anc.kind, nlevel(anc.path)::int AS depth
FROM territorial_units u
JOIN territorial_units anc ON anc.path @> u.path
WHERE u.id = $1 AND anc.active
ORDER BY nlevel(anc.path) DESC;

-- name: ListPoliciesForUnits :many
SELECT id, territorial_unit_id FROM escalation_policies
WHERE active AND territorial_unit_id = ANY(sqlc.arg('unit_ids')::uuid[]);

-- name: ListCoverageForUnits :many
SELECT tc.team_id, tc.territorial_unit_id, tc.priority
FROM team_coverage tc JOIN teams t ON t.id = tc.team_id
WHERE t.active AND tc.territorial_unit_id = ANY(sqlc.arg('unit_ids')::uuid[])
ORDER BY tc.priority;

-- name: ListTeamsForResolve :many
SELECT t.id, t.name, t.kind, t.audience, o.name AS organization_name, o.type AS organization_type
FROM teams t LEFT JOIN organizations o ON o.id = t.organization_id
WHERE t.id = ANY(sqlc.arg('team_ids')::uuid[]);

-- name: ListMembersForTeams :many
-- Miembros activos de los equipos a resolver, con lo que la tarjeta necesita
-- mostrar: nombre, especialidad (solo contactos), rol y prioridad.
SELECT m.id, m.team_id, m.user_id, m.contact_id, m.recipient_type, m.role_in_team, m.priority,
  COALESCE(c.name, u.username, '')::text AS name,
  c.specialty, c.position, co.name AS contact_organization_name
FROM team_members m
LEFT JOIN contacts c ON c.id = m.contact_id AND c.active
LEFT JOIN users u ON u.id = m.user_id AND u.active
LEFT JOIN organizations co ON co.id = c.organization_id
WHERE m.active AND m.team_id = ANY(sqlc.arg('team_ids')::uuid[])
  AND (m.user_id IS NULL OR u.id IS NOT NULL)
  AND (c.id IS NOT NULL OR u.id IS NOT NULL)
ORDER BY m.team_id, m.priority;

-- name: ListChannelsForUsers :many
SELECT * FROM contact_channels
WHERE active AND user_id = ANY(sqlc.arg('user_ids')::uuid[])
ORDER BY preferred DESC, channel_type, id;

-- ===== Intentos (inmutables, ver migración 000004) =====

-- name: InsertActionLog :one
INSERT INTO escalation_action_logs (entry_id, policy_id, step_order, contact_id, channel_type, result, notes, operator_id, incident_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, sqlc.narg('incident_id')) RETURNING *;

-- name: ListActionLogs :many
SELECT l.*, u.username AS operator_username, c.name AS contact_name
FROM escalation_action_logs l
JOIN users u ON u.id = l.operator_id
LEFT JOIN contacts c ON c.id = l.contact_id
WHERE (sqlc.narg('policy_id')::uuid IS NULL OR l.policy_id = sqlc.narg('policy_id'))
  AND (sqlc.narg('entry_id')::uuid IS NULL OR l.entry_id = sqlc.narg('entry_id'))
  AND (sqlc.narg('incident_id')::uuid IS NULL OR l.incident_id = sqlc.narg('incident_id'))
  AND (sqlc.narg('since')::timestamptz IS NULL OR l.created_at >= sqlc.narg('since'))
  -- 000081: de una política que vale para las áreas de quien mira y de un
  -- incidente de su departamento; NULL = sin restricción.
  AND (sqlc.narg('policy_areas')::uuid[] IS NULL OR l.policy_id IS NULL
    OR EXISTS (SELECT 1 FROM escalation_policies p WHERE p.id = l.policy_id AND p.area_id = ANY(sqlc.narg('policy_areas')::uuid[]))
    OR EXISTS (SELECT 1 FROM escalation_policy_areas pa WHERE pa.policy_id = l.policy_id AND pa.area_id = ANY(sqlc.narg('policy_areas')::uuid[])))
  AND (sqlc.narg('visible_areas')::uuid[] IS NULL OR l.incident_id IS NULL
    OR EXISTS (SELECT 1 FROM escalation_incidents i WHERE i.id = l.incident_id AND i.area_id = ANY(sqlc.narg('visible_areas')::uuid[])))
ORDER BY l.created_at DESC
LIMIT sqlc.arg('max_rows');

-- name: ListTriedContactsForStep :many
-- Quiénes ya se intentaron en este paso durante el incidente en curso (desde
-- "since"), para que el modo sequential llame al siguiente y no repita.
SELECT DISTINCT contact_id FROM escalation_action_logs
WHERE policy_id = $1 AND step_order = $2 AND contact_id IS NOT NULL AND created_at >= sqlc.arg('since')
  AND (sqlc.narg('incident_id')::uuid IS NULL OR incident_id = sqlc.narg('incident_id'));

-- ===== Ventanas de mantenimiento =====

-- name: ListMaintenanceWindows :many
SELECT * FROM maintenance_windows
WHERE (sqlc.narg('service_id')::uuid IS NULL OR service_id = sqlc.narg('service_id'))
  AND (sqlc.narg('asset_id')::uuid IS NULL OR asset_id = sqlc.narg('asset_id'))
  AND (sqlc.narg('territorial_unit_id')::uuid IS NULL OR territorial_unit_id = sqlc.narg('territorial_unit_id'))
  AND (sqlc.narg('organization_id')::uuid IS NULL OR organization_id = sqlc.narg('organization_id'))
  AND (sqlc.narg('area_id')::uuid IS NULL OR area_id = sqlc.narg('area_id'))
  AND (sqlc.narg('team_id')::uuid IS NULL OR team_id = sqlc.narg('team_id'))
  AND (sqlc.narg('only_current')::boolean IS NOT TRUE OR (active AND now() >= starts_at AND now() < ends_at))
ORDER BY starts_at DESC;

-- name: CreateMaintenanceWindow :one
INSERT INTO maintenance_windows (service_id, asset_id, territorial_unit_id, organization_id, area_id, team_id, agenda_task_id,
  title, notes, starts_at, ends_at, suppress_notifications, priority, created_by, notified_start)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $10 <= now()) RETURNING *;

-- name: DeactivateMaintenanceWindow :execrows
UPDATE maintenance_windows SET active = false WHERE id = $1 AND active;

-- name: ListWindowsForScope :many
-- Candidatas para notify: ventanas activas del servicio, del activo, o de
-- cualquier unidad del camino territorial (un mantenimiento sobre toda la
-- zona Calama también cubre a sus routers). Desde 000042 también las del
-- cliente (el del servicio o del activo), del área (la de la política o del
-- activo) y de los equipos que se avisan.
SELECT mw.* FROM maintenance_windows mw
WHERE mw.active AND mw.ends_at > now()
  AND (mw.service_id = sqlc.narg('service_id')
       OR mw.asset_id = sqlc.narg('asset_id')
       OR mw.territorial_unit_id = ANY(sqlc.arg('unit_ids')::uuid[])
       OR mw.organization_id = (SELECT sv.organization_id FROM services sv WHERE sv.id = sqlc.narg('service_id'))
       OR mw.organization_id = (SELECT ac.client_id FROM assets ac WHERE ac.id = sqlc.narg('asset_id'))
       OR mw.area_id = sqlc.narg('policy_area_id')
       OR mw.area_id = (SELECT aa.area_id FROM assets aa WHERE aa.id = sqlc.narg('asset_id'))
       OR mw.team_id = ANY(sqlc.arg('team_ids')::uuid[]));

-- ===== RACI por cliente (paridad con el legacy: Escalamiento → Matriz RACI) =====

-- name: ListRaciActivities :many
-- Actividades de un cliente (o de todos), con el nombre del cliente.
SELECT a.id, a.client_id, a.topic, a.activity, a.notes, o.name AS client_name, a.area_id
FROM raci_activities a JOIN organizations o ON o.id = a.client_id
WHERE a.active AND (sqlc.narg('client_id')::uuid IS NULL OR a.client_id = sqlc.narg('client_id'))
  -- 000081: las de los departamentos de quien mira; NULL = todas.
  AND (sqlc.narg('visible_areas')::uuid[] IS NULL OR a.area_id = ANY(sqlc.narg('visible_areas')::uuid[]))
ORDER BY o.name, a.topic, a.activity;

-- name: ListRaciLetters :many
-- Las letras R/A/C/I de varias actividades, con su equipo.
SELECT ra.activity_id, ra.role, t.id AS team_id, t.name AS team_name, t.kind AS team_kind
FROM raci_assignments ra JOIN teams t ON t.id = ra.team_id
WHERE ra.activity_id = ANY(sqlc.arg('activity_ids')::uuid[])
ORDER BY ra.activity_id, ra.role, t.name;

-- name: CreateRaciActivity :one
INSERT INTO raci_activities (client_id, topic, activity, notes, area_id) VALUES ($1, $2, $3, $4, sqlc.arg('area_id')) RETURNING id;

-- name: UpdateRaciActivity :execrows
UPDATE raci_activities SET client_id = $2, topic = $3, activity = $4, notes = $5, area_id = COALESCE(sqlc.narg('area_id'), area_id), updated_at = now()
WHERE id = $1 AND active;

-- name: DeleteRaciActivity :execrows
DELETE FROM raci_activities WHERE id = $1;

-- name: ClearRaciLetters :exec
DELETE FROM raci_assignments WHERE activity_id = $1;

-- name: AddRaciLetter :exec
INSERT INTO raci_assignments (activity_id, role, team_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING;

-- name: FindRaciTeamForContact :one
-- El equipo «raci» de una sola persona (lo crean el editor o el ETL): se
-- reutiliza para no repetir un equipo por cada actividad.
SELECT t.id, t.name FROM teams t
JOIN team_members m ON m.team_id = t.id AND m.active
WHERE t.kind = 'raci' AND t.active AND m.contact_id = $1
  AND (SELECT count(*) FROM team_members x WHERE x.team_id = t.id AND x.active) = 1
ORDER BY t.name
LIMIT 1;

-- ===== Rediseño de escalamiento (#17, canvas v26) =====

-- name: ListPoolMembersForTeams :many
-- Integrantes que son un pool (TI-Nexo…): se expanden a sus personas en el
-- orden del pool, con el rol y la prioridad del integrante del nivel.
SELECT m.id AS team_member_id, m.team_id, m.recipient_type, m.role_in_team, m.priority,
  p.id AS pool_id, p.name AS pool_name, po.name AS pool_organization_name,
  pm.id AS pool_member_id, pm.position AS pool_position, pm.contact_id, pm.user_id,
  COALESCE(c.name, u.username, '')::text AS name,
  c.specialty, c.position, co.name AS contact_organization_name
FROM team_members m
JOIN escalation_pools p ON p.id = m.pool_id AND p.active
JOIN escalation_pool_members pm ON pm.pool_id = p.id
LEFT JOIN organizations po ON po.id = p.organization_id
LEFT JOIN contacts c ON c.id = pm.contact_id AND c.active
LEFT JOIN users u ON u.id = pm.user_id AND u.active
LEFT JOIN organizations co ON co.id = c.organization_id
WHERE m.active AND m.team_id = ANY(sqlc.arg('team_ids')::uuid[])
  AND (c.id IS NOT NULL OR u.id IS NOT NULL)
ORDER BY m.team_id, m.priority, pm.position;

-- name: ListEscalationPools :many
SELECT p.*, o.name AS organization_name,
  (SELECT count(*) FROM escalation_pool_members pm WHERE pm.pool_id = p.id)::bigint AS members,
  (SELECT count(*) FROM team_members tm WHERE tm.pool_id = p.id AND tm.active)::bigint AS used_in
FROM escalation_pools p LEFT JOIN organizations o ON o.id = p.organization_id
-- 000081: los de los departamentos de quien mira; NULL = todos.
WHERE sqlc.narg('visible_areas')::uuid[] IS NULL OR p.area_id = ANY(sqlc.narg('visible_areas')::uuid[])
ORDER BY o.name NULLS FIRST, p.name;

-- name: GetEscalationPool :one
SELECT * FROM escalation_pools WHERE id = $1;

-- name: CreateEscalationPool :one
INSERT INTO escalation_pools (organization_id, name, area_id) VALUES (sqlc.narg('organization_id'), sqlc.arg('name'), sqlc.arg('area_id')) RETURNING *;

-- name: UpdateEscalationPool :one
UPDATE escalation_pools SET
  name = COALESCE(sqlc.narg('name'), name),
  active = COALESCE(sqlc.narg('active'), active),
  area_id = COALESCE(sqlc.narg('area_id'), area_id),
  organization_id = CASE WHEN sqlc.arg('set_organization')::boolean THEN sqlc.narg('organization_id')::uuid ELSE organization_id END
WHERE id = sqlc.arg('id') RETURNING *;

-- name: DeleteEscalationPool :execrows
DELETE FROM escalation_pools WHERE id = $1;

-- name: ListEscalationPoolMembers :many
SELECT pm.*, COALESCE(c.name, u.username, '')::text AS name, co.name AS organization_name
FROM escalation_pool_members pm
LEFT JOIN contacts c ON c.id = pm.contact_id
LEFT JOIN users u ON u.id = pm.user_id
LEFT JOIN organizations co ON co.id = c.organization_id
WHERE pm.pool_id = $1
ORDER BY pm.position;

-- name: ClearEscalationPoolMembers :exec
DELETE FROM escalation_pool_members WHERE pool_id = $1;

-- name: AddEscalationPoolMember :exec
INSERT INTO escalation_pool_members (pool_id, contact_id, user_id, position)
VALUES (sqlc.arg('pool_id'), sqlc.narg('contact_id'), sqlc.narg('user_id'), sqlc.arg('position'));

-- name: UpdatePolicyReminder :one
UPDATE escalation_policies SET reminder = sqlc.narg('reminder') WHERE id = sqlc.arg('id') RETURNING *;

-- name: CreateEscalationIncident :one
INSERT INTO escalation_incidents (service_id, asset_id, territorial_unit_id, title, glpi_ticket, ticket_id, opened_by, area_id)
VALUES (sqlc.narg('service_id'), sqlc.narg('asset_id'), sqlc.narg('territorial_unit_id'), sqlc.arg('title'), sqlc.narg('glpi_ticket'), sqlc.narg('ticket_id'), sqlc.arg('opened_by'), sqlc.arg('area_id'))
RETURNING *;

-- name: ListEscalationIncidents :many
-- Incidentes del servicio, activo o unidad: abiertos primero; los cerrados
-- de las últimas 48 horas también, para revisar lo reciente.
SELECT i.*, u.username AS opened_by_username, t.ticket_number
FROM escalation_incidents i
JOIN users u ON u.id = i.opened_by
LEFT JOIN tickets t ON t.id = i.ticket_id
WHERE (sqlc.narg('service_id')::uuid IS NULL OR i.service_id = sqlc.narg('service_id'))
  AND (sqlc.narg('asset_id')::uuid IS NULL OR i.asset_id = sqlc.narg('asset_id'))
  AND (sqlc.narg('territorial_unit_id')::uuid IS NULL OR i.territorial_unit_id = sqlc.narg('territorial_unit_id'))
  AND (i.closed_at IS NULL OR i.closed_at > now() - interval '48 hours')
  -- 000081: los del departamento de quien mira; NULL = todos.
  AND (sqlc.narg('visible_areas')::uuid[] IS NULL OR i.area_id = ANY(sqlc.narg('visible_areas')::uuid[]))
ORDER BY (i.closed_at IS NULL) DESC, i.opened_at DESC
LIMIT 50;

-- name: GetEscalationIncident :one
SELECT i.*, u.username AS opened_by_username, t.ticket_number
FROM escalation_incidents i
JOIN users u ON u.id = i.opened_by
LEFT JOIN tickets t ON t.id = i.ticket_id
WHERE i.id = $1;

-- name: CloseEscalationIncident :execrows
UPDATE escalation_incidents SET closed_at = now(), closed_by = $2 WHERE id = $1 AND closed_at IS NULL;

-- name: ReopenEscalationIncident :execrows
UPDATE escalation_incidents SET closed_at = NULL, closed_by = NULL WHERE id = $1 AND closed_at IS NOT NULL;

-- name: AddEscalationIncidentNote :one
INSERT INTO escalation_incident_notes (incident_id, user_id, note) VALUES ($1, $2, $3) RETURNING *;

-- name: ListEscalationIncidentNotes :many
SELECT n.*, u.username FROM escalation_incident_notes n JOIN users u ON u.id = n.user_id
WHERE n.incident_id = $1 ORDER BY n.created_at;

-- name: SetEscalationIncidentEntry :exec
UPDATE escalation_incidents SET entry_id = $2 WHERE id = $1;

-- ===== Llamados dentro de la política (000030) =====

-- name: ListStepMembers :many
-- Personas de los grupos de los pasos: usuario, contacto del Directorio o pool.
SELECT m.id, m.team_id, m.user_id, m.contact_id, m.pool_id, m.priority,
  COALESCE(NULLIF(u.full_name, ''), u.username, c.name, p.name, '')::text AS display_name,
  CASE WHEN m.user_id IS NOT NULL THEN 'user' WHEN m.contact_id IS NOT NULL THEN 'contact' ELSE 'pool' END::text AS member_kind,
  COALESCE((SELECT string_agg(DISTINCT ch.channel_type::text, ',') FROM contact_channels ch WHERE ch.contact_id = m.contact_id), '')::text AS channels
FROM team_members m
LEFT JOIN users u ON u.id = m.user_id
LEFT JOIN contacts c ON c.id = m.contact_id
LEFT JOIN escalation_pools p ON p.id = m.pool_id
WHERE m.team_id = ANY(sqlc.arg('team_ids')::uuid[]) AND m.active AND (m.user_id IS NULL OR u.active)
ORDER BY m.team_id, m.priority, display_name;

-- name: GetPolicyStep :one
SELECT st.*, t.kind AS team_kind FROM escalation_steps st JOIN teams t ON t.id = st.team_id
WHERE st.id = sqlc.arg('id') AND st.policy_id = sqlc.arg('policy_id');

-- name: NextPolicyStepOrder :one
SELECT COALESCE(max(step_order), 0)::int + 1 FROM escalation_steps WHERE policy_id = $1;

-- name: CreateStepTeam :one
-- Sin organización: el grupo es de la política, no de un cliente.
INSERT INTO teams (name, slug, kind, audience) VALUES (sqlc.arg('name'), sqlc.arg('slug'), 'step', 'client') RETURNING id;

-- name: ClearTeamMembers :exec
DELETE FROM team_members WHERE team_id = $1;

-- name: UpdatePolicyStep :one
UPDATE escalation_steps SET team_id = sqlc.arg('team_id'), mode = sqlc.arg('mode'),
  wait_before_escalate_minutes = sqlc.arg('wait_before_escalate_minutes'), title = sqlc.narg('title')
WHERE id = sqlc.arg('id') RETURNING *;

-- name: DeleteStepTeam :exec
-- Solo grupos de paso: un equipo real nunca se borra al quitar un llamado.
DELETE FROM teams WHERE id = $1 AND kind = 'step';

-- name: ShiftPolicySteps :exec
-- Renumerar en dos pasadas por la restricción única (policy_id, step_order).
UPDATE escalation_steps SET step_order = step_order + 100000 WHERE policy_id = $1;

-- name: RenumberPolicySteps :exec
-- Deja los pasos 1..n: en el orden de step_ids si se da, si no en el actual.
UPDATE escalation_steps s SET step_order = x.rn
FROM (
  SELECT e.id, row_number() OVER (ORDER BY COALESCE(array_position(sqlc.arg('step_ids')::uuid[], e.id), 0) = 0, array_position(sqlc.arg('step_ids')::uuid[], e.id), e.step_order)::int AS rn
  FROM escalation_steps e WHERE e.policy_id = sqlc.arg('policy_id')
) x
WHERE s.id = x.id;

-- name: ListWindowsAt :many
-- Carga masiva por CSV (10g): ventanas activas con ese título y horario, para
-- no duplicar la que ya se cargó.
SELECT * FROM maintenance_windows
WHERE active AND lower(title) = lower(sqlc.arg('title')) AND starts_at = sqlc.arg('starts_at') AND ends_at = sqlc.arg('ends_at');
