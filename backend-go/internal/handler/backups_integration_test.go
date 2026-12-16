//go:build integration

package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/backup"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/crypto"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/dbtest"
)

// Crear con frase → descargar → subir → validar sin frase, y el delta de ida y
// vuelta; un archivo cortado se rechaza.
func TestRespaldos_DescargarSubirValidarYDelta(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	q := db.New(pool)
	box, err := crypto.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	h := &BackupsHandler{Pool: pool, Queries: q, Crypto: box, AuditLog: audit.NewLogger(&repository.AuditStore{Queries: q}, slog.Default()),
		Service: &backup.Service{Pool: pool, Queries: q, Crypto: box, LocalDir: t.TempDir()}}
	var user middleware.AuthenticatedUser
	if err := pool.QueryRow(ctx, `SELECT id, username FROM users LIMIT 1`).Scan(&user.ID, &user.Username); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO entries (user_id, entry_type, content) VALUES ($1, 'operativa', 'del delta')`, user.ID); err != nil {
		t.Fatal(err)
	}
	const phrase = "una frase de prueba"
	call := func(fn http.HandlerFunc, r *http.Request, id string, want int) (map[string]any, []byte) {
		t.Helper()
		r.SetPathValue("id", id)
		w := httptest.NewRecorder()
		fn(w, r.WithContext(middleware.WithUser(r.Context(), user)))
		if w.Code != want {
			t.Fatalf("código %d, quería %d: %.300s", w.Code, want, w.Body)
		}
		var out struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out.Data, w.Body.Bytes()
	}
	post := func(body string) *http.Request { return httptest.NewRequest("POST", "/", strings.NewReader(body)) }
	file := func(data []byte, phrase string) *http.Request {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		_ = form.WriteField("passphrase", phrase)
		part, _ := form.CreateFormFile("file", "copia.enc")
		_, _ = part.Write(data)
		_ = form.Close()
		r := httptest.NewRequest("POST", "/", &body)
		r.Header.Set("Content-Type", form.FormDataContentType())
		return r
	}

	created, _ := call(h.Create, post(`{"passphrase":"`+phrase+`"}`), "", 201)
	_, data := call(h.Download, httptest.NewRequest("GET", "/", nil), created["id"].(string), 200)
	call(h.Upload, file(data, ""), "", 400)
	call(h.Upload, file(data, "otra frase distinta"), "", 400)
	call(h.Upload, file(data[:len(data)-3], phrase), "", 400)
	uploaded, _ := call(h.Upload, file(data, phrase), "", 201)
	if uploaded["recordsCount"] != created["recordsCount"] || uploaded["needsPassphrase"] != false {
		t.Errorf("subida: %v; creada: %v", uploaded, created)
	}
	valid, _ := call(h.Validate, post(`{}`), uploaded["id"].(string), 200)
	if valid["valid"] != true || valid["tables"].(float64) < 50 {
		t.Errorf("validar: %v", valid)
	}

	delta, _ := call(h.ExportDelta, post(`{"timeWindowPreset":"24h","passphrase":"`+phrase+`"}`), "", 201)
	_, data = call(h.Download, httptest.NewRequest("GET", "/", nil), delta["backupRunId"].(string), 200)
	if _, err := pool.Exec(ctx, `DELETE FROM entries WHERE content = 'del delta'`); err != nil {
		t.Fatal(err)
	}
	if merged, _ := call(h.ImportDelta, file(data, phrase), "", 200); merged["importedRecords"] != 1.0 || merged["windowFrom"] == "" {
		t.Errorf("delta: %v", merged)
	}
}
