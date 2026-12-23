//go:build integration

package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Un cliente sin CSM a cargo muestra a la CSM que lo cubre por su alcance y
// le cuenta en «Mis cuentas»; con alcance en un área que no lo atiende, no.
func TestManagement_CSMPorAlcance(t *testing.T) {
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
	n := fmt.Sprintf("%d", time.Now().UnixNano())
	id := func(sql string, args ...any) uuid.UUID {
		t.Helper()
		var out uuid.UUID
		if err := tx.QueryRow(ctx, sql, args...).Scan(&out); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return out
	}
	area := id(`INSERT INTO areas (code, name, default_profile) VALUES ($1, 'Área '||$1, 'gestion') RETURNING id`, "cov"+n)
	ana := id(`INSERT INTO users (username, email, full_name, password_hash) VALUES ($1, $1 || '@test.local', 'Ana CSM', 'x') RETURNING id`, "ana"+n)
	g := id(`INSERT INTO permission_groups (code, name, profile, capabilities) VALUES ($1, $1, 'gestion', '{csm}') RETURNING id`, "csm"+n)
	id(`INSERT INTO permission_group_areas (permission_group_id, area_id) VALUES ($1, $2) RETURNING area_id`, g, area)
	id(`INSERT INTO user_permission_groups (user_id, permission_group_id) VALUES ($1, $2) RETURNING user_id`, ana, g)
	client := id(`INSERT INTO organizations (name, code) VALUES ('Cliente '||$1, 'cli'||$1) RETURNING id`, n)

	h := &ManagementHandler{Queries: q, Pool: tx, AuditLog: audit.NewLogger(&recordedAudit{}, slog.Default())}
	find := func() (mgmtClientDTO, bool) {
		t.Helper()
		r := httptest.NewRequest("GET", "/", nil).WithContext(middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: ana, Username: "ana", Role: "user"}))
		w := httptest.NewRecorder()
		h.Clients(w, r)
		var env struct{ Data []mgmtClientDTO }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &env) != nil {
			t.Fatalf("cartera: %d %s", w.Code, w.Body)
		}
		for _, c := range env.Data {
			if c.ID == client {
				return c, true
			}
		}
		return mgmtClientDTO{}, false
	}

	// Sin alcance no ve nada.
	if c, ok := find(); ok {
		t.Fatalf("sin alcance no ve al cliente: %+v", c)
	}

	// «Ve todo»: ve y cubre a todos.
	if _, err := tx.Exec(ctx, `INSERT INTO management_scopes (user_id) VALUES ($1)`, ana); err != nil {
		t.Fatal(err)
	}
	c, ok := find()
	if !ok || !c.CsmInherited || !c.Mine || !strings.Contains(c.CsmName, "Ana CSM") {
		t.Fatalf("con «ve todo» la cubre: %v %+v", ok, c)
	}

	// Con alcance en un área que no atiende al cliente: ni lo ve ni lo cubre.
	if _, err := tx.Exec(ctx, `DELETE FROM management_scopes WHERE user_id = $1`, ana); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO management_scopes (user_id, area_id) VALUES ($1, $2)`, ana, area); err != nil {
		t.Fatal(err)
	}
	if c, ok := find(); ok && (c.Mine || strings.Contains(c.CsmName, "Ana CSM")) {
		t.Fatalf("con otro alcance no la cubre: %+v", c)
	}
}
