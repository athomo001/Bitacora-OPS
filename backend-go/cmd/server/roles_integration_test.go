//go:build integration

// Tabla rol × ruta y pruebas de ingreso contra el servidor completo (el mismo
// run() de producción), sobre una base de prueba vacía.
//
//	BITACORA_TEST_DSN="postgres://…" go test -tags=integration ./cmd/server/
package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/auth"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

const testSigningKey = "clave-solo-para-esta-prueba-0123456789"

// anonymousRoutes responden sin sesión a propósito. Todo lo demás exige una:
// agregar una acá es abrir una ruta a cualquiera.
var anonymousRoutes = map[string]bool{
	"GET /api/health/live": true, "GET /api/health/ready": true,
	"GET /api/setup/status": true, "POST /api/setup/bootstrap": true, // el asistente corre una sola vez
	"GET /api/branding": true, "GET /api/branding/logo": true, "GET /api/branding/logo-dark": true, "GET /api/sponsor": true, "GET /api/branding/favicon": true, "GET /api/branding/font": true,
	"POST /api/auth/login": true, "POST /api/auth/mfa/authenticate": true, "GET /api/auth/password-policy": true,
	"POST /api/auth/forgot-password": true, "POST /api/auth/reset-password": true,
	"POST /api/system/rate-limit-reset": true, // pide su propio secreto
	"GET /api/internal/versions":        true,
	// Enlaces públicos: los protege el token de la dirección.
	"GET /p/telework/{token}": true, "GET /cal/{file}": true, "GET /api/public/views/{token}": true,
	"GET /api/public/tickets/{token}": true, "GET /api/public/tickets/{token}/images/{imageId}": true,
	"GET /api/config/birthday-emails/image": true, // la imagen va dentro de los correos
	"/":                                     true, // la aplicación web
}

// readerWrites son las escrituras que el auditor y el invitado sí tienen: lo
// propio de cada persona y las consultas que viajan por POST.
var readerWrites = map[string]bool{
	"POST /api/auth/mfa/setup": true, "POST /api/auth/mfa/verify": true, "POST /api/auth/mfa/disable": true, "POST /api/auth/logout": true,
	"PATCH /api/users/me": true, "PUT /api/users/me/password": true,
	"POST /api/users/me/calendar": true, "PUT /api/users/me/calendar": true, "DELETE /api/users/me/calendar": true,
	"POST /api/notifications/read": true, "PUT /api/notifications/prefs": true, "POST /api/notices/{id}/read": true,
	"PUT /api/notes/personal": true, "POST /api/drafts/sync": true, "DELETE /api/drafts/{id}": true,
	"POST /api/reports/{kind}/preview":   true,
	"POST /api/complements/{slug}/embed": true, "POST /api/complements/{slug}/api": true,
}

type testServer struct {
	base string
	pool *pgxpool.Pool
	jwt  *auth.JWTIssuer
}

// startServer arranca run() en puertos libres. Como enciende también las
// tareas programadas (correos, respaldos), solo corre en una base sin instalar.
func startServer(t *testing.T) testServer {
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
	var installed bool
	if err := pool.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM app_config WHERE setup_completed_at IS NOT NULL)`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		t.Skip("la base ya tiene una instalación: esta prueba solo corre en una base de prueba")
	}
	addr, complements := freeAddr(t), freeAddr(t)
	for name, value := range map[string]string{
		"DATABASE_URL": dsn, "HTTP_ADDR": addr, "COMPLEMENTS_ADDR": complements, "JWT_SIGNING_KEY": testSigningKey,
		"APP_ENCRYPTION_KEY": "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=", "PUBLIC_BASE_URL": "http://localhost",
		"COMPLEMENTS_PUBLIC_URL": "", "RATE_LIMIT_DISABLED": "true", "RATE_LIMIT_RESET_SECRET": "",
		"BOOTSTRAP_ADMIN_USERNAME": "", "BOOTSTRAP_ADMIN_EMAIL": "", "BOOTSTRAP_ADMIN_PASSWORD": "", "BACKUP_DIR": t.TempDir(),
	} {
		t.Setenv(name, value)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, slog.New(slog.NewTextHandler(io.Discard, nil))) }()
	t.Cleanup(func() {
		stop()
		if err := <-done; err != nil {
			t.Errorf("el servidor terminó con error: %v", err)
		}
	})
	s := testServer{base: "http://" + addr, pool: pool, jwt: auth.NewJWTIssuer([]byte(testSigningKey))}
	for range 100 {
		select {
		case err := <-done:
			done <- err
			t.Fatalf("el servidor no arrancó: %v", err)
		default:
		}
		if resp, err := http.Get(s.base + "/api/health/ready"); err == nil {
			resp.Body.Close()
			return s
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("el servidor no respondió")
	return s
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

// user crea una cuenta con todas las capacidades de grupo y devuelve su usuario e id.
func (s testServer) user(t *testing.T, role, passwordHash string) (string, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	name := role + uuid.NewString()[:8]
	var id, group uuid.UUID
	if err := s.pool.QueryRow(ctx, `INSERT INTO users (username, email, password_hash, role, auth_source) VALUES ($1, $1 || '@test.local', $2, $3::user_role, 'local') RETURNING id`, name, passwordHash, role).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := s.pool.QueryRow(ctx, `INSERT INTO permission_groups (code, name, capabilities) VALUES ($1, $1, '{directory:write,directory:delete,tickets:change_client,area:lead}') RETURNING id`, name).Scan(&group); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO user_permission_groups (user_id, permission_group_id) VALUES ($1, $2)`, id, group); err != nil {
		t.Fatal(err)
	}
	return name, id
}

// do devuelve el código, el cuerpo y el tipo de problema (último tramo de «type»).
func (s testServer) do(t *testing.T, method, path, token, body string) (int, map[string]any, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, s.base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	var out struct {
		Type string         `json:"type"`
		Data map[string]any `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out.Data, out.Type[strings.LastIndex(out.Type, "/")+1:]
}

func TestTablaRolPorRuta(t *testing.T) {
	source := serverSource(t)
	s := startServer(t)
	tokens := map[string]string{}
	for _, role := range []string{"user", "auditor", "guest"} {
		name, id := s.user(t, role, "x")
		var err error
		if tokens[role], err = s.jwt.Issue(auth.Claims{UserID: id, Username: name, Role: role}, time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	params := regexp.MustCompile(`\{[^}]+\}`)
	denied := 0
	for _, m := range regexp.MustCompile(`mux\.Handle(?:Func)?\("([^"]+)",\s*a\.(\w+)`).FindAllStringSubmatch(source, -1) {
		pattern, wrapper := m[1], m[2]
		if anonymousRoutes[pattern] {
			continue
		}
		method, path, _ := strings.Cut(params.ReplaceAllString(pattern, uuid.NewString()), " ")
		if code, _, _ := s.do(t, method, path, "", "{}"); code != http.StatusUnauthorized {
			t.Errorf("%s sin sesión: %d, se esperaba 401", pattern, code)
		}
		// Las API con llave propia no aceptan la sesión de una persona, sea quien sea.
		if wrapper == "integrationsAPI" || wrapper == "runtimeAPI" {
			if code, _, _ := s.do(t, method, path, tokens["user"], "{}"); code != http.StatusUnauthorized {
				t.Errorf("%s con la sesión de una persona: %d, se esperaba 401", pattern, code)
			}
			continue
		}
		if method != http.MethodGet && !readerWrites[pattern] {
			for _, role := range []string{"auditor", "guest"} {
				// «Falta la capacidad» no alcanza: con el grupo adecuado escribiría.
				if code, _, problem := s.do(t, method, path, tokens[role], "{}"); code != http.StatusForbidden || problem == "missing-capability" {
					t.Errorf("%s como %s: %d %s, es de solo lectura", pattern, role, code, problem)
				}
				denied++
			}
		}
		if wrapper == "admin" || strings.HasSuffix(wrapper, "Admin") {
			for _, role := range []string{"user", "auditor", "guest"} {
				if code, _, _ := s.do(t, method, path, tokens[role], "{}"); code != http.StatusForbidden {
					t.Errorf("%s como %s: %d, es solo del administrador", pattern, role, code)
				}
			}
		}
	}
	// La Bitácora es del Operativo de SOC/NOC: alguien sin esas áreas (p. ej. TI) no entra.
	for _, path := range []string{"/api/entries", "/api/entries/" + uuid.NewString(), "/api/attachments/" + uuid.NewString()} {
		if code, _, problem := s.do(t, "GET", path, tokens["user"], ""); code != http.StatusForbidden || problem != "module-not-in-scope" {
			t.Errorf("%s sin área SOC/NOC: %d %s", path, code, problem)
		}
	}
	if denied < 300 {
		t.Fatalf("se probaron solo %d escrituras", denied)
	}
}

func TestIngreso(t *testing.T) {
	s := startServer(t)
	hash, err := auth.HashPassword("clave-correcta")
	if err != nil {
		t.Fatal(err)
	}
	name, id := s.user(t, "user", hash)
	login := func(user, password string) (int, map[string]any, string) {
		body, _ := json.Marshal(map[string]string{"username": user, "password": password})
		return s.do(t, "POST", "/api/auth/login", "", string(body))
	}
	exec := func(sql string) {
		if _, err := s.pool.Exec(context.Background(), sql, id); err != nil {
			t.Fatal(err)
		}
	}

	// La misma respuesta para un usuario que no existe y una contraseña mala.
	for _, user := range []string{name, "no-existe-" + name} {
		if code, _, problem := login(user, "otra"); code != 401 || problem != "invalid-credentials" {
			t.Fatalf("%s: %d %s", user, code, problem)
		}
	}
	code, data, _ := login(name, "clave-correcta")
	token, _ := data["token"].(string)
	if code != 200 || token == "" {
		t.Fatalf("ingreso: %d %v", code, data)
	}
	if code, _, _ := s.do(t, "GET", "/api/users/me", token, ""); code != 200 {
		t.Fatalf("con la sesión: %d", code)
	}

	// Con la contraseña temporal solo se puede ver el perfil y cambiarla.
	exec(`UPDATE users SET must_change_password = true WHERE id = $1`)
	if code, _, problem := s.do(t, "GET", "/api/entries", token, ""); code != 403 || problem != "force-setup-required" {
		t.Errorf("contraseña temporal: %d %s", code, problem)
	}
	if code, _, _ := s.do(t, "GET", "/api/users/me", token, ""); code != 200 {
		t.Errorf("contraseña temporal, su perfil: %d", code)
	}
	exec(`UPDATE users SET must_change_password = false WHERE id = $1`)

	// Con la verificación en dos pasos, la contraseña sola no abre sesión.
	exec(`UPDATE users SET mfa_enabled = true, mfa_secret_encrypted = 'x' WHERE id = $1`)
	_, data, _ = login(name, "clave-correcta")
	temp, _ := data["tempToken"].(string)
	if temp == "" || data["token"] != nil {
		t.Fatalf("con MFA: %v", data)
	}
	if code, _, _ := s.do(t, "GET", "/api/users/me", temp, ""); code != 401 {
		t.Errorf("el token a medio ingreso sirvió de sesión: %d", code)
	}
	exec(`UPDATE users SET mfa_enabled = false, mfa_secret_encrypted = NULL WHERE id = $1`)

	// Salir invalida la sesión, y una cuenta dada de baja tampoco entra.
	if code, _, _ := s.do(t, "POST", "/api/auth/logout", token, ""); code >= 300 {
		t.Fatalf("salir: %d", code)
	}
	if code, _, _ := s.do(t, "GET", "/api/users/me", token, ""); code != 401 {
		t.Errorf("la sesión cerrada sigue sirviendo: %d", code)
	}
	exec(`UPDATE users SET active = false WHERE id = $1`)
	if code, data, _ := login(name, "clave-correcta"); code < 400 || data["token"] != nil {
		t.Errorf("cuenta inactiva: %d", code)
	}
}
