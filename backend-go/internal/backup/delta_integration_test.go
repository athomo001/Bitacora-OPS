//go:build integration

// Delta y restauración contra la base real, dentro de una transacción que se deshace.
//
//	BITACORA_TEST_DSN="postgres://…" go test -tags=integration ./internal/backup/ -run TestMergeDelta
package backup

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
)

// De contingencia al principal: lo editado allá gana si es más nuevo, dos
// tickets con el mismo número no se mezclan y lo huérfano se cuenta.
func TestMergeDelta(t *testing.T) {
	dsn := os.Getenv("BITACORA_TEST_DSN")
	if dsn == "" {
		t.Skip("BITACORA_TEST_DSN no definido")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // se deshace siempre
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	text := func(sql string, args ...any) (out string) {
		t.Helper()
		if err := tx.QueryRow(ctx, sql, args...).Scan(&out); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return out
	}
	ticket := func(number string) string {
		t.Helper()
		return text(`INSERT INTO tickets (ticket_number, ticket_type, scope, client_id, status, impact, urgency, priority, title, description, created_by, area_id, requested_area_id, updated_at)
			SELECT $1, 'incident', 'general', o.id, 'new', 'low', 'low', 'p4_low', 'T', 'D', u.id, a.id, a.id, now() - interval '1 day'
			FROM (SELECT id FROM organizations LIMIT 1) o, (SELECT id FROM users LIMIT 1) u, (SELECT id FROM areas LIMIT 1) a RETURNING id::text`, number)
	}
	dump := func(sql, id string) json.RawMessage {
		t.Helper()
		return json.RawMessage(text(`SELECT json_agg(row_to_json(x))::text FROM (`+sql+`) x`, id))
	}
	shared, other, old := ticket("DELTA-1"), ticket("DELTA-2"), ticket("DELTA-3")
	exec(`INSERT INTO ticket_comments (ticket_id, author_name, content) VALUES ($1, 'b', 'comentario de contingencia')`, other)
	exec(`INSERT INTO ticket_images (ticket_id, file_name, mime_type, size_bytes, file_data, hash_sha256) VALUES ($1, 'a.png', 'image/png', 3, '\x00ff10', 'h')`, other)
	exec(`INSERT INTO ticket_resolvers (ticket_id, user_id) SELECT $1, id FROM users LIMIT 1`, other)

	// Lo que trae el servidor de contingencia.
	exec(`UPDATE tickets SET title = 'de contingencia', updated_at = now() + interval '1 hour' WHERE id = $1`, shared)
	exec(`UPDATE tickets SET title = 'viejo', updated_at = now() - interval '2 days' WHERE id = $1`, old)
	tables := map[string]json.RawMessage{
		"tickets":          dump(`SELECT * FROM tickets WHERE ticket_number LIKE 'DELTA-%' AND $1 <> ''`, "x"),
		"ticket_comments":  dump(`SELECT * FROM ticket_comments WHERE ticket_id = $1::uuid`, other),
		"ticket_images":    dump(`SELECT * FROM ticket_images WHERE ticket_id = $1::uuid`, other),
		"ticket_resolvers": dump(`SELECT * FROM ticket_resolvers WHERE ticket_id = $1::uuid`, other),
		"entries": json.RawMessage(`[{"id":"11111111-2222-4333-8444-555555555555","user_id":"99999999-2222-4333-8444-555555555555",
			"entry_type":"operativa","scope":"general","content":"de alguien que acá no existe","tags":[],"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}]`),
	}
	// Y lo que tiene el principal: DELTA-2 es otro ticket.
	exec(`DELETE FROM tickets WHERE id = $1`, other)
	local := ticket("DELTA-2")
	exec(`UPDATE tickets SET title = 'local', updated_at = now() WHERE id IN ($1, $2)`, shared, old)

	order := []string{"tickets", "entries", "ticket_comments", "ticket_resolvers", "ticket_images"}
	delta := func() *Reader {
		t.Helper()
		r, err := Envelope{Kind: "delta", Tables: tables}.reader()
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	res, err := MergeDelta(ctx, tx, order, delta())
	if err != nil {
		t.Fatal(err)
	}
	if want := (DeltaResult{Inserted: 4, Updated: 1, Skipped: 1, Renumbered: 1}); res != want {
		t.Fatalf("resultado %+v, quería %+v", res, want)
	}
	if got := text(`SELECT title FROM tickets WHERE id = $1`, shared); got != "de contingencia" {
		t.Errorf("el cambio más nuevo no entró: %q", got)
	}
	if got := text(`SELECT title FROM tickets WHERE id = $1`, old); got != "local" {
		t.Errorf("un cambio viejo pisó al nuevo: %q", got)
	}
	if got := text(`SELECT ticket_number FROM tickets WHERE id = $1`, other); got != "DELTA-2-C" {
		t.Errorf("número repetido: %q", got)
	}
	if got := text(`SELECT count(*)::text FROM ticket_comments WHERE ticket_id = $1`, local); got != "0" {
		t.Errorf("el comentario de un ticket quedó en otro")
	}
	if got := text(`SELECT count(*)::text FROM ticket_images i JOIN ticket_resolvers r USING (ticket_id) WHERE ticket_id = $1 AND file_data = '\x00ff10'`, other); got != "1" {
		t.Errorf("la imagen o el resolutor no llegaron con su ticket")
	}
	// Importarlo otra vez no cambia nada.
	if res, err = MergeDelta(ctx, tx, order, delta()); err != nil || res.Inserted != 0 || res.Updated != 0 {
		t.Errorf("repetir el delta: %+v, %v", res, err)
	}
}
