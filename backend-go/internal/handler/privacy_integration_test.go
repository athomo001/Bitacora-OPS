//go:build integration

package handler

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/auth"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/dbtest"
)

// El ingreso deja constancia de quién aceptó el aviso de privacidad, y lo pide
// a quien nunca lo aceptó (o no aceptó esa versión).
func TestLogin_AvisoDePrivacidad(t *testing.T) {
	ctx := t.Context()
	pool := dbtest.New(t)
	q := db.New(pool)
	hash, err := auth.HashPassword("clave-123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO users (username, email, password_hash, role) VALUES ('ana', 'ana@ejemplo.cl', $1, 'user')`, hash); err != nil {
		t.Fatal(err)
	}
	h := &AuthHandler{Queries: q, JWT: auth.NewJWTIssuer([]byte("clave-solo-para-esta-prueba-0123456789")), AuditLog: audit.NewLogger(&recordedAudit{}, slog.Default())}
	login := func(password, privacy string) int {
		rec := httptest.NewRecorder()
		h.Login(rec, httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"ana","password":"`+password+`"`+privacy+`}`)))
		return rec.Code
	}
	saved := func() (n int) {
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM privacy_acceptances`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, c := range []struct {
		name, password, privacy string
		code, saved             int
	}{
		{"versión con otro formato", "clave-123", `,"privacy":{"version":"x","accepted":true}`, 400, 0},
		{"clave mala: no se guarda nada", "mala", `,"privacy":{"version":"2026-12","accepted":true}`, 401, 0},
		{"nunca la aceptó", "clave-123", `,"privacy":{"version":"2026-12","accepted":false}`, 428, 0},
		{"la acepta", "clave-123", `,"privacy":{"version":"2026-12","accepted":true}`, 200, 1},
		{"ya la aceptó", "clave-123", `,"privacy":{"version":"2026-12","accepted":false}`, 200, 1},
		{"aceptar de nuevo no la repite", "clave-123", `,"privacy":{"version":"2026-12","accepted":true}`, 200, 1},
		{"texto nuevo: se vuelve a pedir", "clave-123", `,"privacy":{"version":"2027-01","accepted":false}`, 428, 1},
		{"un script no manda el aviso", "clave-123", ``, 200, 1},
	} {
		if code := login(c.password, c.privacy); code != c.code || saved() != c.saved {
			t.Errorf("%s: %d y %d guardadas, se esperaba %d y %d", c.name, code, saved(), c.code, c.saved)
		}
	}
}
