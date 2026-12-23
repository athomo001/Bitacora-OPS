-- Informe gerencial (team_report.go): agregados sobre las entradas y los
-- chequeos del turno de la gente de un área o departamento en un período.

-- name: ReportEntryMix :many
SELECT to_char(created_at AT TIME ZONE sqlc.arg(tz)::text, 'YYYY-MM') AS month, entry_type::text AS entry_type, count(*)::int AS n
FROM entries
WHERE user_id = ANY(sqlc.arg(user_ids)::uuid[]) AND created_at >= sqlc.arg(from_at) AND created_at < sqlc.arg(to_at)
GROUP BY 1, 2;

-- name: ReportEntryTopTags :many
-- Temas: se dejan fuera las etiquetas de rutina de turno y las que son solo números.
SELECT t::text AS tag, count(*)::int AS n
FROM entries, unnest(tags) AS t
WHERE user_id = ANY(sqlc.arg(user_ids)::uuid[]) AND created_at >= sqlc.arg(from_at) AND created_at < sqlc.arg(to_at)
  AND t !~ '^[0-9]+$' AND lower(t) NOT IN ('iniciodeturno', 'cierredeturno')
GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT 8;

-- name: ReportEntryLoad :many
SELECT extract(isodow FROM created_at AT TIME ZONE sqlc.arg(tz)::text)::int AS dow, extract(hour FROM created_at AT TIME ZONE sqlc.arg(tz)::text)::int AS hr, count(*)::int AS n
FROM entries
WHERE user_id = ANY(sqlc.arg(user_ids)::uuid[]) AND created_at >= sqlc.arg(from_at) AND created_at < sqlc.arg(to_at)
GROUP BY 1, 2;

-- name: ReportCheckHealth :many
SELECT to_char(check_date AT TIME ZONE sqlc.arg(tz)::text, 'YYYY-MM') AS month, count(*)::int AS checks, (count(*) FILTER (WHERE has_red_services))::int AS with_red
FROM shift_checks
WHERE user_id = ANY(sqlc.arg(user_ids)::uuid[]) AND check_date >= sqlc.arg(from_at) AND check_date < sqlc.arg(to_at)
GROUP BY 1;

-- name: ReportRedServices :many
SELECT s.service_title AS service, count(*)::int AS n
FROM shift_check_services s JOIN shift_checks c ON c.id = s.shift_check_id
WHERE s.status = 'rojo' AND c.user_id = ANY(sqlc.arg(user_ids)::uuid[]) AND c.check_date >= sqlc.arg(from_at) AND c.check_date < sqlc.arg(to_at)
GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT 5;

-- name: ReportUnassignedAuthors :many
-- Quienes registraron en el período sin pertenecer a ningún área (por ejemplo, administradores
-- que operaron o personas que ya salieron): el informe los suma cuando hay una sola área operativa.
SELECT u.id, COALESCE(NULLIF(u.full_name, ''), u.username)::text AS name, count(e.id)::int AS entries
FROM users u JOIN entries e ON e.user_id = u.id
WHERE e.created_at >= sqlc.arg(from_at) AND e.created_at < sqlc.arg(to_at)
  AND NOT EXISTS (SELECT 1 FROM user_permission_groups g WHERE g.user_id = u.id)
GROUP BY u.id, 2 ORDER BY 3 DESC;
