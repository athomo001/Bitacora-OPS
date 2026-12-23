-- Fase 9 del roadmap (spec/02-alcance-y-roadmap.md): bitácora — registro
-- operativo central. HU-7: búsqueda de texto completo con
-- websearch_to_tsquery, NUNCA to_tsquery directo (rompe con '&'/'!' sueltos),
-- contra el índice funcional idx_entries_fulltext ya creado en la Fase 2
-- (to_tsvector('spanish', content)) — la expresión del WHERE debe calzar
-- exactamente con la del índice para poder usarlo.

-- name: CreateEntry :one
INSERT INTO entries (user_id, entry_type, scope, content, tags, service_id, asset_id, image_url, image_hash, image_size_bytes)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING *;

-- name: UpdateEntryTicket :one
UPDATE entries SET ticket_id = $2, updated_at = now() WHERE id = $1 RETURNING *;

-- name: GetServiceOrganizationID :one
SELECT organization_id FROM services WHERE id = $1;

-- name: GetEntry :one
SELECT e.*, u.username AS author_username, COALESCE(fu.username, '')::text AS follow_up_closed_by_name
FROM entries e JOIN users u ON u.id = e.user_id
LEFT JOIN users fu ON fu.id = e.follow_up_closed_by
WHERE e.id = $1;

-- name: ListEntries :many
-- Conteo y último seguimiento solo para la página ya cortada (antes: para todas las filas saltadas, 0,6 s en la página 2000 de 200 mil).
-- Texto: dos búsquedas con índice unidas con UNION; un OR con EXISTS obligaba a recorrer todas las entradas (2,5 s con 200 mil).
-- Filtros (todos opcionales): ámbito, tipo, etiqueta, fechas, texto (también
-- en los seguimientos), autor, cliente y «En seguimiento». El cliente sale del
-- servicio o del activo de la entrada, o de la etiqueta cliente:X que dejó el
-- ETL cuando el cliente tenía varios servicios. Con «En seguimiento», primero
-- lo que tuvo un seguimiento más reciente.
-- allowed_scopes: los ámbitos que ve quien llama (NULL = todos; spec/16 §3.2).
SELECT p.*, u.username AS author_username,
  (SELECT count(*) FROM entry_comments c WHERE c.entry_id = p.id)::int AS follow_up_count,
  (SELECT max(c.created_at) FROM entry_comments c WHERE c.entry_id = p.id)::timestamptz AS last_follow_up_at
FROM (
  SELECT e.* FROM entries e
WHERE (sqlc.narg('scope')::entry_scope IS NULL OR e.scope = sqlc.narg('scope'))
  AND (sqlc.narg('allowed_scopes')::text[] IS NULL OR e.scope::text = ANY(sqlc.narg('allowed_scopes')::text[]))
  AND (sqlc.narg('entry_type')::entry_type IS NULL OR e.entry_type = sqlc.narg('entry_type'))
  AND (sqlc.narg('tag')::text IS NULL OR sqlc.narg('tag') = ANY(e.tags))
  AND (sqlc.narg('from_date')::timestamptz IS NULL OR e.created_at >= sqlc.narg('from_date'))
  AND (sqlc.narg('to_date')::timestamptz IS NULL OR e.created_at < sqlc.narg('to_date'))
  AND (sqlc.narg('q')::text IS NULL OR e.id IN (
         SELECT x.id FROM entries x WHERE to_tsvector('spanish', x.content) @@ websearch_to_tsquery('spanish', sqlc.narg('q'))
         UNION SELECT fc.entry_id FROM entry_comments fc WHERE to_tsvector('spanish', fc.comment) @@ websearch_to_tsquery('spanish', sqlc.narg('q'))))
  AND (sqlc.narg('follow_up_open')::boolean IS NULL OR e.follow_up_open = sqlc.narg('follow_up_open'))
  AND (sqlc.narg('author_id')::uuid IS NULL OR e.user_id = sqlc.narg('author_id'))
  AND (sqlc.narg('client_id')::uuid IS NULL
       OR EXISTS (SELECT 1 FROM services s WHERE s.id = e.service_id AND s.organization_id = sqlc.narg('client_id'))
       OR EXISTS (SELECT 1 FROM assets a WHERE a.id = e.asset_id AND a.client_id = sqlc.narg('client_id'))
       OR EXISTS (SELECT 1 FROM organizations o, unnest(e.tags) t WHERE o.id = sqlc.narg('client_id') AND lower(t) = lower('cliente:' || o.name)))
ORDER BY CASE WHEN sqlc.narg('follow_up_open')::boolean THEN COALESCE((SELECT max(c.created_at) FROM entry_comments c WHERE c.entry_id = e.id), e.created_at) END DESC NULLS LAST,
  e.created_at DESC
LIMIT sqlc.arg('page_size') OFFSET sqlc.arg('page_offset')
) p JOIN users u ON u.id = p.user_id
ORDER BY CASE WHEN sqlc.narg('follow_up_open')::boolean THEN COALESCE((SELECT max(c.created_at) FROM entry_comments c WHERE c.entry_id = p.id), p.created_at) END DESC NULLS LAST,
  p.created_at DESC;

-- name: CountEntries :one
SELECT count(*) FROM entries e
WHERE (sqlc.narg('scope')::entry_scope IS NULL OR e.scope = sqlc.narg('scope'))
  AND (sqlc.narg('allowed_scopes')::text[] IS NULL OR e.scope::text = ANY(sqlc.narg('allowed_scopes')::text[]))
  AND (sqlc.narg('entry_type')::entry_type IS NULL OR e.entry_type = sqlc.narg('entry_type'))
  AND (sqlc.narg('tag')::text IS NULL OR sqlc.narg('tag') = ANY(e.tags))
  AND (sqlc.narg('from_date')::timestamptz IS NULL OR e.created_at >= sqlc.narg('from_date'))
  AND (sqlc.narg('to_date')::timestamptz IS NULL OR e.created_at < sqlc.narg('to_date'))
  AND (sqlc.narg('q')::text IS NULL OR e.id IN (
         SELECT x.id FROM entries x WHERE to_tsvector('spanish', x.content) @@ websearch_to_tsquery('spanish', sqlc.narg('q'))
         UNION SELECT fc.entry_id FROM entry_comments fc WHERE to_tsvector('spanish', fc.comment) @@ websearch_to_tsquery('spanish', sqlc.narg('q'))))
  AND (sqlc.narg('follow_up_open')::boolean IS NULL OR e.follow_up_open = sqlc.narg('follow_up_open'))
  AND (sqlc.narg('author_id')::uuid IS NULL OR e.user_id = sqlc.narg('author_id'))
  AND (sqlc.narg('client_id')::uuid IS NULL
       OR EXISTS (SELECT 1 FROM services s WHERE s.id = e.service_id AND s.organization_id = sqlc.narg('client_id'))
       OR EXISTS (SELECT 1 FROM assets a WHERE a.id = e.asset_id AND a.client_id = sqlc.narg('client_id'))
       OR EXISTS (SELECT 1 FROM organizations o, unnest(e.tags) t WHERE o.id = sqlc.narg('client_id') AND lower(t) = lower('cliente:' || o.name)));

-- name: ListEntriesForExport :many
-- GET /api/entries/export — mismos filtros que ListEntries, sin paginar.
SELECT e.*, u.username AS author_username
FROM entries e JOIN users u ON u.id = e.user_id
WHERE (sqlc.narg('scope')::entry_scope IS NULL OR e.scope = sqlc.narg('scope'))
  AND (sqlc.narg('allowed_scopes')::text[] IS NULL OR e.scope::text = ANY(sqlc.narg('allowed_scopes')::text[]))
  AND (sqlc.narg('entry_type')::entry_type IS NULL OR e.entry_type = sqlc.narg('entry_type'))
  AND (sqlc.narg('tag')::text IS NULL OR sqlc.narg('tag') = ANY(e.tags))
  AND (sqlc.narg('from_date')::timestamptz IS NULL OR e.created_at >= sqlc.narg('from_date'))
  AND (sqlc.narg('to_date')::timestamptz IS NULL OR e.created_at < sqlc.narg('to_date'))
  AND (sqlc.narg('q')::text IS NULL OR e.id IN (
         SELECT x.id FROM entries x WHERE to_tsvector('spanish', x.content) @@ websearch_to_tsquery('spanish', sqlc.narg('q'))
         UNION SELECT fc.entry_id FROM entry_comments fc WHERE to_tsvector('spanish', fc.comment) @@ websearch_to_tsquery('spanish', sqlc.narg('q'))))
  AND (sqlc.narg('follow_up_open')::boolean IS NULL OR e.follow_up_open = sqlc.narg('follow_up_open'))
  AND (sqlc.narg('author_id')::uuid IS NULL OR e.user_id = sqlc.narg('author_id'))
  AND (sqlc.narg('client_id')::uuid IS NULL
       OR EXISTS (SELECT 1 FROM services s WHERE s.id = e.service_id AND s.organization_id = sqlc.narg('client_id'))
       OR EXISTS (SELECT 1 FROM assets a WHERE a.id = e.asset_id AND a.client_id = sqlc.narg('client_id'))
       OR EXISTS (SELECT 1 FROM organizations o, unnest(e.tags) t WHERE o.id = sqlc.narg('client_id') AND lower(t) = lower('cliente:' || o.name)))
ORDER BY e.created_at DESC;

-- name: PatchEntry :one
-- Edita una entrada en una sola sentencia: con la fila bloqueada comprueba el
-- tope de ediciones (sin tope si unlimited), guarda lo que decía antes en
-- entry_edits y aplica el cambio. Sin filas = tope alcanzado.
WITH target AS (
  SELECT e.id, e.content FROM entries e WHERE e.id = $1 FOR UPDATE
), allowed AS (
  SELECT t.id, t.content FROM target t
  WHERE sqlc.arg('unlimited')::boolean
     OR (SELECT count(*) FROM entry_edits ed WHERE ed.entry_id = t.id) < sqlc.arg('max_edits')::int
), history AS (
  INSERT INTO entry_edits (entry_id, editor_id, by_super_admin, content_before, created_at)
  SELECT a.id, sqlc.arg('editor_id')::uuid, sqlc.arg('by_super_admin')::boolean, a.content, clock_timestamp() FROM allowed a
)
UPDATE entries SET
  scope = COALESCE(sqlc.narg('scope'), scope),
  content = COALESCE(sqlc.narg('content'), content),
  tags = COALESCE(sqlc.narg('tags')::text[], tags),
  service_id = CASE WHEN sqlc.arg('set_service')::boolean THEN sqlc.narg('service_id')::uuid ELSE service_id END,
  asset_id = CASE WHEN sqlc.arg('set_asset')::boolean THEN sqlc.narg('asset_id')::uuid ELSE asset_id END,
  updated_at = now()
WHERE id IN (SELECT id FROM allowed)
RETURNING *;

-- name: DeleteStaleEntryAttachments :exec
-- Imágenes subidas que nunca llegaron a una entrada. Se respetan las que
-- nombra un borrador o una entrada que no alcanzó a reclamarla.
DELETE FROM entry_attachments a
WHERE a.entry_id IS NULL AND a.created_at < now() - interval '1 day'
  AND NOT EXISTS (SELECT 1 FROM entries e WHERE e.image_url = '/api/attachments/' || a.id::text)
  AND NOT EXISTS (SELECT 1 FROM entry_drafts d WHERE d.content::text LIKE '%' || a.id::text || '%');

-- name: DeleteEntry :one
-- Borrado real (no soft-delete, HU-7g) — RETURNING para el snapshot de auditoría.
DELETE FROM entries WHERE id = $1 RETURNING *;

-- name: BulkPatchEntries :many
-- PATCH /api/entries/bulk (admin, HU-7g) — reclasificación masiva. Devuelve lo
-- que había antes, para la auditoría.
UPDATE entries e SET
  scope = COALESCE(sqlc.narg('scope'), e.scope),
  tags = COALESCE(sqlc.narg('tags')::text[], e.tags),
  updated_at = now()
FROM (SELECT o.id, o.scope, o.tags FROM entries o WHERE o.id = ANY(sqlc.arg('ids')::uuid[]) FOR UPDATE) old
WHERE e.id = old.id
RETURNING old.id, old.scope, old.tags;

-- name: ListEntryAuthors :many
-- Quienes escribieron en la Bitácora (filtro por autor).
SELECT u.id, COALESCE(NULLIF(u.full_name, ''), u.username)::text AS name, u.username
FROM users u
WHERE EXISTS (SELECT 1 FROM entries e WHERE e.user_id = u.id)
ORDER BY 2;

-- name: SetEntryGlpiTicket :one
-- Ticket de GLPI de una entrada (NULL lo quita).
UPDATE entries SET glpi_ticket_id = sqlc.narg('glpi_ticket_id'),
  glpi_linked_at = CASE WHEN sqlc.narg('glpi_ticket_id')::text IS NULL THEN NULL ELSE now() END, updated_at = now()
WHERE id = sqlc.arg('id') RETURNING id;

-- name: SetEntryFollowUp :one
-- Cerrar el seguimiento (con nota opcional) o ponerlo de nuevo en seguimiento.
UPDATE entries SET
  follow_up_open = sqlc.arg('open'),
  follow_up_closed_at = CASE WHEN sqlc.arg('open')::boolean THEN NULL ELSE now() END,
  follow_up_closed_by = CASE WHEN sqlc.arg('open')::boolean THEN NULL ELSE sqlc.narg('closed_by')::uuid END,
  follow_up_close_note = CASE WHEN sqlc.arg('open')::boolean THEN NULL ELSE sqlc.narg('note')::text END
WHERE id = sqlc.arg('id')
RETURNING id, follow_up_open, follow_up_closed_at;

-- name: ImportEntry :exec
-- Carga masiva por CSV (10g): entradas históricas con su fecha y autor reales.
INSERT INTO entries (user_id, entry_type, scope, content, tags, service_id, created_at, updated_at)
VALUES (sqlc.arg('user_id'), sqlc.arg('entry_type'), sqlc.arg('scope'), sqlc.arg('content'), sqlc.arg('tags'),
  sqlc.narg('service_id'), sqlc.arg('created_at'), sqlc.arg('created_at'));

-- name: EntryImported :one
-- La misma entrada (autor, minuto y texto) ya está: volver a subir el archivo no la duplica.
SELECT EXISTS (
  SELECT 1 FROM entries
  WHERE user_id = sqlc.arg('user_id') AND date_trunc('minute', created_at) = date_trunc('minute', sqlc.arg('created_at')::timestamptz)
    AND content = sqlc.arg('content')
)::boolean;

-- name: ListEntryEdits :many
SELECT ed.id, ed.by_super_admin, ed.content_before, ed.created_at, u.username AS editor_username
FROM entry_edits ed JOIN users u ON u.id = ed.editor_id
WHERE ed.entry_id = $1 ORDER BY ed.created_at ASC;
