package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/crypto"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/ldapauth"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/jackc/pgx/v5/pgtype"
)

// Entrar con la cuenta del dominio (spec/20; decisiones del dueño 2026-10-26
// y 2026-12-16). Va detrás de system_features.ldap y la configura solo el
// admin (Administración → LDAP). Acá, la conexión; el ingreso está en
// auth_ldap.go, las reglas en ldap_rules.go y la sincronización en ldap_sync.go.
const ldapFeature = "ldap"

// LdapHandler atiende /api/ldap/*.
type LdapHandler struct {
	Queries  *db.Queries
	Crypto   *crypto.Box
	AuditLog *audit.Logger
	// Dial abre la conexión (en las pruebas, un directorio falso).
	Dial func(ldapauth.Config, string) (ldapauth.Conn, error)
	// Auth crea y ubica las cuentas, igual que al entrar.
	Auth *AuthHandler
}

// RequireSuperAdmin: solo los super admin ven y configuran el directorio.
// Como en Kudawiki, se configura y se prueba aunque el ingreso con el dominio
// esté apagado: el interruptor está en la misma pantalla.
func (h *LdapHandler) RequireSuperAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if me, ok := middleware.UserFromContext(r.Context()); !ok {
			problemdetails.Write(w, r, http.StatusUnauthorized, "missing-token", "no autenticado")
			return
		} else if u, err := h.Queries.GetUserByID(r.Context(), me.ID); err != nil || !CanManageLDAP(r.Context(), h.Queries, u) {
			problemdetails.Write(w, r, http.StatusForbidden, "super-admin-required", "el directorio (LDAP) solo lo administra un super admin")
			return
		}
		next(w, r)
	}
}

// ldapConfigOf arma la conexión guardada (los campos vacíos, con lo de su
// tipo de directorio), sin la contraseña de servicio.
func ldapConfigOf(c db.LdapConfig) ldapauth.Config {
	return ldapauth.Config{Flavor: c.Flavor, URLs: strings.Fields(c.Url), VerifyTLS: c.VerifyTls, CAPEM: c.CaPem, BindDN: c.BindDn,
		BaseDN: c.BaseDn, GroupBaseDN: c.GroupBaseDn, UserFilter: c.UserFilter, UsernameAttr: c.UsernameAttr, NameAttr: c.NameAttr,
		EmailAttr: c.EmailAttr, IDAttr: c.IDAttr, GroupDN: c.GroupDn, Timeout: time.Duration(c.TimeoutSeconds) * time.Second}.WithDefaults()
}

// ldapDirectory arma el directorio con la contraseña de servicio descifrada.
// Error si falta configurarlo.
func ldapDirectory(ctx context.Context, q *db.Queries, box *crypto.Box, dial func(ldapauth.Config, string) (ldapauth.Conn, error)) (ldapauth.Directory, error) {
	c, err := q.GetLdapConfig(ctx)
	if err != nil {
		return ldapauth.Directory{}, errors.New("no se pudo leer la configuración de LDAP")
	}
	cfg := ldapConfigOf(c)
	if len(cfg.URLs) == 0 || !c.BindPasswordEncrypted.Valid || c.BindPasswordEncrypted.String == "" {
		return ldapauth.Directory{}, errors.New("falta configurar el servidor y la cuenta de servicio de LDAP")
	}
	if cfg.BindPassword, err = box.Decrypt(c.BindPasswordEncrypted.String); err != nil {
		return ldapauth.Directory{}, errors.New("no se pudo descifrar la contraseña de la cuenta de servicio: vuelve a escribirla")
	}
	return ldapauth.Directory{Config: cfg, Dial: dial}, nil
}

type ldapConfigDTO struct {
	// Enabled: el ingreso con el dominio está prendido (system_features.ldap).
	Enabled bool   `json:"enabled"`
	Flavor  string `json:"flavor"`
	// URL: los servidores, uno por línea.
	URL             string `json:"url"`
	VerifyTLS       bool   `json:"verifyTls"`
	CAPEM           string `json:"caPem"`
	BindDN          string `json:"bindDn"`
	HasBindPassword bool   `json:"hasBindPassword"`
	BaseDN          string `json:"baseDn"`
	GroupBaseDN     string `json:"groupBaseDn"`
	UserFilter      string `json:"userFilter"`
	UsernameAttr    string `json:"usernameAttr"`
	NameAttr        string `json:"nameAttr"`
	EmailAttr       string `json:"emailAttr"`
	IDAttr          string `json:"idAttr"`
	GroupDN         string `json:"groupDn"`
	TimeoutSeconds  int32  `json:"timeoutSeconds"`
	LocalAdmins     int64  `json:"localAdmins"`
	RequireRule     bool   `json:"requireRule"`
	SyncEnabled     bool   `json:"syncEnabled"`
	// PasswordHelpURL: la página de la organización para la contraseña del dominio.
	PasswordHelpURL string `json:"passwordHelpUrl"`
	// Defaults: lo que usa cada tipo de directorio en los campos vacíos.
	Defaults map[string]ldapauth.Defaults `json:"defaults"`
	// LastTest: la prueba con que se guardó.
	LastTest *ldapTestDTO     `json:"lastTest,omitempty"`
	LastSync *ldapLastSyncDTO `json:"lastSync,omitempty"`
}

type ldapTestDTO struct {
	At time.Time `json:"at"`
	ldapauth.Report
}

type ldapLastSyncDTO struct {
	At time.Time `json:"at"`
	ldapSyncResult
}

// GetConfig es GET /api/ldap/config. La contraseña de servicio nunca sale.
func (h *LdapHandler) GetConfig(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := h.Queries.GetLdapConfig(ctx)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer la configuración de LDAP")
		return
	}
	locals, _ := h.Queries.CountLocalAdmins(ctx)
	d := ldapConfigDTO{Flavor: c.Flavor, URL: c.Url, VerifyTLS: c.VerifyTls, CAPEM: c.CaPem, BindDN: c.BindDn,
		HasBindPassword: c.BindPasswordEncrypted.Valid && c.BindPasswordEncrypted.String != "", BaseDN: c.BaseDn, GroupBaseDN: c.GroupBaseDn,
		UserFilter: c.UserFilter, UsernameAttr: c.UsernameAttr, NameAttr: c.NameAttr, EmailAttr: c.EmailAttr, IDAttr: c.IDAttr,
		GroupDN: c.GroupDn, TimeoutSeconds: c.TimeoutSeconds, LocalAdmins: locals, RequireRule: c.RequireRule, SyncEnabled: c.SyncEnabled,
		PasswordHelpURL: c.PasswordHelpUrl, Defaults: ldapauth.FlavorDefaults, Enabled: featureEnabled(ctx, h.Queries, ldapFeature)}
	if c.LastTestAt.Valid {
		t := ldapTestDTO{}
		_ = json.Unmarshal(c.LastTest, &t)
		t.At = c.LastTestAt.Time
		// Una prueba de antes de los pasos por servidor no se puede mostrar.
		if len(t.Servers) > 0 && len(t.Servers[0].Steps) > 0 {
			d.LastTest = &t
		}
	}
	if c.LastSyncAt.Valid {
		s := ldapLastSyncDTO{}
		_ = json.Unmarshal(c.LastSync, &s)
		s.At = c.LastSyncAt.Time
		d.LastSync = &s
	}
	writeData(w, http.StatusOK, d)
}

type ldapConfigRequest struct {
	Flavor          string `json:"flavor"`
	URL             string `json:"url"`
	VerifyTLS       bool   `json:"verifyTls"`
	CAPEM           string `json:"caPem"`
	BindDN          string `json:"bindDn"`
	BindPassword    string `json:"bindPassword"`
	BaseDN          string `json:"baseDn"`
	GroupBaseDN     string `json:"groupBaseDn"`
	UserFilter      string `json:"userFilter"`
	UsernameAttr    string `json:"usernameAttr"`
	NameAttr        string `json:"nameAttr"`
	EmailAttr       string `json:"emailAttr"`
	IDAttr          string `json:"idAttr"`
	GroupDN         string `json:"groupDn"`
	TimeoutSeconds  int32  `json:"timeoutSeconds"`
	PasswordHelpURL string `json:"passwordHelpUrl"`
	// Force: guardar aunque la prueba falle («Guardar igual», como en Kudawiki).
	Force bool `json:"force"`
}

// draft revisa lo escrito en el formulario: devuelve lo guardado, lo que se
// guardaría y el directorio listo para probarlo. Con ok=false ya respondió.
func (h *LdapHandler) draft(w http.ResponseWriter, r *http.Request) (cur db.LdapConfig, next db.UpdateLdapConfigParams, dir ldapauth.Directory, force bool, ok bool) {
	var req ldapConfigRequest
	bad := func(code, msg string) { problemdetails.Write(w, r, http.StatusBadRequest, code, msg) }
	if err := decodeJSON(w, r, &req); err != nil {
		bad("invalid-payload", "cuerpo de la request inválido")
		return
	}
	cur, err := h.Queries.GetLdapConfig(r.Context())
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer la configuración de LDAP")
		return
	}
	if req.TimeoutSeconds == 0 {
		req.TimeoutSeconds = 8
	}
	if req.TimeoutSeconds < 2 || req.TimeoutSeconds > 60 {
		bad("invalid-payload", "el tiempo de espera va de 2 a 60 segundos")
		return
	}
	if _, known := ldapauth.FlavorDefaults[req.Flavor]; !known {
		bad("invalid-payload", "tipo de directorio inválido")
		return
	}
	trim := strings.TrimSpace
	help := trim(req.PasswordHelpURL)
	if help != "" {
		// Se muestra como enlace en el login: solo https y sin credenciales.
		u, err := url.Parse(help)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(help) > 500 {
			bad("invalid-payload", "la página para la contraseña debe ser una URL https, sin usuario ni contraseña")
			return
		}
	}
	next = db.UpdateLdapConfigParams{Flavor: req.Flavor, Url: strings.Join(strings.Fields(req.URL), "\n"), VerifyTls: req.VerifyTLS, CaPem: trim(req.CAPEM),
		BindDn: trim(req.BindDN), BindPasswordEncrypted: cur.BindPasswordEncrypted, BaseDn: trim(req.BaseDN), GroupBaseDn: trim(req.GroupBaseDN),
		UserFilter: trim(req.UserFilter), UsernameAttr: trim(req.UsernameAttr), NameAttr: trim(req.NameAttr), EmailAttr: trim(req.EmailAttr),
		IDAttr: trim(req.IDAttr), GroupDn: trim(req.GroupDN), TimeoutSeconds: req.TimeoutSeconds, PasswordHelpUrl: help}
	cfg := ldapConfigOf(db.LdapConfig{Flavor: next.Flavor, Url: next.Url, VerifyTls: next.VerifyTls, CaPem: next.CaPem, BindDn: next.BindDn, BaseDn: next.BaseDn,
		GroupBaseDn: next.GroupBaseDn, UserFilter: next.UserFilter, UsernameAttr: next.UsernameAttr, NameAttr: next.NameAttr, EmailAttr: next.EmailAttr,
		IDAttr: next.IDAttr, GroupDn: next.GroupDn, TimeoutSeconds: next.TimeoutSeconds})
	if err := ldapauth.Validate(cfg); err != nil {
		bad("invalid-ldap-config", err.Error())
		return
	}
	if req.BindPassword != "" {
		enc, err := h.Crypto.Encrypt(req.BindPassword)
		if err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo cifrar la contraseña de la cuenta de servicio")
			return
		}
		cfg.BindPassword, next.BindPasswordEncrypted = req.BindPassword, pgtype.Text{String: enc, Valid: true}
		return cur, next, ldapauth.Directory{Config: cfg, Dial: h.Dial}, req.Force, true
	}
	// La guardada solo viaja a los servidores ya guardados y con las mismas
	// garantías: si no, apuntando a otro equipo se podría sacar.
	saved := strings.Fields(cur.Url)
	if slices.ContainsFunc(cfg.URLs, func(u string) bool { return !slices.Contains(saved, u) }) || (cur.VerifyTls && !cfg.VerifyTLS) {
		bad("password-required", "cambiaste un servidor o la revisión del certificado: vuelve a escribir la contraseña de la cuenta de servicio")
		return
	}
	if cfg.BindPassword, err = h.Crypto.Decrypt(cur.BindPasswordEncrypted.String); err != nil || cfg.BindPassword == "" {
		bad("password-required", "escribe la contraseña de la cuenta de servicio")
		return
	}
	return cur, next, ldapauth.Directory{Config: cfg, Dial: h.Dial}, req.Force, true
}

// PutConfig es PUT /api/ldap/config: guarda una conexión que funciona o, con
// force, una que no (queda registrado). Una contraseña de servicio vacía
// conserva la guardada.
func (h *LdapHandler) PutConfig(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cur, next, dir, force, ok := h.draft(w, r)
	if !ok {
		return
	}
	// Las reglas y las cuentas se reconocen por ese identificador.
	idChanged := !strings.EqualFold(ldapConfigOf(cur).IDAttr, dir.Config.IDAttr)
	if idChanged {
		rules, err := h.Queries.ListLdapRules(ctx)
		if err != nil || len(rules) > 0 {
			problemdetails.Write(w, r, http.StatusConflict, "rules-exist", "quita las reglas antes de cambiar el tipo de directorio o el identificador fijo: se guardaron con el de ahora")
			return
		}
	}
	report := dir.Check()
	if !report.OK && !force {
		problemdetails.Write(w, r, http.StatusBadRequest, "ldap-test-failed", "la conexión no funciona así como está: no se guardó")
		return
	}
	if err := h.Queries.UpdateLdapConfig(ctx, next); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar la configuración de LDAP")
		return
	}
	raw, _ := json.Marshal(report)
	logged("RecordLdapTest", h.Queries.RecordLdapTest(ctx, db.RecordLdapTestParams{Ok: pgtype.Bool{Bool: report.OK, Valid: true}, Result: raw}))
	if idChanged {
		logged("ForgetLdapGuids", h.Queries.ForgetLdapGuids(ctx))
	}
	h.AuditLog.Log(ctx, "config.ldap.update", audit.LevelWarn, audit.Success(), map[string]any{
		"flavor": next.Flavor, "url": next.Url, "verifyTls": next.VerifyTls, "baseDn": next.BaseDn, "groupBaseDn": next.GroupBaseDn, "groupDn": next.GroupDn,
		"bindDn": next.BindDn, "bindPasswordChanged": next.BindPasswordEncrypted != cur.BindPasswordEncrypted, "testOk": report.OK, "forced": force && !report.OK,
	})
	h.GetConfig(w, r)
}

// Test es POST /api/ldap/test: prueba lo que está escrito, sin guardarlo.
func (h *LdapHandler) Test(w http.ResponseWriter, r *http.Request) {
	_, _, dir, _, ok := h.draft(w, r)
	if !ok {
		return
	}
	report := dir.Check()
	outcome := audit.Success()
	if !report.OK {
		outcome = audit.Failure("la conexión no funciona")
	}
	h.AuditLog.Log(r.Context(), "config.ldap.test", audit.LevelInfo, outcome, map[string]any{"url": strings.Join(dir.Config.URLs, " ")})
	writeData(w, http.StatusOK, ldapTestDTO{At: time.Now(), Report: report})
}

// Password es GET /api/ldap/password: la contraseña de servicio guardada, para
// el ojo del formulario (como en Kudawiki). Solo el super admin, y queda en la
// auditoría cada vez que alguien la mira.
func (h *LdapHandler) Password(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := h.Queries.GetLdapConfig(ctx)
	if err != nil || !c.BindPasswordEncrypted.Valid || c.BindPasswordEncrypted.String == "" {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "no hay contraseña de servicio guardada")
		return
	}
	pass, err := h.Crypto.Decrypt(c.BindPasswordEncrypted.String)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo descifrar la contraseña de la cuenta de servicio: vuelve a escribirla")
		return
	}
	h.AuditLog.Log(ctx, "config.ldap.password.reveal", audit.LevelWarn, audit.Success(), map[string]any{"bindDn": c.BindDn})
	w.Header().Set("Cache-Control", "no-store")
	writeData(w, http.StatusOK, map[string]string{"password": pass})
}
