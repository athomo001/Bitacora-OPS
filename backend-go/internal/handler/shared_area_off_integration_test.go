//go:build integration

package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"testing"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Comparten equipo con un área apagada (p. ej. NOC sin su módulo): guardar
// no falla (antes: "no se pudo guardar el departamento") y nadie entra a la
// apagada; al encenderla recibe la gente de su hermana, con su nivel.
func TestDepartments_CompartenConAreaApagada(t *testing.T) {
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
	q := db.New(tx)
	nonce := fmt.Sprintf("%d", time.Now().UnixNano())
	id := func(sql string, args ...any) uuid.UUID {
		var out uuid.UUID
		if err := tx.QueryRow(ctx, sql, args...).Scan(&out); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return out
	}
	on, off := "on_"+nonce, "off_"+nonce
	id(`INSERT INTO areas (code, name, default_profile) VALUES ($1, 'Encendida', 'operativo') RETURNING id`, on)
	id(`INSERT INTO areas (code, name, default_profile, active) VALUES ($1, 'Apagada', 'operativo', false) RETURNING id`, off)
	admin := id(`INSERT INTO users (username, email, full_name, password_hash, role) VALUES ($1, $1 || '@test.local', $1, 'x', 'admin') RETURNING id`, "adm"+nonce)
	ana := id(`INSERT INTO users (username, email, full_name, password_hash) VALUES ($1, $1 || '@test.local', $1, 'x') RETURNING id`, "ana"+nonce)
	levels, err := q.ListLevels(ctx)
	if err != nil || len(levels) < 2 {
		t.Fatalf("niveles: %v %v", levels, err)
	}
	sort.Slice(levels, func(i, j int) bool { return levels[i].Rank < levels[j].Rank })
	n2 := levels[1].ID.String()

	logger := audit.NewLogger(&recordedAudit{}, slog.Default())
	deps := &DepartmentsHandler{Queries: q, Pool: tx, AuditLog: logger}
	place := &PlacementHandler{Queries: q, Pool: tx, AuditLog: logger}
	areas := &AreasHandler{Queries: q, Pool: tx, AuditLog: logger}
	asAdmin := middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: admin, Role: "admin"})
	call := func(fn http.HandlerFunc, body any, path map[string]string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		_ = json.NewEncoder(&buf).Encode(body)
		r := httptest.NewRequest("PATCH", "/", &buf).WithContext(asAdmin)
		for k, v := range path {
			r.SetPathValue(k, v)
		}
		w := httptest.NewRecorder()
		fn(w, r)
		return w
	}
	inAreas := func() map[string]string {
		t.Helper()
		p, err := placementOf(ctx, q, ana)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, a := range p.Areas {
			out[a.Code] = a.LevelID
		}
		return out
	}
	if w := call(place.Put, placementDTO{Areas: []placementArea{{Code: on, LevelID: n2}}, Extras: []string{}}, map[string]string{"id": ana.String()}); w.Code != http.StatusOK {
		t.Fatalf("ubicar: %d %s", w.Code, w.Body)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/", bytes.NewBufferString(`{"name":"Dep `+nonce+`"}`)).WithContext(asAdmin)
	deps.Create(w, r)
	var created struct{ Data departmentDTO }
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil || w.Code != http.StatusCreated {
		t.Fatalf("crear: %d %s", w.Code, w.Body)
	}
	dep := map[string]string{"id": created.Data.ID.String()}
	if w := call(deps.Patch, map[string]any{"areas": []string{on, off}}, dep); w.Code != http.StatusOK {
		t.Fatalf("áreas: %d %s", w.Code, w.Body)
	}

	if w := call(deps.Patch, map[string]any{"shared": []string{on, off}}, dep); w.Code != http.StatusOK {
		t.Fatalf("compartir con un área apagada debe guardar: %d %s", w.Code, w.Body)
	}
	if got := inAreas(); len(got) != 1 || got[on] != n2 {
		t.Fatalf("nadie entra al área apagada: %v", got)
	}

	if w := call(areas.Patch, map[string]any{"active": true}, map[string]string{"code": off}); w.Code != http.StatusOK {
		t.Fatalf("encender: %d %s", w.Code, w.Body)
	}
	if got := inAreas(); got[on] != n2 || got[off] != n2 {
		t.Fatalf("al encenderla, ana entra con su nivel: %v", got)
	}
}
