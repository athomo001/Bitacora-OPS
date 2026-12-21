-- Cuánto se guardan los datos (000070). Se borra de a 5.000 filas para no pasar
-- el tiempo máximo por consulta ni frenar a los demás.

-- name: GetRetention :one
SELECT audit_retention_years, entries_retention_years, tickets_retention_years FROM app_config WHERE id = true;

-- name: SetRetention :exec
UPDATE app_config SET audit_retention_years = sqlc.narg('audit'), entries_retention_years = sqlc.narg('entries'),
  tickets_retention_years = sqlc.narg('tickets'), updated_at = now() WHERE id = true;

-- name: PurgeOldAuditLog :execrows
DELETE FROM audit_log WHERE id IN (
  SELECT a.id FROM audit_log a WHERE a."timestamp" < now() - make_interval(years => sqlc.arg('years')::int) LIMIT 5000);

-- name: PurgeOldEntries :execrows
-- Salta las entradas citadas por un intento de escalamiento: ese registro es
-- inmutable y su trigger rechaza el SET NULL, lo que trababa el lote entero (E-41).
DELETE FROM entries WHERE id IN (
  SELECT e.id FROM entries e WHERE e.created_at < now() - make_interval(years => sqlc.arg('years')::int)
    AND NOT EXISTS (SELECT 1 FROM escalation_action_logs l WHERE l.entry_id = e.id) LIMIT 5000);

-- name: PurgeOldRunLogs :exec
-- Cómo salió cada corrida de GLPI y cada recordatorio de turno: a los 90 días
-- ya no sirven y crecen sin parar (E-49).
WITH a AS (DELETE FROM glpi_ticket_runs WHERE started_at < now() - interval '90 days'),
     b AS (DELETE FROM glpi_import_runs WHERE started_at < now() - interval '90 days')
DELETE FROM shift_reminder_sends WHERE sent_at < now() - interval '90 days';

-- name: PurgeOldTickets :execrows
-- Solo los terminados: uno abierto no se borra por viejo que sea.
DELETE FROM tickets WHERE id IN (
  SELECT t.id FROM tickets t WHERE t.status IN ('resolved', 'closed', 'cancelled')
    AND COALESCE(t.closed_at, t.resolved_at, t.updated_at) < now() - make_interval(years => sqlc.arg('years')::int) LIMIT 5000);

-- name: PurgeOldSystemEvents :execrows
-- Solo sirven para reponer lo que se perdió una pantalla al reconectarse.
DELETE FROM system_events WHERE id IN (
  SELECT s.id FROM system_events s WHERE s.created_at < now() - interval '7 days' LIMIT 5000);
