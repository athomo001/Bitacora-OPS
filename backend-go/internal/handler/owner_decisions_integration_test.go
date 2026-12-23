//go:build integration

package handler

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/auth"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/ratelimit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/dbtest"
)

func testLog() *audit.Logger { return audit.NewLogger(&recordedAudit{}, slog.Default()) }

// Equivocarse por otro no lo deja afuera, y la respuesta es la misma exista o
// no la cuenta.
func TestLogin_PausaSinBloquearLaCuenta(t *testing.T) {
	pool := dbtest.New(t)
	q := db.New(pool)
	hash, _ := auth.HashPassword("clave-buena")
	for _, u := range []struct {
		name   string
		active bool
	}{{"ana", true}, {"inactiva", false}} {
		if _, err := pool.Exec(t.Context(), `INSERT INTO users (username, email, password_hash, active) VALUES ($1, $1 || '@ejemplo.cl', $2, $3)`, u.name, hash, u.active); err != nil {
			t.Fatal(err)
		}
	}
	h := &AuthHandler{Queries: q, JWT: auth.NewJWTIssuer([]byte("clave-solo-para-esta-prueba-0123456789")), AuditLog: testLog(),
		LoginLimiter: &ratelimit.LoginLimiter{Store: &repository.LoginRateLimitStore{Queries: q}, MaxAttempts: 20, WindowDuration: 15 * time.Minute, Now: time.Now}}
	login := func(ip, user, password string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		ctx := audit.WithRequestMeta(t.Context(), audit.RequestMeta{IP: ip})
		h.Login(w, httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"username":"`+user+`","password":"`+password+`"}`)).WithContext(ctx))
		return w
	}
	for i, user := range []string{"ana", "no-existe", "inactiva"} {
		ip := "10.0.0." + string(rune('1'+i))
		for n := 1; n <= 5; n++ {
			if w := login(ip, user, "mala"); w.Code != http.StatusUnauthorized {
				t.Fatalf("%s, fallo %d: %d", user, n, w.Code)
			}
		}
		w := login(ip, user, "clave-buena")
		if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
			t.Errorf("%s tras 5 fallos: %d, Retry-After %q", user, w.Code, w.Header().Get("Retry-After"))
		}
	}
	// La pausa vale por la cuenta, la escriba como la escriba.
	if w := login("10.0.0.1", "ana@ejemplo.cl", "clave-buena"); w.Code != http.StatusTooManyRequests {
		t.Errorf("con el correo en vez del usuario: %d", w.Code)
	}
	if w := login("10.0.0.9", "ana", "clave-buena"); w.Code != http.StatusOK {
		t.Errorf("Ana desde otra red tiene que poder entrar: %d %s", w.Code, w.Body)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE login_rate_limits SET window_started_at = now() - interval '31 seconds'`); err != nil {
		t.Fatal(err)
	}
	if w := login("10.0.0.1", "ana", "clave-buena"); w.Code != http.StatusOK {
		t.Errorf("pasados 30 segundos: %d", w.Code)
	}
}

// Tras una purga, el asistente pide el código; el .env del servidor no.
func TestSetup_CodigoTrasLaPurga(t *testing.T) {
	pool := dbtest.New(t)
	q := db.New(pool)
	h := &SetupHandler{Pool: pool, Queries: q, JWT: auth.NewJWTIssuer([]byte("k")), AuditLog: testLog()}
	code, hash := newSetupCode()
	purged := func() {
		if _, err := pool.Exec(t.Context(), `INSERT INTO app_config (id, setup_code_hash) VALUES (true, $1)
			ON CONFLICT (id) DO UPDATE SET setup_code_hash = EXCLUDED.setup_code_hash, setup_completed_at = NULL`, hash); err != nil {
			t.Fatal(err)
		}
	}
	purged()
	body := func(code string) string {
		return `{"adminUsername":"jefa","adminEmail":"jefa@ejemplo.cl","adminPassword":"una-clave-larga-1","socEnabled":true,"setupCode":"` + code + `"}`
	}
	if _, data := call(h.Status, t.Context(), ""); data["codeRequired"] != true {
		t.Errorf("el estado debe decir que pide código: %v", data)
	}
	for _, bad := range []string{"", "AAAA-BBBB-CCCC-DDDD"} {
		if c, _ := call(h.Bootstrap, t.Context(), body(bad)); c != http.StatusForbidden {
			t.Errorf("código %q: %d", bad, c)
		}
	}
	if c, _ := call(h.Bootstrap, t.Context(), body(" "+strings.ToLower(strings.ReplaceAll(code, "-", "")))); c != http.StatusCreated {
		t.Errorf("con el código, en minúsculas y sin guiones: %d", c)
	}
	if _, data := call(h.Status, t.Context(), ""); data["codeRequired"] != false {
		t.Errorf("el código sirve una vez: %v", data)
	}
	purged()
	h.BootstrapFromEnv(t.Context(), EnvBootstrap{Username: "delenv", Email: "delenv@ejemplo.cl", Password: "una-clave-larga-1", SOC: true}, slog.Default())
	if _, err := q.GetUserByUsername(t.Context(), "delenv"); err != nil {
		t.Errorf("el admin del .env no necesita código: %v", err)
	}
}

func TestAnonimizar(t *testing.T) {
	ctx := t.Context()
	pool := dbtest.New(t)
	q := db.New(pool)
	id := insertID(t, pool, `INSERT INTO users (username, email, password_hash, full_name, phone, birthday, auth_source, ldap_dn) VALUES ('bsoto', 'bsoto@ejemplo.cl', 'x', 'Benjamín Soto', '+569', '1990-01-01', 'ldap', 'CN=Benjamin Soto') RETURNING id`)
	insertID(t, pool, `INSERT INTO entries (user_id, entry_type, content) VALUES ($1, 'operativa', 'algo que pasó') RETURNING id`, id)
	for _, actor := range []any{id, nil} { // lo que hizo él y un ingreso fallido, sin actor
		insertID(t, pool, `INSERT INTO audit_log (event, actor_user_id, actor_username, success, metadata) VALUES ('x', $1, CASE WHEN $1::uuid IS NULL THEN NULL ELSE 'bsoto' END, true, '{"username":"bsoto","n":1}') RETURNING id`, actor)
	}
	h := &UsersHandler{Queries: q, Pool: pool, AuditLog: testLog()}
	if c, _ := call(h.Anonymize, ctx, "", "id", id.String()); c != http.StatusConflict {
		t.Fatalf("una cuenta activa no se anonimiza: %d", c)
	}
	if err := q.DeactivateUser(ctx, id); err != nil {
		t.Fatal(err)
	}
	for range 2 { // repetirlo no rompe nada
		if c, data := call(h.Anonymize, ctx, "", "id", id.String()); c != http.StatusOK || data["fullName"] != "Persona eliminada" {
			t.Fatalf("anonimizar: %d %v", c, data)
		}
	}
	// Se busca el dato exacto: los dígitos sueltos aparecen al azar en el id y en las marcas de tiempo.
	var left, kept int
	if err := pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM users u WHERE to_jsonb(u)::text ~* 'soto|\+569|1990-01-01') + (SELECT count(*) FROM audit_log a WHERE to_jsonb(a)::text ~* 'soto'),
		(SELECT count(*) FROM entries WHERE user_id = $1) + (SELECT count(*) FROM audit_log WHERE metadata->>'n' = '1')`, id).Scan(&left, &kept); err != nil {
		t.Fatal(err)
	}
	if left != 0 || kept != 3 {
		t.Errorf("quedaron %d filas con sus datos y %d de 3 con lo que hizo", left, kept)
	}
}

func TestPlazos(t *testing.T) {
	ctx := t.Context()
	pool := dbtest.New(t)
	q := db.New(pool)
	rec := &recordedAudit{}
	h := &RetentionHandler{Queries: q, AuditLog: audit.NewLogger(rec, slog.Default())}
	user := insertID(t, pool, `INSERT INTO users (username, email, password_hash) VALUES ('ana', 'ana@ejemplo.cl', 'x') RETURNING id`)
	org := insertID(t, pool, `INSERT INTO organizations (name, code) VALUES ('Cliente', 'cli') RETURNING id`)
	for _, age := range []string{"4 years", "2 years", "1 day"} {
		insertID(t, pool, `INSERT INTO audit_log (event, success, "timestamp") VALUES ('x', true, now() - $1::text::interval) RETURNING id`, age)
		insertID(t, pool, `INSERT INTO entries (user_id, entry_type, content, created_at) VALUES ($1, 'operativa', 'x', now() - $2::text::interval) RETURNING id`, user, age)
		for _, status := range []string{"closed", "in_progress"} {
			insertID(t, pool, `INSERT INTO tickets (ticket_number, client_id, title, description, status, closed_at, created_at, updated_at)
				VALUES ($1::text || $2::text, $3, 'x', 'x', $2::text::ticket_status, CASE WHEN $2::text = 'closed' THEN now() - $1::text::interval END, now() - $1::text::interval, now() - $1::text::interval) RETURNING id`, age, status, org)
		}
	}
	check := func(when string, audit, entries, tickets int) {
		t.Helper()
		if err := h.Purge(ctx); err != nil {
			t.Fatal(err)
		}
		var a, e, k int
		if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM audit_log), (SELECT count(*) FROM entries), (SELECT count(*) FROM tickets)`).Scan(&a, &e, &k); err != nil {
			t.Fatal(err)
		}
		if a != audit || e != entries || k != tickets {
			t.Errorf("%s: %d auditoría, %d entradas y %d tickets; se esperaba %d, %d y %d", when, a, e, k, audit, entries, tickets)
		}
	}
	put := func(body string) int { c, _ := call(h.Update, ctx, body); return c }
	if c, data := call(h.Get, ctx, ""); c != 200 || data["auditYears"] != float64(1) || data["entriesYears"] != nil || data["ticketsYears"] != nil {
		t.Errorf("de fábrica: %d %v", c, data)
	}
	check("de fábrica solo la Auditoría de más de un año", 1, 3, 6)
	for _, bad := range []string{`{"auditYears":0}`, `{"auditYears":1,"entriesYears":2}`, `{"ticketsYears":21}`, `x`} {
		if c := put(bad); c != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, c)
		}
	}
	if c := put(`{"auditYears":null,"entriesYears":3,"ticketsYears":3}`); c != 200 {
		t.Fatalf("guardar: %d", c)
	}
	check("3 años: el ticket viejo que sigue abierto se queda", 1, 2, 5)
	if got := strings.Join(rec.events, " "); got != "retention.purged retention.update retention.purged" {
		t.Errorf("queda en la Auditoría: %s", got)
	}
}
