//go:build integration

// Entrar con la cuenta del dominio (spec/20, pendiente 10k) contra la base
// real y un directorio falso, dentro de una transacción que se deshace.
//
//	BITACORA_TEST_DSN="postgres://bitacora:…@127.0.0.1:25432/bitacora?sslmode=disable" \
//	  go test -tags=integration ./internal/handler/ -run TestLdap
package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/auth"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/crypto"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/ldapauth"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/go-ldap/ldap/v3"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// fakeDirectory es un AD en memoria: la cuenta de servicio, personas con
// su contraseña del dominio y grupos. down simula el directorio caído.
type fakeDirectory struct {
	people map[string]fakePerson // DN → persona
	groups map[string][]string   // nombre del grupo → DN de su gente
	off    map[string]bool       // DN de las cuentas deshabilitadas
	down   bool
	binds  int
}

type fakePerson struct{ user, name, mail, password string }

func (f *fakeDirectory) dial(ldapauth.Config, string) (ldapauth.Conn, error) {
	if f.down {
		return nil, errors.New("connection refused")
	}
	return f, nil
}

func (f *fakeDirectory) Bind(dn, password string) error {
	f.binds++
	if dn == "CN=svc,DC=empresa,DC=local" && password == "clave-servicio" {
		return nil
	}
	if p, ok := f.people[dn]; ok && p.password == password {
		return nil
	}
	return ldap.NewError(ldap.LDAPResultInvalidCredentials, errors.New("invalid credentials"))
}

func (f *fakeDirectory) Search(req *ldap.SearchRequest) (*ldap.SearchResult, error) {
	res := &ldap.SearchResult{}
	// objectGUID: para el falso, el nombre en bytes.
	byID := func(name string) bool { return strings.Contains(req.Filter, "(objectGUID="+escapedGUID(name)+")") }
	if strings.Contains(req.Filter, "(objectCategory=group)") {
		for name, members := range f.groups {
			_, q, search := strings.Cut(req.Filter, "(cn=*")
			q, _, _ = strings.Cut(q, "*")
			isMember := strings.Contains(req.Filter, "(member:") && slices.ContainsFunc(members, func(dn string) bool { return strings.Contains(req.Filter, "="+ldap.EscapeFilter(dn)+")") })
			if byID(name) || isMember || (search && strings.Contains(strings.ToLower(name), strings.ToLower(q))) {
				res.Entries = append(res.Entries, ldap.NewEntry("CN="+name+",DC=empresa,DC=local", map[string][]string{"cn": {name}, "objectGUID": {name}}))
			}
		}
		return res, nil
	}
	for dn, p := range f.people {
		entry := ldap.NewEntry(dn, map[string][]string{"sAMAccountName": {p.user}, "displayName": {p.name}, "mail": {p.mail}, "objectGUID": {p.user}, "userAccountControl": {"512"}})
		if f.off[dn] {
			entry.Attributes = append(slices.DeleteFunc(entry.Attributes, func(a *ldap.EntryAttribute) bool { return a.Name == "userAccountControl" }), ldap.NewEntryAttribute("userAccountControl", []string{"514"}))
		}
		inGroup := false
		for name, members := range f.groups {
			inGroup = inGroup || (strings.Contains(req.Filter, "(memberOf:") && strings.Contains(req.Filter, "=CN="+name+",") && slices.Contains(members, dn))
		}
		if byID(p.user) || inGroup || req.Filter == "(&(objectCategory=person)(objectClass=user))" {
			res.Entries = append(res.Entries, entry)
			continue
		}
		for _, v := range []string{p.user, p.mail} {
			if strings.Contains(strings.ToLower(req.Filter), strings.ToLower("="+ldap.EscapeFilter(v)+")")) {
				res.Entries = append(res.Entries, entry)
				break
			}
		}
	}
	return res, nil
}

func (f *fakeDirectory) SearchWithPaging(req *ldap.SearchRequest, _ uint32) (*ldap.SearchResult, error) {
	return f.Search(req)
}

func escapedGUID(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		fmt.Fprintf(&b, `\%02x`, c)
	}
	return b.String()
}

func (f *fakeDirectory) Close() error { return nil }

func TestLdap_ElDirectorioValidaYLasAreasNoSeTocan(t *testing.T) {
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
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	count := func(sql string, args ...any) int {
		t.Helper()
		var c int
		if err := tx.QueryRow(ctx, sql, args...).Scan(&c); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return c
	}
	text := func(sql string, args ...any) string {
		t.Helper()
		var s string
		if err := tx.QueryRow(ctx, sql, args...).Scan(&s); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return s
	}
	local := func(user, email, pass, source, role string) uuid.UUID {
		t.Helper()
		hash, err := auth.HashPassword(pass)
		if err != nil {
			t.Fatal(err)
		}
		return id(`INSERT INTO users (username, email, password_hash, role, auth_source) VALUES ($1, $2, $3, $4, $5) RETURNING id`, user, email, hash, role, source)
	}

	// La persona que el admin ya creó, con su área (un grupo de permisos).
	admin := local("adm"+n, "adm"+n+"@test.local", "Local-del-admin1", "local", "admin")
	ana := local("aperez"+n, "aperez"+n+"@test.local", "Local-de-ana-123", "auto", "user")
	grupo := id(`INSERT INTO permission_groups (code, name) VALUES ($1, 'SOC N1 '||$1) RETURNING id`, "g"+n)
	exec(`INSERT INTO user_permission_groups (user_id, permission_group_id) VALUES ($1, $2)`, ana, grupo)
	// Diana existe con otro usuario; el directorio la reconoce por el correo.
	diana := local("diana"+n, "diana"+n+"@test.local", "Local-de-diana-1", "auto", "user")
	// Carla no está en el directorio: sigue con su contraseña local.
	local("cmora"+n, "cmora"+n+"@test.local", "Local-de-carla-1", "auto", "user")
	exec(`UPDATE system_features SET is_enabled = true WHERE code = 'ldap'`)
	// La base de prueba puede traer un LDAP ya configurado: dentro de la transacción, se parte de cero.
	exec(`DELETE FROM ldap_rules`)
	exec(`UPDATE ldap_config SET require_rule = false, sync_enabled = false`)

	dir := &fakeDirectory{people: map[string]fakePerson{
		"CN=Ana,DC=empresa,DC=local":   {"aperez" + n, "Ana Pérez", "aperez" + n + "@test.local", "Dominio-de-ana-1"},
		"CN=Benja,DC=empresa,DC=local": {"bsoto" + n, "Benjamín Soto", "Bsoto" + n + "@Test.local", "Dominio-de-benja"},
		"CN=Diana,DC=empresa,DC=local": {"dlopez" + n, "Diana López", "diana" + n + "@test.local", "Dominio-de-diana"},
		// Alguien del dominio con el mismo usuario que el admin «solo local».
		"CN=Otro,DC=empresa,DC=local": {"adm" + n, "Otro Admin", "otro" + n + "@test.local", "Dominio-del-otro"},
	}}

	box, err := crypto.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	auditLog := audit.NewLogger(&recordedAudit{}, slog.Default())
	h := &AuthHandler{Queries: q, Pool: tx, JWT: auth.NewJWTIssuer(bytes.Repeat([]byte{9}, 32)), Crypto: box, AuditLog: auditLog,
		Notify: &Notifier{Queries: q, AuditLog: auditLog}, LdapDial: dir.dial}
	cfgH := &LdapHandler{Queries: q, Crypto: box, AuditLog: auditLog, Dial: dir.dial, Auth: h}
	asAdmin := middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: admin, Username: "adm" + n, Role: "admin"})
	call := func(c context.Context, fn http.HandlerFunc, method string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		_ = json.NewEncoder(&buf).Encode(body)
		w := httptest.NewRecorder()
		fn(w, httptest.NewRequest(method, "/", &buf).WithContext(c))
		return w
	}
	login := func(user, pass string) int {
		t.Helper()
		return call(ctx, h.Login, http.MethodPost, map[string]string{"username": user, "password": pass}).Code
	}

	// Solo se guarda una conexión que funciona.
	cfg := map[string]any{"flavor": "ad", "url": "ldaps://dc01.empresa.local:636", "bindDn": "CN=svc,DC=empresa,DC=local", "bindPassword": "mala",
		"baseDn": "DC=empresa,DC=local", "verifyTls": true}
	if w := call(asAdmin, cfgH.PutConfig, http.MethodPut, cfg); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "ldap-test-failed") {
		t.Fatalf("guardar con la contraseña de servicio mala: %d %s", w.Code, w.Body)
	}
	// «Guardar igual» (como en Kudawiki): queda guardada aunque no conecte, y la prueba dice que falló.
	cfg["force"] = true
	if w := call(asAdmin, cfgH.PutConfig, http.MethodPut, cfg); w.Code != http.StatusOK || strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatalf("guardar igual: %d %s", w.Code, w.Body)
	}
	delete(cfg, "force")
	cfg["bindPassword"] = "clave-servicio"
	// La página de contraseñas sale como enlace en el login: solo https y sin credenciales.
	for _, bad := range []string{"javascript:alert(1)", "http://cuenta.empresa.local", "https://x:y@cuenta.empresa.local"} {
		cfg["passwordHelpUrl"] = bad
		if w := call(asAdmin, cfgH.PutConfig, http.MethodPut, cfg); w.Code != http.StatusBadRequest {
			t.Fatalf("página de contraseñas %q: %d %s", bad, w.Code, w.Body)
		}
	}
	cfg["passwordHelpUrl"] = "https://cuenta.empresa.local"
	if w := call(asAdmin, cfgH.PutConfig, http.MethodPut, cfg); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "clave-servicio") ||
		!strings.Contains(w.Body.String(), `"name":"bind","status":"ok"`) {
		t.Fatalf("guardar: %d %s", w.Code, w.Body)
	}
	// El ojo: la contraseña guardada se ve solo con este pedido (queda auditado).
	if w := call(asAdmin, cfgH.Password, http.MethodGet, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "clave-servicio") {
		t.Fatalf("ver la contraseña de servicio: %d %s", w.Code, w.Body)
	}
	// La contraseña guardada se reusa, pero nunca hacia un servidor nuevo.
	delete(cfg, "bindPassword")
	if w := call(asAdmin, cfgH.Test, http.MethodPost, cfg); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatalf("probar: %d %s", w.Code, w.Body)
	}
	cfg["url"] = "ldaps://otro.ejemplo.com"
	if w := call(asAdmin, cfgH.Test, http.MethodPost, cfg); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "password-required") {
		t.Fatalf("servidor nuevo sin escribir la contraseña: %d %s", w.Code, w.Body)
	}

	// Ana: la contraseña local ya no sirve; la del dominio sí, y su cuenta
	// (con su grupo) queda vinculada sin perder nada.
	if c := login("aperez"+n, "Local-de-ana-123"); c != http.StatusUnauthorized {
		t.Fatalf("con la contraseña local: %d, quería 401 (vale la del dominio)", c)
	}
	if c := login("aperez"+n, "Dominio-de-ana-1"); c != http.StatusOK {
		t.Fatalf("con la del dominio: %d", c)
	}
	if s := text(`SELECT auth_source || ' ' || ldap_dn FROM users WHERE id = $1`, ana); s != "ldap CN=Ana,DC=empresa,DC=local" {
		t.Fatalf("vínculo: %q", s)
	}
	if c := count(`SELECT count(*) FROM user_permission_groups WHERE user_id = $1`, ana); c != 1 {
		t.Fatalf("Ana perdió su grupo: %d", c)
	}
	if c := login("aperez"+n+"@test.local", "Dominio-de-ana-1"); c != http.StatusOK {
		t.Fatalf("con el correo: %d", c)
	}
	// Su contraseña se cambia en el dominio.
	asAna := middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: ana, Username: "aperez" + n, Role: "user"})
	if w := call(asAna, h.ChangeMyPassword, http.MethodPut, map[string]string{"currentPassword": "x", "newPassword": "Nueva-clave-12345"}); w.Code != http.StatusConflict {
		t.Fatalf("cambiar contraseña de una cuenta del dominio: %d", w.Code)
	}
	// Y no se recupera por correo: no se crea enlace, y el login la manda a la página de su organización.
	if w := call(ctx, h.ForgotPassword, http.MethodPost, map[string]string{"email": "aperez" + n + "@test.local"}); w.Code != http.StatusAccepted {
		t.Fatalf("olvidé mi contraseña (dominio): %d", w.Code)
	}
	if c := count(`SELECT count(*) FROM users WHERE id = $1 AND reset_password_token_hash IS NOT NULL`, ana); c != 0 {
		t.Fatal("una cuenta del dominio no debe recibir enlace de reseteo")
	}
	policy := &PasswordPolicyHandler{Queries: q, AuditLog: auditLog}
	if w := call(ctx, policy.Get, http.MethodGet, nil); !strings.Contains(w.Body.String(), `"passwordHelpUrl":"https://cuenta.empresa.local"`) {
		t.Fatalf("política de contraseña: %s", w.Body)
	}

	// Benjamín no tenía cuenta: se crea sin áreas y los admins reciben aviso.
	if c := login("bsoto"+n, "Dominio-de-benja"); c != http.StatusOK {
		t.Fatalf("primera vez: %d", c)
	}
	if s := text(`SELECT role || ' ' || auth_source || ' ' || email || ' ' || full_name FROM users WHERE username = $1`, "bsoto"+n); s != "user ldap bsoto"+n+"@test.local Benjamín Soto" {
		t.Fatalf("cuenta nueva: %q", s)
	}
	if c := count(`SELECT count(*) FROM user_permission_groups g JOIN users u ON u.id = g.user_id WHERE u.username = $1`, "bsoto"+n); c != 0 {
		t.Fatalf("la cuenta nueva no debe traer áreas: %d", c)
	}
	if c := count(`SELECT count(*) FROM notifications WHERE user_id = $1 AND kind = 'ldap.user'`, admin); c != 1 {
		t.Fatalf("aviso al admin: %d", c)
	}

	// Diana entra con su usuario del dominio y se reconoce por el correo.
	if c := login("dlopez"+n, "Dominio-de-diana"); c != http.StatusOK {
		t.Fatalf("Diana: %d", c)
	}
	if s := text(`SELECT auth_source FROM users WHERE id = $1`, diana); s != "ldap" {
		t.Fatalf("Diana no quedó vinculada: %q", s)
	}
	if c := count(`SELECT count(*) FROM users WHERE username = $1`, "dlopez"+n); c != 0 {
		t.Fatal("no debía crearse una cuenta aparte para Diana")
	}

	// El admin «solo local» no se toca: el directorio ni se consulta.
	before := dir.binds
	if c := login("adm"+n, "Dominio-del-otro"); c != http.StatusUnauthorized {
		t.Fatalf("el del dominio con el usuario del admin local: %d", c)
	}
	if c := login("adm"+n, "Local-del-admin1"); c != http.StatusOK {
		t.Fatalf("admin local: %d", c)
	}
	if dir.binds != before {
		t.Fatal("una cuenta solo local no debe pasar por el directorio")
	}

	// El admin de .env entra con las dos contraseñas, sin quedar vinculado.
	t.Setenv("BOOTSTRAP_ADMIN_USERNAME", "adm"+n)
	before = dir.binds
	if c := login("adm"+n, "Local-del-admin1"); c != http.StatusOK || dir.binds != before {
		t.Fatalf("admin de .env con la de la Bitácora: %d (no debe ir al directorio)", c)
	}
	for _, user := range []string{"adm" + n, "ADM" + n, "otro" + n + "@test.local"} {
		if c := login(user, "Dominio-del-otro"); c != http.StatusOK {
			t.Fatalf("admin de .env como %s con la del dominio: %d", user, c)
		}
	}
	if s := text(`SELECT auth_source || ' ' || coalesce(ldap_dn, '-') FROM users WHERE id = $1`, admin); s != "local -" {
		t.Fatalf("el admin de .env no se vincula: %q", s)
	}
	if c := count(`SELECT count(*) FROM users WHERE lower(username) = lower($1)`, "adm"+n); c != 1 {
		t.Fatalf("no debía crearse otra cuenta para el admin de .env: %d", c)
	}
	if c := login("adm"+n, "ninguna-de-las-dos"); c != http.StatusUnauthorized {
		t.Fatalf("admin de .env con otra contraseña: %d", c)
	}
	adminUser, err := q.GetUserByID(ctx, admin)
	if err != nil || !h.passwordMatches(ctx, adminUser, "Local-del-admin1") || !h.passwordMatches(ctx, adminUser, "Dominio-del-otro") || h.passwordMatches(ctx, adminUser, "otra") {
		t.Fatalf("confirmar la contraseña del admin de .env: %v", err)
	}
	// Un administrador «both» entra con la de la Bitácora o con la del dominio, sin vincularse.
	both := local("bos"+n, "bos"+n+"@test.local", "Local-del-both1", "both", "admin")
	dir.people["CN=Both,DC=empresa,DC=local"] = fakePerson{"bos" + n, "Both Admin", "bothdom" + n + "@test.local", "Dominio-del-both"}
	before = dir.binds
	if c := login("bos"+n, "Local-del-both1"); c != http.StatusOK || dir.binds != before {
		t.Fatalf("both con la de la Bitácora: %d (no debe ir al directorio)", c)
	}
	if c := login("bos"+n, "Dominio-del-both"); c != http.StatusOK {
		t.Fatalf("both con la del dominio: %d", c)
	}
	if s := text(`SELECT auth_source || ' ' || coalesce(ldap_dn, '-') FROM users WHERE id = $1`, both); s != "both -" {
		t.Fatalf("both no se vincula: %q", s)
	}
	if c := login("bos"+n, "ninguna"); c != http.StatusUnauthorized {
		t.Fatalf("both con otra contraseña: %d", c)
	}

	// Coincidir solo en el correo no alcanza para entrar como el admin.
	dir.people["CN=Falso,DC=empresa,DC=local"] = fakePerson{"falso" + n, "Falso", "adm" + n + "@test.local", "Dominio-del-falso"}
	// S-40: por correo nunca se toma una cuenta admin; crear una nueva choca
	// con ese correo (409) y no entra nadie. El alta fallida aborta la
	// transacción de la prueba: se vuelve al savepoint.
	if _, err := tx.Exec(ctx, `SAVEPOINT falso`); err != nil {
		t.Fatal(err)
	}
	if c := login("falso"+n, "Dominio-del-falso"); c != http.StatusConflict {
		t.Fatalf("mismo correo que el admin, otro usuario: %d", c)
	}
	if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT falso`); err != nil {
		t.Fatal(err)
	}

	// Carla no está en el directorio: entra con la suya.
	if c := login("cmora"+n, "Local-de-carla-1"); c != http.StatusOK {
		t.Fatalf("Carla: %d", c)
	}

	// Directorio caído: la vinculada entra con la última del dominio que sirvió;
	// la no vinculada, con la local.
	dir.down = true
	for _, user := range []string{"aperez" + n, "bsoto" + n} {
		if c := login(user, map[string]string{"aperez" + n: "Dominio-de-ana-1", "bsoto" + n: "Dominio-de-benja"}[user]); c != http.StatusOK {
			t.Fatalf("%s ya había entrado, con el directorio caído: %d", user, c)
		}
	}
	anaUser, err := q.GetUserByID(ctx, ana)
	if err != nil || !h.passwordMatches(ctx, anaUser, "Dominio-de-ana-1") || h.passwordMatches(ctx, anaUser, "otra") {
		t.Fatalf("confirmar la contraseña con el directorio caído: %v", err)
	}
	for _, pass := range []string{"Local-de-ana-123", "cualquiera"} {
		if c := login("aperez"+n, pass); c != http.StatusServiceUnavailable {
			t.Fatalf("otra contraseña con el directorio caído: %d", c)
		}
	}
	exec(`UPDATE users SET ldap_password_verified_at = now() - interval '31 days' WHERE id = $1`, ana)
	if c := login("aperez"+n, "Dominio-de-ana-1"); c != http.StatusServiceUnavailable {
		t.Fatalf("pasado el plazo: %d", c)
	}
	// Benjamín cambió su contraseña en el dominio: la vieja deja de servir
	// también con el directorio caído.
	dir.down = false
	benja := dir.people["CN=Benja,DC=empresa,DC=local"]
	benja.password = "Dominio-nueva-1"
	dir.people["CN=Benja,DC=empresa,DC=local"] = benja
	if c := login("bsoto"+n, "Dominio-de-benja"); c != http.StatusUnauthorized {
		t.Fatalf("contraseña vieja del dominio: %d", c)
	}
	// A Diana la sacaron del directorio.
	delete(dir.people, "CN=Diana,DC=empresa,DC=local")
	if c := login("diana"+n, "Dominio-de-diana"); c != http.StatusUnauthorized {
		t.Fatalf("fuera del directorio: %d", c)
	}
	dir.down = true
	if c := login("bsoto"+n, "Dominio-de-benja"); c != http.StatusServiceUnavailable {
		t.Fatalf("contraseña vieja con el directorio caído: %d", c)
	}
	if c := login("diana"+n, "Dominio-de-diana"); c != http.StatusServiceUnavailable {
		t.Fatalf("sacada del directorio, con el directorio caído: %d", c)
	}
	if c := login("adm"+n, "Local-del-admin1"); c != http.StatusOK {
		t.Fatalf("admin de .env con el directorio caído: %d", c)
	}
	if c := login("cmora"+n, "Local-de-carla-1"); c != http.StatusOK {
		t.Fatalf("no vinculada con el directorio caído: %d", c)
	}
	if c := login("bos"+n, "Local-del-both1"); c != http.StatusOK {
		t.Fatalf("both con el directorio caído: %d", c)
	}

	// «both» es solo para administradores.
	{
		u := &UsersHandler{Queries: q, AuditLog: auditLog}
		r := httptest.NewRequest(http.MethodPatch, "/", strings.NewReader(`{"authSource":"both"}`)).WithContext(asAdmin)
		r.SetPathValue("id", ana.String())
		w := httptest.NewRecorder()
		u.Patch(w, r)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("both para un usuario común: %d %s", w.Code, w.Body)
		}
	}
	// Super admin: lo da otro super admin (aquí la cuenta de arranque), solo a un
	// administrador, y es quien puede administrar el directorio.
	{
		u := &UsersHandler{Queries: q, AuditLog: auditLog}
		patch := func(who uuid.UUID, body string) *httptest.ResponseRecorder {
			r := httptest.NewRequest(http.MethodPatch, "/", strings.NewReader(body)).WithContext(asAdmin)
			r.SetPathValue("id", who.String())
			w := httptest.NewRecorder()
			u.Patch(w, r)
			return w
		}
		// Excepción de arranque: sin super admin, un admin común solo se lo da a sí mismo y solo el primero.
		// (La base de prueba puede traer uno: dentro de esta transacción, que se deshace, no hay ninguno.)
		exec(`UPDATE users SET is_super_admin = false WHERE is_super_admin`)
		first := local("pr1"+n, "pr1"+n+"@test.local", "Local-del-primero1", "local", "admin")
		second := local("pr2"+n, "pr2"+n+"@test.local", "Local-del-segundo1", "local", "admin")
		patchAs := func(actor, who uuid.UUID, body string) *httptest.ResponseRecorder {
			c := middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: actor, Role: "admin"})
			r := httptest.NewRequest(http.MethodPatch, "/", strings.NewReader(body)).WithContext(c)
			r.SetPathValue("id", who.String())
			w := httptest.NewRecorder()
			u.Patch(w, r)
			return w
		}
		if w := patchAs(first, second, `{"superAdmin":true}`); w.Code != http.StatusForbidden {
			t.Fatalf("el primero no puede subir a otro: %d %s", w.Code, w.Body)
		}
		if w := patchAs(first, first, `{"superAdmin":true}`); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"isSuperAdmin":true`) {
			t.Fatalf("el primero se sube a sí mismo: %d %s", w.Code, w.Body)
		}
		if w := patchAs(second, second, `{"superAdmin":true}`); w.Code != http.StatusForbidden {
			t.Fatalf("el segundo ya no puede subirse: %d %s", w.Code, w.Body)
		}
		if w := patchAs(first, second, `{"superAdmin":true}`); w.Code != http.StatusOK {
			t.Fatalf("el super admin sí sube a otro: %d %s", w.Code, w.Body)
		}
		if w := patch(ana, `{"superAdmin":true}`); w.Code != http.StatusBadRequest {
			t.Fatalf("super admin a un usuario común: %d %s", w.Code, w.Body)
		}
		if w := patch(admin, `{"superAdmin":false}`); w.Code != http.StatusConflict {
			t.Fatalf("quitarse el propio super admin: %d %s", w.Code, w.Body)
		}
		if w := patch(both, `{"superAdmin":true}`); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"isSuperAdmin":true`) {
			t.Fatalf("dar super admin: %d %s", w.Code, w.Body)
		}
		bothUser, _ := q.GetUserByID(ctx, both)
		if !CanManageLDAP(ctx, q, bothUser) || !isDualAccount(bothUser) {
			t.Fatal("el super admin administra el directorio y entra con las dos contraseñas")
		}
		plain := local("pla"+n, "pla"+n+"@test.local", "Local-del-plano1", "local", "admin")
		plainUser, _ := q.GetUserByID(ctx, plain)
		if CanManageLDAP(ctx, q, plainUser) {
			t.Fatal("un admin común no ve el directorio si ya hay un super admin")
		}
		// Quien deja de ser administrador deja de ser super admin.
		if w := patch(both, `{"role":"user"}`); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"isSuperAdmin":false`) {
			t.Fatalf("bajar de rol quita el super admin: %d %s", w.Code, w.Body)
		}
	}
	// Pasar a Ana a «solo local» desde la ficha la desvincula.
	u := &UsersHandler{Queries: q, AuditLog: auditLog}
	r := httptest.NewRequest(http.MethodPatch, "/", strings.NewReader(`{"authSource":"local"}`)).WithContext(asAdmin)
	r.SetPathValue("id", ana.String())
	w := httptest.NewRecorder()
	u.Patch(w, r)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"authSource":"local"`) {
		t.Fatalf("pasar a local: %d %s", w.Code, w.Body)
	}
	if c := count(`SELECT count(*) FROM users WHERE id = $1 AND ldap_dn IS NULL AND ldap_password_hash IS NULL`, ana); c != 1 {
		t.Fatal("al pasar a local se borra el vínculo")
	}
}

// Reglas: un grupo del dominio es un departamento; por ubicar lo resuelve su
// jefatura, y la sincronización ve quién llega, cambia o se va.
func TestLdap_ReglasPorUbicarYSincronizacion(t *testing.T) {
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
	one := func(dst any, sql string, args ...any) {
		t.Helper()
		if err := tx.QueryRow(ctx, sql, args...).Scan(dst); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	var admin, jefa, depA, depB, jefatura uuid.UUID
	one(&admin, `INSERT INTO users (username, email, password_hash, role) VALUES ($1, $1||'@t.local', 'x', 'admin') RETURNING id`, "adm"+n)
	one(&jefa, `INSERT INTO users (username, email, password_hash, role) VALUES ($1, $1||'@t.local', 'x', 'user') RETURNING id`, "jefa"+n)
	one(&depA, `INSERT INTO departments (name) VALUES ('Dep A '||$1) RETURNING id`, n)
	one(&depB, `INSERT INTO departments (name) VALUES ('Dep B '||$1) RETURNING id`, n)
	for code, dep := range map[string]uuid.UUID{"a1" + n: depA, "a2" + n: depA, "b1" + n: depB} {
		if _, err := tx.Exec(ctx, `INSERT INTO areas (code, name, department_id) VALUES ($1, $1, $2)`, code, dep); err != nil {
			t.Fatal(err)
		}
	}
	one(&jefatura, `INSERT INTO permission_groups (code, name, department_id) VALUES ($1, $1, $2) RETURNING id`, "jef"+n, depA)
	if _, err := tx.Exec(ctx, `INSERT INTO user_permission_groups (user_id, permission_group_id) VALUES ($1, $2)`, jefa, jefatura); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM ldap_rules; UPDATE ldap_config SET require_rule = false, sync_enabled = false`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE system_features SET is_enabled = true WHERE code = 'ldap'`); err != nil {
		t.Fatal(err)
	}

	dn := func(s string) string { return "CN=" + s + ",DC=empresa,DC=local" }
	person := func(s string) fakePerson { return fakePerson{s + n, s, s + n + "@t.local", "Clave-" + s} }
	dir := &fakeDirectory{off: map[string]bool{},
		people: map[string]fakePerson{dn("Uno"): person("Uno"), dn("Dos"): person("Dos"), dn("Tres"): person("Tres"), dn("Fuera"): person("Fuera")},
		groups: map[string][]string{"Grupo 1": {dn("Uno")}, "Grupo 2": {dn("Dos")}, "Otro": {dn("Uno"), dn("Fuera")}}}
	box, err := crypto.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	auditLog := audit.NewLogger(&recordedAudit{}, slog.Default())
	auth1 := &AuthHandler{Queries: q, Pool: tx, JWT: auth.NewJWTIssuer(bytes.Repeat([]byte{9}, 32)), Crypto: box, AuditLog: auditLog,
		Notify: &Notifier{Queries: q, AuditLog: auditLog}, LdapDial: dir.dial}
	h := &LdapHandler{Queries: q, Crypto: box, AuditLog: auditLog, Dial: dir.dial, Auth: auth1}
	as := func(id uuid.UUID, role string) context.Context {
		return middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: id, Role: role})
	}
	asAdmin := as(admin, "admin")
	call := func(c context.Context, fn http.HandlerFunc, target, pathID string, body any, want int) string {
		t.Helper()
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(http.MethodPost, target, bytes.NewReader(raw)).WithContext(c)
		r.SetPathValue("id", pathID)
		w := httptest.NewRecorder()
		fn(w, r)
		if w.Code != want {
			t.Helper()
			t.Fatalf("%s %v: %d (quería %d) %s", target, body, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	has := func(body string, parts ...string) {
		t.Helper()
		for _, p := range parts {
			if !strings.Contains(body, p) {
				t.Fatalf("falta %q en %s", p, body)
			}
		}
	}
	login := func(user string, want int) {
		t.Helper()
		call(ctx, auth1.Login, "/login", "", map[string]string{"username": user + n, "password": "Clave-" + user}, want)
	}
	state := func(user string) string {
		t.Helper()
		var s string
		one(&s, `SELECT active::text||' '||coalesce(d.name, '-')||' '||ldap_pending::text FROM users u LEFT JOIN departments d ON d.id = u.ldap_department_id WHERE username = $1`, user+n)
		return strings.ReplaceAll(s, " "+n, "")
	}
	areasOf := func(user string) string {
		t.Helper()
		var id uuid.UUID
		one(&id, `SELECT id FROM users WHERE username = $1`, user+n)
		p, err := placementOf(ctx, q, id)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, a := range p.Areas {
			out = append(out, strings.TrimSuffix(a.Code, n))
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}

	call(asAdmin, h.PutConfig, "/config", "", map[string]any{"flavor": "ad", "url": "ldaps://dc", "bindDn": "CN=svc,DC=empresa,DC=local", "bindPassword": "clave-servicio", "baseDn": "DC=empresa,DC=local", "verifyTls": true}, 200)
	call(asAdmin, h.SetOptions, "/options", "", map[string]bool{"requireRule": true}, http.StatusConflict) // sin reglas nadie entraría

	// Grupo 1 → Dep A por ubicar; Grupo 2 → Dep B directo a b1.
	groups := call(asAdmin, h.Groups, "/groups?q=grupo", "", nil, 200)
	has(groups, "Grupo 1", "Grupo 2")
	if strings.Contains(groups, "Otro") {
		t.Fatal("la búsqueda de grupos no filtra")
	}
	g1, g2 := fmt.Sprintf("%x", "Grupo 1"), fmt.Sprintf("%x", "Grupo 2")
	has(call(asAdmin, h.PreviewRule, "/preview", "", map[string]any{"groupId": g1}, 200), `"members":1`, `"accounts":0`)
	call(asAdmin, h.CreateRule, "/rules", "", map[string]any{"groupId": g1, "departmentId": depA, "areaCode": "b1" + n}, http.StatusBadRequest) // área de otro departamento
	call(asAdmin, h.CreateRule, "/rules", "", map[string]any{"groupId": g1, "departmentId": depA}, http.StatusCreated)
	// El choque con la única corta la transacción de la prueba: se vuelve al punto anterior.
	if _, err := tx.Exec(ctx, `SAVEPOINT repetida`); err != nil {
		t.Fatal(err)
	}
	call(asAdmin, h.CreateRule, "/rules", "", map[string]any{"groupId": g1, "departmentId": depB}, http.StatusConflict)
	if _, err := tx.Exec(ctx, `ROLLBACK TO repetida`); err != nil {
		t.Fatal(err)
	}
	call(asAdmin, h.CreateRule, "/rules", "", map[string]any{"groupId": g2, "departmentId": depB, "areaCode": "b1" + n}, http.StatusCreated)
	call(asAdmin, h.SetOptions, "/options", "", map[string]bool{"requireRule": true}, 200)

	has(call(asAdmin, h.TestUser, "/test-user", "", map[string]string{"username": "Uno" + n}, 200), `"Grupo 1"`, `"Otro"`, `"via":"Grupo 1"`, `"account":false`, `"enabled":true`, `"filter":"(\u0026`, `"attributes":["`, `"groupDetail":[{`)
	has(call(asAdmin, h.TestUser, "/test-user", "", map[string]string{"username": "Fuera" + n}, 200), `"reason":"no_rule"`)
	login("Uno", 200)
	login("Dos", 200)
	login("Fuera", http.StatusForbidden)
	if s := state("Uno"); s != "true Dep A true" {
		t.Fatalf("Uno: %q", s)
	}
	if s, a := state("Dos"), areasOf("Dos"); s != "true Dep B false" || a != "b1" {
		t.Fatalf("Dos entra directo a su área: %q %q", s, a)
	}
	var notices int
	one(&notices, `SELECT count(*) FROM notifications WHERE user_id = $1 AND kind = 'ldap.user' AND link = '/team'`, jefa)
	if notices != 1 {
		t.Fatalf("aviso a la jefatura: %d", notices)
	}

	// La jefatura ve a Uno y lo ubica; otra persona no.
	var uno, dos uuid.UUID
	one(&uno, `SELECT id FROM users WHERE username = $1`, "Uno"+n)
	one(&dos, `SELECT id FROM users WHERE username = $1`, "Dos"+n)
	has(call(as(jefa, "user"), h.Pending, "/pending", "", nil, 200), uno.String(), "a1"+n)
	if strings.Contains(call(as(dos, "user"), h.Pending, "/pending", "", nil, 200), uno.String()) {
		t.Fatal("quien no es jefatura no ve a los por ubicar")
	}
	place := map[string]any{"areas": []string{"a1" + n, "a2" + n}}
	call(as(dos, "user"), h.Place, "/place", uno.String(), place, http.StatusForbidden)
	call(as(uno, "user"), h.Place, "/place", uno.String(), place, http.StatusForbidden)
	call(as(jefa, "user"), h.Place, "/place", uno.String(), map[string]any{"areas": []string{"b1" + n}}, http.StatusBadRequest)
	call(as(jefa, "user"), h.Place, "/place", uno.String(), place, 200)
	call(as(jefa, "user"), h.Place, "/place", uno.String(), place, http.StatusNotFound)
	if a := areasOf("Uno"); a != "a1,a2" {
		t.Fatalf("Uno quedó en %q", a)
	}

	// Uno pasa al Grupo 2 y llega Tres al 1: se ve antes y después se aplica.
	dir.groups["Grupo 1"], dir.groups["Grupo 2"] = []string{dn("Tres")}, []string{dn("Uno"), dn("Dos")}
	has(call(asAdmin, h.SyncPreview, "/sync", "", nil, 200), `"kind":"move"`, `"kind":"new"`)
	if s := state("Uno"); s != "true Dep A false" {
		t.Fatalf("la vista previa no cambia nada: %q", s)
	}
	has(call(asAdmin, h.SyncNow, "/sync", "", map[string]bool{}, 200), `"changes":2`, `"failed":0`)
	if s, a := state("Uno"), areasOf("Uno"); s != "true Dep B true" || a != "a1,a2" {
		t.Fatalf("Uno cambia de departamento y conserva sus áreas hasta que lo ubiquen: %q %q", s, a)
	}
	if s := state("Tres"); s != "true Dep A true" {
		t.Fatalf("Tres: %q", s)
	}
	call(asAdmin, h.Place, "/place", uno.String(), map[string]any{"areas": []string{"b1" + n}}, 200)
	if a := areasOf("Uno"); a != "b1" {
		t.Fatalf("al ubicarlo sale de las anteriores: %q", a)
	}

	// Un grupo que llega vacío detiene todo; con una baja normal, sigue.
	dir.groups["Grupo 1"] = nil
	has(call(asAdmin, h.SyncNow, "/sync", "", map[string]bool{}, 200), `"stopped":"empty"`)
	if s := state("Tres"); s != "true Dep A true" {
		t.Fatalf("detenida no toca nada: %q", s)
	}
	has(call(asAdmin, h.SyncNow, "/sync", "", map[string]bool{"force": true}, 200), `"changes":1`)
	if s := state("Tres"); s != "true - false" {
		t.Fatalf("Tres salió de los grupos: %q", s)
	}
	dir.off[dn("Dos")] = true
	has(call(asAdmin, h.SyncNow, "/sync", "", map[string]bool{}, 200), `"changes":1`)
	if s := state("Dos"); s != "false Dep B false" {
		t.Fatalf("Dos está deshabilitado en el dominio: %q", s)
	}
	// Dos bajas de tres cuentas: demasiadas para hacerlas solo.
	dir.off[dn("Uno")], dir.off[dn("Tres")] = true, true
	dir.groups["Grupo 2"] = []string{dn("Uno"), dn("Fuera")}
	has(call(asAdmin, h.SyncNow, "/sync", "", map[string]bool{}, 200), `"stopped":"mass"`)
	if s := state("Uno"); !strings.HasPrefix(s, "true") {
		t.Fatalf("detenida no desactiva: %q", s)
	}

	// Quitar las reglas: la última no, mientras solo entre quien tiene una.
	rules, err := q.ListLdapRules(ctx)
	if err != nil || len(rules) != 2 {
		t.Fatalf("reglas: %d %v", len(rules), err)
	}
	call(asAdmin, h.DeleteRule, "/rules", rules[1].ID.String(), nil, 200)
	call(asAdmin, h.DeleteRule, "/rules", rules[0].ID.String(), nil, http.StatusConflict)
	if s, a := state("Uno"), areasOf("Uno"); s != "true - false" || a != "b1" {
		t.Fatalf("sin la regla conserva sus áreas: %q %q", s, a)
	}
}
