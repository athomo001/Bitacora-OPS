//go:build integration

// Acciones masivas del directorio (mover, cambiar ámbito, borrar) contra Postgres, dentro de una
// transacción que se deshace.
package handler

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
)

func TestDirectoryBulk(t *testing.T) {
	dsn := os.Getenv("BITACORA_TEST_DSN")
	if dsn == "" {
		t.Skip("BITACORA_TEST_DSN no definido")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // la transacción se deshace siempre
	n := fmt.Sprintf("bk%d", time.Now().UnixNano())
	id := func(sql string, args ...any) string {
		var out string
		if err := tx.QueryRow(ctx, sql, args...).Scan(&out); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return out
	}
	orgA := id(`INSERT INTO organizations (name, code) VALUES ('A '||$1, 'a'||$1) RETURNING id`, n)
	orgB := id(`INSERT INTO organizations (name, code) VALUES ('B '||$1, 'b'||$1) RETURNING id`, n)
	c1 := id(`INSERT INTO contacts (organization_id, name, scope) VALUES ($1, 'Uno '||$2, 'external') RETURNING id`, orgA, n)
	c2 := id(`INSERT INTO contacts (organization_id, name, scope) VALUES ($1, 'Dos '||$2, 'external') RETURNING id`, orgA, n)
	sync := id(`INSERT INTO contacts (organization_id, name, scope, source) VALUES ($1, 'Sync '||$2, 'internal', 'user_sync') RETURNING id`, orgA, n)

	h := &DirectoryHandler{Queries: db.New(tx), AuditLog: audit.NewLogger(&recordedAudit{}, slog.Default())}
	call := func(fn func(w *httptest.ResponseRecorder, body string), body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		fn(w, body)
		return w
	}
	post := func(handle func(http.ResponseWriter, *http.Request)) func(*httptest.ResponseRecorder, string) {
		return func(w *httptest.ResponseRecorder, body string) {
			handle(w, httptest.NewRequest("POST", "/", bytes.NewBufferString(body)).WithContext(ctx))
		}
	}

	// Mover dos contactos y uno sincronizado: el sincronizado se salta.
	w := call(post(h.BulkUpdate), fmt.Sprintf(`{"ids":["%s","%s","%s"],"organizationId":"%s"}`, c1, c2, sync, orgB))
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"changed":2`)) || !bytes.Contains(w.Body.Bytes(), []byte(`"skipped":1`)) {
		t.Fatalf("mover: %d %s", w.Code, w.Body)
	}
	if got := id(`SELECT organization_id::text FROM contacts WHERE id = $1`, c1); got != orgB {
		t.Fatalf("c1 sigue en %s", got)
	}
	if got := id(`SELECT organization_id::text FROM contacts WHERE id = $1`, sync); got != orgA {
		t.Fatalf("el sincronizado no debía moverse: %s", got)
	}
	// Cambiar el ámbito; un valor inválido se rechaza.
	if w := call(post(h.BulkUpdate), fmt.Sprintf(`{"ids":["%s"],"scope":"internal"}`, c1)); w.Code != 200 {
		t.Fatalf("ámbito: %d %s", w.Code, w.Body)
	}
	if w := call(post(h.BulkUpdate), fmt.Sprintf(`{"ids":["%s"],"scope":"otro"}`, c1)); w.Code != 400 {
		t.Fatalf("ámbito inválido: %d", w.Code)
	}
	if w := call(post(h.BulkUpdate), fmt.Sprintf(`{"ids":["%s"]}`, c1)); w.Code != 400 {
		t.Fatalf("sin cambios debía ser 400: %d", w.Code)
	}
	// Borrar: los dos manuales sí, el sincronizado no.
	w = call(post(h.BulkDelete), fmt.Sprintf(`{"ids":["%s","%s","%s"]}`, c1, c2, sync))
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"changed":2`)) {
		t.Fatalf("borrar: %d %s", w.Code, w.Body)
	}
	if got := id(`SELECT active::text FROM contacts WHERE id = $1`, sync); got != "true" {
		t.Fatalf("el sincronizado no debía borrarse")
	}
	if w := call(post(h.BulkDelete), `{"ids":[]}`); w.Code != 400 {
		t.Fatalf("lista vacía: %d", w.Code)
	}
}
