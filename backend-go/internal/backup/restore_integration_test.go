//go:build integration

package backup

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/dbtest"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Copia completa → daños → restaurar (unir y reemplazar) → purgar → restaurar
// desde cero: los datos vuelven idénticos.
func TestRestaurarYPurgar(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	count := func(sql string) (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql).Scan(&n); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return n
	}
	s := &Service{Pool: pool, Queries: db.New(pool), LocalDir: t.TempDir()}
	// Filas ordenadas de cada tabla que se restaura.
	state := func() map[string][]string {
		t.Helper()
		out := map[string][]string{}
		rows, err := pool.Query(ctx, `SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE'`)
		if err != nil {
			t.Fatal(err)
		}
		names, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			if notRestored[name] {
				continue
			}
			rows, err := pool.Query(ctx, `SELECT row_to_json(t)::text FROM `+quote(name)+` t`)
			if err != nil {
				t.Fatal(err)
			}
			if out[name], err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
				t.Fatal(err)
			}
			slices.Sort(out[name])
		}
		return out
	}
	same := func(step string, want map[string][]string) {
		t.Helper()
		for name, rows := range state() {
			if !slices.Equal(rows, want[name]) {
				t.Errorf("%s: %s no quedó igual (%d filas, eran %d)", step, name, len(rows), len(want[name]))
			}
		}
	}

	exec(`INSERT INTO tickets (ticket_number, ticket_type, scope, client_id, status, impact, urgency, priority, title, description, created_by, area_id, requested_area_id)
		SELECT n, 'incident', 'general', (SELECT id FROM organizations LIMIT 1), 'new', 'low', 'low', 'p4_low', 'Título', 'con ''comillas'' y ñ', (SELECT id FROM users LIMIT 1), a.id, a.id
		FROM unnest('{R-1,R-2}'::text[]) n, (SELECT id FROM areas LIMIT 1) a`)
	exec(`INSERT INTO ticket_images (ticket_id, file_name, mime_type, size_bytes, file_data, hash_sha256) SELECT id, 'a.png', 'image/png', 3, '\x00ff10', 'h' FROM tickets WHERE ticket_number = 'R-1'`)
	exec(`INSERT INTO ticket_resolvers (ticket_id, user_id) SELECT id, created_by FROM tickets`)
	before := state()
	run, err := s.CreateFull(ctx, "una frase de prueba", "manual", "", pgtype.UUID{})
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(run.FilePath.String)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore(ctx, run, "otra frase", Replace, pgtype.UUID{}); err == nil {
		t.Fatal("una frase equivocada no restaura")
	}
	same("frase equivocada", before)

	// Unir: vuelve lo borrado y lo cambiado después se respeta.
	exec(`DELETE FROM tickets WHERE ticket_number = 'R-1'`)
	exec(`UPDATE tickets SET title = 'editado' WHERE ticket_number = 'R-2'`)
	res, err := s.Restore(ctx, run, "una frase de prueba", Merge, pgtype.UUID{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Inserted != 3 || res.Skipped != 0 { // el ticket, su imagen y su resolutor
		t.Errorf("unir: %+v", res)
	}
	if count(`SELECT count(*) FROM tickets WHERE (ticket_number, title) IN (('R-1', 'Título'), ('R-2', 'editado'))`) != 2 {
		t.Error("unir: no quedó lo borrado más lo editado")
	}

	// Reemplazar: todo como en la copia, con un respaldo previo del estado actual.
	exec(`INSERT INTO users (username, email, password_hash) VALUES ('sobra', 'sobra@test.local', 'x')`)
	if res, err = s.Restore(ctx, run, "una frase de prueba", Replace, pgtype.UUID{}); err != nil {
		t.Fatal(err)
	}
	same("reemplazar", before)
	if count(`SELECT count(*) FROM backup_runs WHERE id = '`+res.SafetyBackup+`' AND status = 'success'`) != 1 || count(`SELECT count(*) FROM backup_runs`) != 2 {
		t.Error("reemplazar: se perdió el historial de respaldos o la copia previa")
	}

	// Purgar: sin datos ni copias, con el catálogo.
	if _, err := s.Purge(ctx, "hash"); err != nil {
		t.Fatal(err)
	}
	if count(`SELECT (SELECT count(*) FROM users) + (SELECT count(*) FROM tickets) + (SELECT count(*) FROM audit_log) + (SELECT count(*) FROM backup_runs)`) != 0 {
		t.Error("purgar dejó datos")
	}
	if count(`SELECT count(*) FROM system_features`) != len(before["system_features"]) || count(`SELECT count(*) FROM backup_config`) != 1 || count(`SELECT count(*) FROM areas`) < 2 {
		t.Error("purgar dañó el catálogo")
	}
	if left, _ := os.ReadDir(s.LocalDir); len(left) != 0 {
		t.Errorf("purgar dejó %d copias en disco", len(left))
	}

	// Desastre: servidor vacío y solo el archivo de la copia.
	if err := os.WriteFile(run.FilePath.String, file, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore(ctx, run, "una frase de prueba", Replace, pgtype.UUID{}); err != nil {
		t.Fatal(err)
	}
	same("restaurar tras purgar", before)
}
