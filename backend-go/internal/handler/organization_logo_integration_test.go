//go:build integration

package handler

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/dbtest"
)

// El logo de una organización: se sube, el listado avisa que lo tiene (con
// una versión para no ver el viejo), se descarga tal cual y se quita.
func TestOrganizationLogo(t *testing.T) {
	ctx := t.Context()
	pool := dbtest.New(t)
	q := db.New(pool)
	org, err := q.CreateOrganization(ctx, db.CreateOrganizationParams{Name: "Globex", Code: "globex", Type: "client"})
	if err != nil {
		t.Fatal(err)
	}
	h := &OrganizationsHandler{Pool: pool, Queries: q, AuditLog: audit.NewLogger(&recordedAudit{}, slog.Default())}
	call := func(method string, body []byte, contentType string, fn http.HandlerFunc) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/organizations/"+org.ID.String()+"/logo", bytes.NewReader(body))
		req.SetPathValue("id", org.ID.String())
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		rec := httptest.NewRecorder()
		fn(rec, req)
		return rec
	}
	upload := func(content []byte) int {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		part, _ := mw.CreateFormFile("file", "logo.png")
		_, _ = part.Write(content)
		_ = mw.Close()
		return call(http.MethodPut, buf.Bytes(), mw.FormDataContentType(), h.PutLogo).Code
	}
	version := func() *int64 {
		rec := httptest.NewRecorder()
		h.List(rec, httptest.NewRequest(http.MethodGet, "/api/organizations", nil))
		var out struct {
			Data []organizationDTO `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("listado: %v", err)
		}
		for _, o := range out.Data {
			if o.ID == org.ID {
				return o.LogoVersion
			}
		}
		t.Fatal("la organización no salió en el listado")
		return nil
	}

	if version() != nil {
		t.Fatal("sin logo no debe venir logoVersion")
	}
	if code := upload([]byte("esto no es una imagen")); code != http.StatusBadRequest {
		t.Fatalf("un texto como logo: %d, se esperaba 400", code)
	}
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)
	if code := upload(png); code != http.StatusNoContent {
		t.Fatalf("subir: %d", code)
	}
	if version() == nil {
		t.Fatal("con logo el listado debe traer logoVersion")
	}
	got := call(http.MethodGet, nil, "", h.Logo)
	if got.Code != http.StatusOK || !bytes.Equal(got.Body.Bytes(), png) || got.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("descargar: %d %q", got.Code, got.Header().Get("Content-Type"))
	}
	if cc := got.Header().Get("Cache-Control"); cc != "private, max-age=86400" {
		t.Fatalf("Cache-Control %q: el logo de un cliente no debe quedar en cachés compartidas", cc)
	}
	if code := call(http.MethodDelete, nil, "", h.DeleteLogo).Code; code != http.StatusNoContent {
		t.Fatalf("quitar: %d", code)
	}
	if version() != nil || call(http.MethodGet, nil, "", h.Logo).Code != http.StatusNotFound {
		t.Fatal("después de quitarlo no debe quedar logo")
	}
}
