//go:build integration

package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/auth"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

// failing hace fallar una consulta de sqlc por su nombre.
type failing struct {
	db.DBTX
	query string
}

func (f failing) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if strings.HasPrefix(sql, "-- name: "+f.query+" ") {
		return pgconn.CommandTag{}, errors.New("base caída")
	}
	return f.DBTX.Exec(ctx, sql, args...)
}

// Si la base falla, no se responde que quedó hecho.
func TestFallaDeBase_NoSeInformaComoHecho(t *testing.T) {
	tx, log := securityTx(t)
	ctx := context.Background()
	name := "falla" + uuid.NewString()[:8]
	sum := sha256.Sum256([]byte("enlace-" + name))
	id := insertID(t, tx, `INSERT INTO users (username, email, password_hash, reset_password_token_hash, reset_password_expires_at)
		VALUES ($1, $1 || '@test.local', 'anterior', $2, now() + interval '1 hour') RETURNING id`, name, hex.EncodeToString(sum[:]))
	with := func(query string) *AuthHandler {
		return &AuthHandler{Queries: db.New(failing{tx, query}), JWT: auth.NewJWTIssuer([]byte("k")), AuditLog: log}
	}
	me := middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: id, Username: name, JTI: uuid.New()})
	if code, _ := call(with("DenylistToken").Logout, me, ""); code != 500 {
		t.Errorf("salir sin anular la sesión: %d", code)
	}

	body := `{"token":"enlace-` + name + `","newPassword":"una clave bien larga"}`
	if code, _ := call(with("ClearPasswordResetToken").ResetPassword, ctx, body); code != 500 {
		t.Errorf("recuperar sin gastar el enlace: %d", code)
	}
	if user, err := db.New(tx).GetUserByID(ctx, id); err != nil || user.PasswordHash != "anterior" {
		t.Errorf("la contraseña cambió con el enlace todavía válido: %v", err)
	}
	if code, _ := call(with("").ResetPassword, ctx, body); code != 200 {
		t.Errorf("recuperar: %d", code)
	}
	if code, _ := call(with("").ResetPassword, ctx, body); code != 400 {
		t.Errorf("el enlace sirvió dos veces: %d", code)
	}

	h := &SystemHandler{Queries: db.New(failing{tx, "ResetAllLoginRateLimits"}), AuditLog: log, ResetSecret: "s"}
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"scope":"login"}`))
	r.Header.Set("X-Rate-Limit-Reset-Secret", "s")
	w := httptest.NewRecorder()
	h.RateLimitReset(w, r)
	if w.Code != 500 {
		t.Errorf("reiniciar el límite: %d", w.Code)
	}
}
