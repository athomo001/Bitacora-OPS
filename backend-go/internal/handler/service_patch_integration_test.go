//go:build integration

package handler

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Un servicio se corrige (nombre, código) y se desactiva sin borrarse; un
// código repetido en la misma organización se rechaza. Los de un cliente
// desactivado dejan de listarse.
func TestServices_Editar(t *testing.T) {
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
	var org uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO organizations (name, code) VALUES ($1, $1) RETURNING id`, "org"+nonce).Scan(&org); err != nil {
		t.Fatal(err)
	}
	a, err := q.CreateService(ctx, db.CreateServiceParams{OrganizationID: org, Name: "Ciber Vigilancia", Code: "a_" + nonce})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateService(ctx, db.CreateServiceParams{OrganizationID: org, Name: "Otro", Code: "b_" + nonce}); err != nil {
		t.Fatal(err)
	}
	h := &EscalationHandler{Queries: q, AuditLog: audit.NewLogger(&recordedAudit{}, slog.Default())}
	patch := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("PATCH", "/", strings.NewReader(body))
		r.SetPathValue("id", a.ID.String())
		w := httptest.NewRecorder()
		h.PatchService(w, r)
		return w
	}

	if w := patch(`{"name":"CiberVigilancia","code":"c_` + nonce + `"}`); w.Code != http.StatusOK {
		t.Fatalf("editar: %d %s", w.Code, w.Body)
	}
	if w := patch(`{"active":false}`); w.Code != http.StatusOK {
		t.Fatalf("desactivar: %d %s", w.Code, w.Body)
	}
	s, err := q.GetService(ctx, a.ID)
	if err != nil || s.Name != "CiberVigilancia" || s.Code != "c_"+nonce || s.Active {
		t.Fatalf("quedó %+v %v", s, err)
	}
	// Cliente desactivado en Organizaciones: sus servicios no se ofrecen.
	listed := func() bool {
		w := httptest.NewRecorder()
		h.ListServices(w, httptest.NewRequest("GET", "/", nil))
		return strings.Contains(w.Body.String(), "b_"+nonce)
	}
	if !listed() {
		t.Fatal("el servicio activo de un cliente activo debe listarse")
	}
	if _, err := tx.Exec(ctx, `UPDATE organizations SET active = false WHERE id = $1`, org); err != nil {
		t.Fatal(err)
	}
	if listed() {
		t.Fatal("un cliente desactivado no debe ofrecer sus servicios")
	}

	if w := patch(`{"code":"b_` + nonce + `"}`); w.Code != http.StatusConflict {
		t.Fatalf("código repetido: %d %s", w.Code, w.Body)
	}
	if w := patch(`{"name":"  "}`); w.Code != http.StatusBadRequest {
		t.Fatalf("nombre vacío: %d %s", w.Code, w.Body)
	}

}
