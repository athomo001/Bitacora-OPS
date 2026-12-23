//go:build integration

package handler

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// La jefatura de un departamento y una CSM ya están ubicadas: no salen en
// "Por ubicar". Y apagar el área NOC apaga su módulo (no aparece en la UI).
func TestLdapPending_JefaturaYAreaApagada(t *testing.T) {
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
	dep := id(`INSERT INTO departments (name) VALUES ($1) RETURNING id`, "Dep "+nonce)
	lead := id(`INSERT INTO permission_groups (code, name, capabilities, profile, department_id) VALUES ($1, 'Jefatura', '{area:lead}', 'resolutor', $2) RETURNING id`, "lead_"+nonce, dep)
	csm := id(`INSERT INTO permission_groups (code, name, capabilities, profile) VALUES ($1, 'CSM', '{csm}', 'gestion') RETURNING id`, "csm_"+nonce)
	person := func(name string) uuid.UUID {
		return id(`INSERT INTO users (username, email, full_name, password_hash, ldap_pending, ldap_department_id) VALUES ($1, $1 || '@test.local', $1, 'x', true, $2) RETURNING id`, name+nonce, dep)
	}
	jefe, kim, ana := person("jefe"), person("kim"), person("ana")
	id(`INSERT INTO user_permission_groups (user_id, permission_group_id) VALUES ($1, $2) RETURNING user_id`, jefe, lead)
	id(`INSERT INTO user_permission_groups (user_id, permission_group_id) VALUES ($1, $2) RETURNING user_id`, kim, csm)

	rows, err := q.ListLdapPending(ctx)
	if err != nil {
		t.Fatal(err)
	}
	has := func(u uuid.UUID) bool {
		return slices.ContainsFunc(rows, func(r db.ListLdapPendingRow) bool { return r.ID == u })
	}
	if has(jefe) || has(kim) || !has(ana) {
		t.Fatalf("por ubicar: jefe=%v csm=%v ana=%v", has(jefe), has(kim), has(ana))
	}

	if _, err := tx.Exec(ctx, `UPDATE app_config SET soc_module_enabled = true, noc_module_enabled = true`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE areas SET active = true WHERE code = 'noc'`); err != nil {
		t.Fatal(err)
	}
	areas := &AreasHandler{Queries: q, Pool: tx, AuditLog: audit.NewLogger(&recordedAudit{}, slog.Default())}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PATCH", "/", strings.NewReader(`{"active":false}`))
	r.SetPathValue("code", "noc")
	areas.Patch(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("apagar NOC: %d %s", w.Code, w.Body)
	}
	if f, err := repository.ModuleFlags(ctx, q); err != nil || f.NOC || !f.SOC {
		t.Fatalf("apagar el área NOC apaga solo su módulo: %+v %v", f, err)
	}
}
