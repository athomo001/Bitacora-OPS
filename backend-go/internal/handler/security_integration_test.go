//go:build integration

// Ingreso, sesiones, asistente inicial y acceso a tickets desde una entrada
// contra la base real, dentro de una transacción que se deshace.
//
//	BITACORA_TEST_DSN="postgres://…" go test -tags=integration ./internal/handler/ -run TestSecurity
package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/auth"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/crypto"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pquerna/otp/totp"
)

func securityTx(t *testing.T) (pgx.Tx, *audit.Logger) {
	t.Helper()
	dsn := os.Getenv("BITACORA_TEST_DSN")
	if dsn == "" {
		t.Skip("BITACORA_TEST_DSN no definido")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	tx, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	return tx, audit.NewLogger(&recordedAudit{}, slog.Default())
}

func insertID(t *testing.T, tx interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, sql string, args ...any) uuid.UUID {
	t.Helper()
	var out uuid.UUID
	if err := tx.QueryRow(context.Background(), sql, args...).Scan(&out); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func call(h http.HandlerFunc, ctx context.Context, body string, path ...string) (int, map[string]any) {
	r := httptest.NewRequest("POST", "/x", strings.NewReader(body)).WithContext(ctx)
	for i := 0; i+1 < len(path); i += 2 {
		r.SetPathValue(path[i], path[i+1])
	}
	w := httptest.NewRecorder()
	h(w, r)
	var out struct{ Data map[string]any }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out.Data
}

func TestSecurity_MfaSeBloqueaYLaContrasenaCierraSesiones(t *testing.T) {
	tx, log := securityTx(t)
	ctx := context.Background()
	q := db.New(tx)
	box, err := crypto.New([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := auth.HashPassword("clave-correcta")
	const secret = "JBSWY3DPEHPK3PXP"
	enc, _ := box.Encrypt(secret)
	name := "mfa" + uuid.NewString()[:8]
	id := insertID(t, tx, `INSERT INTO users (username, email, password_hash, mfa_enabled, mfa_secret_encrypted, auth_source) VALUES ($1, $1 || '@test.local', $2, true, $3, 'local') RETURNING id`, name, hash, enc)
	h := &AuthHandler{Queries: q, JWT: auth.NewJWTIssuer([]byte("k")), Crypto: box, AuditLog: log}

	login := func() string {
		code, data := call(h.Login, ctx, `{"username":"`+name+`","password":"clave-correcta"}`)
		if code != 200 {
			t.Fatalf("login: %d", code)
		}
		return data["tempToken"].(string)
	}
	now, _ := totp.GenerateCode(secret, time.Now())
	wrong := "000000"
	if now == wrong {
		wrong = "111111"
	}
	// La contraseña correcta entre medio no debe volver el contador a cero.
	var temp string
	for i := 0; i < accountLockThreshold; i++ {
		if i < accountLockThreshold-1 || temp == "" {
			temp = login()
		}
		if code, _ := call(h.MFAAuthenticate, ctx, `{"tempToken":"`+temp+`","code":"`+wrong+`"}`); code != 401 {
			t.Fatalf("código malo %d: %d", i+1, code)
		}
	}
	if code, _ := call(h.MFAAuthenticate, ctx, `{"tempToken":"`+temp+`","code":"`+now+`"}`); code != http.StatusLocked {
		t.Fatalf("tras %d códigos malos la cuenta debe quedar bloqueada: %d", accountLockThreshold, code)
	}

	if _, err := tx.Exec(ctx, `UPDATE users SET locked_until = NULL, failed_login_attempts = 2, must_change_password = true WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	now, _ = totp.GenerateCode(secret, time.Now())
	code, data := call(h.MFAAuthenticate, ctx, `{"tempToken":"`+temp+`","code":"`+now+`"}`)
	if code != 200 || data["mustChangePassword"] != true {
		t.Fatalf("código correcto: %d %v", code, data)
	}
	if u, _ := q.GetUserByID(ctx, id); u.FailedLoginAttempts != 0 {
		t.Errorf("el código correcto debe limpiar los fallos: %d", u.FailedLoginAttempts)
	}

	if code, _ := call(h.MFAAuthenticate, ctx, `{"tempToken":"`+temp+`","code":"`+now+`"}`); code != 401 {
		t.Fatalf("un código ya usado no debe servir otra vez: %d", code)
	}

	asUser := middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: id, Username: name, Role: "user"})
	code, data = call(h.ChangeMyPassword, asUser, `{"newPassword":"Otra-clave-2026"}`)
	if code != 200 || data["token"] == nil {
		t.Fatalf("cambiar contraseña debe devolver un token nuevo: %d %v", code, data)
	}
	if u, _ := q.GetUserByID(ctx, id); !u.SessionsValidFrom.Valid {
		t.Error("cambiar la contraseña debe cerrar las sesiones anteriores")
	}
}

func TestSecurity_ElAsistenteInicialCorreUnaSolaVez(t *testing.T) {
	tx, log := securityTx(t)
	ctx := context.Background()
	q := db.New(tx)
	if err := q.EnsureAppConfigRow(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE app_config SET setup_completed_at = NULL`); err != nil {
		t.Fatal(err)
	}
	h := &SetupHandler{Pool: tx, Queries: q, JWT: auth.NewJWTIssuer([]byte("k")), AuditLog: log}
	body := func(n string) string {
		return `{"adminUsername":"` + n + `","adminEmail":"` + n + `@test.local","adminPassword":"una-clave-larga-1","socEnabled":true}`
	}
	first, second := "adm"+uuid.NewString()[:8], "adm"+uuid.NewString()[:8]
	if code, _ := call(h.Bootstrap, ctx, body(first)); code != 201 {
		t.Fatalf("primer admin: %d", code)
	}
	if code, _ := call(h.Bootstrap, ctx, body(second)); code != 409 {
		t.Fatalf("segundo intento: %d", code)
	}
	if _, err := q.GetUserForLogin(ctx, second); err == nil {
		t.Fatal("el segundo intento creó un admin")
	}
}

func TestSecurity_TicketDeOtraAreaDesdeUnaEntrada(t *testing.T) {
	tx, log := securityTx(t)
	ctx := context.Background()
	n := uuid.NewString()[:8]
	infra := insertID(t, tx, `INSERT INTO areas (code, name) VALUES ('infra'||$1::text, 'Infra '||$1::text) RETURNING id`, n)
	ti := insertID(t, tx, `INSERT INTO areas (code, name) VALUES ('ti'||$1::text, 'TI '||$1::text) RETURNING id`, n)
	g := insertID(t, tx, `INSERT INTO permission_groups (code, name, capabilities, profile) VALUES ('g'||$1::text, 'g'||$1::text, '{}', 'resolutor') RETURNING id`, n)
	insertID(t, tx, `INSERT INTO permission_group_areas (permission_group_id, area_id) VALUES ($1, $2) RETURNING area_id`, g, ti)
	pedro := insertID(t, tx, `INSERT INTO users (username, email, password_hash) VALUES ('p'||$1::text, $1::text || '@test.local', 'x') RETURNING id`, n)
	insertID(t, tx, `INSERT INTO user_permission_groups (user_id, permission_group_id) VALUES ($1, $2) RETURNING user_id`, pedro, g)
	org := insertID(t, tx, `INSERT INTO organizations (name, code) VALUES ('Cliente '||$1::text, $1::text) RETURNING id`, n)
	ticket := func(num string, requested uuid.UUID) uuid.UUID {
		return insertID(t, tx, `INSERT INTO tickets (ticket_number, client_id, title, description, status, area_id, requested_area_id) VALUES ($1, $2, 'x', 'x', 'in_progress', $3, $4) RETURNING id`, num, org, infra, requested)
	}
	ajeno := ticket("TKT-"+n+"-1", infra)
	pedido := ticket("TKT-"+n+"-2", ti) // lo pidió TI: Pedro lo ve, no lo trabaja
	entry := func(ticket uuid.UUID) string {
		return insertID(t, tx, `INSERT INTO entries (user_id, content, entry_type, scope, ticket_id) VALUES ($1, 'x', 'operativa', 'general', $2) RETURNING id`, pedro, ticket).String()
	}
	q := db.New(tx)
	h := &TicketsHandler{Pool: tx, Queries: q, AuditLog: log}
	e := &EntriesHandler{Queries: q, AuditLog: log, Tickets: h}
	as := middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: pedro, Username: "p", Role: "user"})

	deAjeno, dePedido := entry(ajeno), entry(pedido)
	for _, c := range []struct {
		name string
		h    http.HandlerFunc
		id   string
		body string
		want int
	}{
		{"resolver uno ajeno", h.ResolveEntry, deAjeno, `{"closeLinkedTicket":true}`, 404},
		{"resolver uno que solo pidió", h.ResolveEntry, dePedido, `{"closeLinkedTicket":true}`, 403},
		{"soltar uno ajeno", h.UnlinkEntry, deAjeno, ``, 404},
		{"enlazar uno ajeno", h.LinkEntry, dePedido, `{"ticketNumber":"TKT-` + n + `-1"}`, 404},
		{"comentar uno ajeno", e.AddComment, deAjeno, `{"comment":"hola","syncToTicket":true}`, 404},
		{"comentar uno que pidió", e.AddComment, dePedido, `{"comment":"hola"}`, 201},
	} {
		if code, _ := call(c.h, as, c.body, "id", c.id); code != c.want {
			t.Errorf("%s: %d, se esperaba %d", c.name, code, c.want)
		}
	}
	for _, id := range []uuid.UUID{ajeno, pedido} {
		if got, _ := q.GetTicket(ctx, id); got.Status != db.TicketStatusInProgress {
			t.Errorf("el ticket no debía cambiar: %s", got.Status)
		}
	}
}
