-- Usuarios bloqueados y eliminados (decisión del dueño, 2026-10-21): al
-- bloquear, la persona desaparece de guardias, escalamiento y pools, y antes
-- la app avisa lo que tiene a su nombre; eliminar borra de verdad solo a quien
-- no tiene historial (si no, queda bloqueado).

-- name: ListUserLinks :many
-- Lo que una persona tiene a su nombre y habría que reasignar al bloquearla.
SELECT x.kind::text AS kind, x.label::text AS label, x.detail::text AS detail FROM (
  SELECT 1 AS ord, 'guard' AS kind, t.name AS label,
    (SELECT count(*) FROM rotation_slots s WHERE s.team_member_id = m.id AND s.ends_at > now())::text AS detail
  FROM team_members m JOIN teams t ON t.id = m.team_id AND t.active
  WHERE m.user_id = $1 AND m.active AND t.kind = 'oncall'
  UNION ALL
  SELECT DISTINCT 2, 'escalation', COALESCE(NULLIF(st.title, ''), t.name), ''
  FROM team_members m JOIN teams t ON t.id = m.team_id AND t.active
  LEFT JOIN escalation_steps st ON st.team_id = t.id
  WHERE m.user_id = $1 AND m.active AND t.kind <> 'oncall'
  UNION ALL
  SELECT 3, 'pool', p.name, '' FROM escalation_pool_members pm JOIN escalation_pools p ON p.id = pm.pool_id AND p.active WHERE pm.user_id = $1
  UNION ALL
  SELECT 4, 'shift', w.name, '' FROM work_shift_members wm JOIN work_shifts w ON w.id = wm.work_shift_id AND w.active
  WHERE wm.user_id = $1 AND wm.active
  UNION ALL
  SELECT 5, 'client', o.name, '' FROM organizations o WHERE o.csm_user_id = $1 AND o.active
  UNION ALL
  SELECT 6, 'ticket', t.ticket_number || ' · ' || t.title, '' FROM tickets t
  WHERE t.assigned_user_id = $1 AND t.status NOT IN ('resolved', 'closed')
  UNION ALL
  SELECT 7, 'task', k.name, '' FROM agenda_tasks k WHERE k.assignee_user_id = $1 AND k.active
  UNION ALL
  SELECT 8, 'goal', g.name, '' FROM goals g WHERE (g.person_user_id = $1 OR g.owner_user_id = $1) AND g.completed_at IS NULL
  UNION ALL
  SELECT 9, 'asset', a.name, '' FROM asset_responsibles r JOIN assets a ON a.id = r.asset_id AND a.active WHERE r.user_id = $1
) x
ORDER BY x.ord, x.label;

-- name: ListBlockedTeamMembers :many
-- De estos integrantes, los que son un usuario bloqueado (no están de guardia).
SELECT m.id FROM team_members m JOIN users u ON u.id = m.user_id
WHERE NOT u.active AND m.id = ANY(sqlc.arg('ids')::uuid[]);

-- name: DeleteUserForever :execrows
-- Solo funciona si no tiene historial: entradas, tickets, Auditoría y el
-- resto lo referencian sin ON DELETE y la base lo rechaza.
DELETE FROM users WHERE id = $1;

-- name: DeleteBareTeamMemberships :exec
-- Al eliminar: las membresías en equipos sin turnos ni reemplazos no son
-- historial y se van con la persona (las que tienen turnos sí lo son).
DELETE FROM team_members m WHERE m.user_id = $1
  AND NOT EXISTS (SELECT 1 FROM rotation_slots s WHERE s.team_member_id = m.id)
  AND NOT EXISTS (SELECT 1 FROM rotation_overrides o WHERE o.original_team_member_id = m.id OR o.replacement_team_member_id = m.id);

-- name: AnonymizeUser :exec
-- Borra los datos personales de una cuenta desactivada y conserva lo que hizo
-- (decisión del dueño, 2026-12-16). Los textos escritos a mano no se tocan.
WITH u AS (
  UPDATE users SET username = sqlc.arg('alias')::text, email = sqlc.arg('alias')::text || '@anonimo.invalid', full_name = 'Persona eliminada',
    phone = NULL, birthday = NULL, avatar_url = NULL, cargo_label = NULL, password_hash = '', role = 'user',
    mfa_enabled = false, mfa_secret_encrypted = NULL, reset_password_token_hash = NULL, reset_password_expires_at = NULL,
    auth_source = 'local', ldap_dn = NULL, ldap_guid = NULL, ldap_department_id = NULL, ldap_pending = false,
    ldap_password_hash = NULL, ldap_password_verified_at = NULL, sessions_valid_from = now(), updated_at = now()
  WHERE id = sqlc.arg('id')::uuid
), channels AS (DELETE FROM contact_channels c WHERE c.user_id = sqlc.arg('id')::uuid
), feeds AS (DELETE FROM calendar_feeds f WHERE f.user_id = sqlc.arg('id')::uuid
), notes AS (DELETE FROM personal_notes n WHERE n.user_id = sqlc.arg('id')::uuid
), drafts AS (DELETE FROM entry_drafts d WHERE d.user_id = sqlc.arg('id')::uuid
), comments AS (UPDATE ticket_comments t SET author_name = 'Persona eliminada' WHERE t.user_id = sqlc.arg('id')::uuid
), clients AS (UPDATE client_notes k SET author_name = 'Persona eliminada' WHERE k.author_id = sqlc.arg('id')::uuid
), milestones AS (UPDATE goal_milestones m SET done_by_name = 'Persona eliminada' WHERE m.done_by = sqlc.arg('id')::uuid
), reports AS (UPDATE report_history h SET sent_by_username = sqlc.arg('alias')::text WHERE h.sent_by = sqlc.arg('id')::uuid
), by_them AS (UPDATE audit_log a SET actor_username = sqlc.arg('alias')::text,
    metadata = CASE WHEN a.metadata->>'username' = sqlc.arg('username')::text THEN jsonb_set(a.metadata, '{username}', to_jsonb(sqlc.arg('alias')::text)) ELSE a.metadata END
  WHERE a.actor_user_id = sqlc.arg('id')::uuid
)
UPDATE audit_log b SET metadata = jsonb_set(b.metadata, '{username}', to_jsonb(sqlc.arg('alias')::text))
WHERE b.actor_user_id IS DISTINCT FROM sqlc.arg('id')::uuid AND b.metadata->>'username' = sqlc.arg('username')::text;
