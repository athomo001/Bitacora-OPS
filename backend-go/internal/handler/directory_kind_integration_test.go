//go:build integration

package handler

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/crypto"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/dbtest"
)

// El Tipo del contacto (como en el legacy): persona por defecto, lista de
// correo si se elige; se cambia al editar y un valor desconocido se rechaza.
func TestDirectory_TipoDeContacto(t *testing.T) {
	ctx := t.Context()
	pool := dbtest.New(t)
	q := db.New(pool)
	box, err := crypto.New(make([]byte, crypto.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	org, err := q.CreateOrganization(ctx, db.CreateOrganizationParams{Name: "Globex", Code: "globex", Type: "client"})
	if err != nil {
		t.Fatal(err)
	}
	h := &DirectoryHandler{Pool: pool, Queries: q, Crypto: box, AuditLog: audit.NewLogger(&recordedAudit{}, slog.Default())}
	admin := middleware.WithUser(ctx, middleware.AuthenticatedUser{Role: "admin"})
	call := func(fn http.HandlerFunc, method string, body map[string]any, id string) (int, contactDTO) {
		buf, _ := json.Marshal(body)
		r := httptest.NewRequest(method, "/", bytes.NewReader(buf)).WithContext(admin)
		r.SetPathValue("id", id)
		w := httptest.NewRecorder()
		fn(w, r)
		var out struct{ Data contactDTO }
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out.Data
	}
	base := func(name string) map[string]any { return map[string]any{"organizationId": org.ID, "name": name} }

	code, persona := call(h.Create, "POST", base("Ana"), "")
	if code != http.StatusCreated || persona.Kind != "person" {
		t.Fatalf("sin tipo es persona: %d %+v", code, persona)
	}
	lista := base("Soporte")
	lista["kind"] = "list"
	if code, c := call(h.Create, "POST", lista, ""); code != http.StatusCreated || c.Kind != "list" {
		t.Fatalf("lista de correo: %d %+v", code, c)
	}
	mala := base("X")
	mala["kind"] = "grupo"
	if code, _ := call(h.Create, "POST", mala, ""); code != http.StatusBadRequest {
		t.Fatalf("tipo desconocido al crear: %d", code)
	}
	if code, _ := call(h.Update, "PATCH", map[string]any{"kind": "grupo"}, persona.ID.String()); code != http.StatusBadRequest {
		t.Fatalf("tipo desconocido al editar: %d", code)
	}
	if code, _ := call(h.Update, "PATCH", map[string]any{"kind": "list"}, persona.ID.String()); code != http.StatusOK {
		t.Fatalf("cambiar a lista: %d", code)
	}
	if code, c := call(h.Get, "GET", nil, persona.ID.String()); code != http.StatusOK || c.Kind != "list" {
		t.Fatalf("después de editar: %d %+v", code, c)
	}

	// En masa, desde la barra de seleccionados.
	if code, _ := call(h.BulkUpdate, "POST", map[string]any{"ids": []string{persona.ID.String()}, "kind": "person"}, ""); code != http.StatusOK {
		t.Fatalf("cambiar el tipo en masa: %d", code)
	}
	if code, c := call(h.Get, "GET", nil, persona.ID.String()); code != http.StatusOK || c.Kind != "person" {
		t.Fatalf("después del cambio en masa: %d %+v", code, c)
	}
	if code, _ := call(h.BulkUpdate, "POST", map[string]any{"ids": []string{persona.ID.String()}, "kind": "grupo"}, ""); code != http.StatusBadRequest {
		t.Fatalf("tipo desconocido en masa: %d", code)
	}
}
