package handler

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/auth"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/ldapauth"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/ratelimit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/jackc/pgx/v5/pgtype"
)

// Ingreso con la cuenta del dominio (spec/20, decisiones del dueño
// 2026-10-26). Reglas:
//   - El directorio dice si la contraseña es la de esa persona y, con reglas
//     (ldap_rules.go), de qué departamento es. Rol, nivel y jefatura son de
//     la Bitácora.
//   - Una cuenta que el admin creó antes se reconoce sola (por su identidad ya
//     vinculada, por lo que se tipeó, por el usuario o por el correo del
//     directorio) y desde ahí vale la contraseña del dominio, no la local.
//   - Quien entra por primera vez sin cuenta la recibe: rol user, sin áreas,
//     nombre y correo del directorio; a los admins les llega un aviso.
//   - Una cuenta «solo local» nunca se vincula (el admin de emergencia).
//   - El admin de .env entra con su contraseña de la Bitácora o con la del
//     dominio (dueño, 2026-12-15), y nunca queda vinculado.
//   - Si el directorio no responde, una cuenta que todavía no se vinculó
//     entra con su contraseña local; una ya vinculada, con la última del
//     dominio que el directorio aceptó, por offlineLoginWindow.

const (
	authSourceAuto  = "auto"
	authSourceLDAP  = "ldap"
	authSourceLocal = "local"
	// authSourceBoth: administrador que entra con la contraseña de la Bitácora o con la del
	// dominio, la que sirva; nunca se vincula.
	authSourceBoth = "both"
)

// offlineLoginWindow: cuánto sirve la última contraseña aceptada por el
// directorio mientras no responde. Con límite porque, caído, no puede avisar
// que a la persona la dieron de baja.
const offlineLoginWindow = 30 * 24 * time.Hour

// offlineMatch: es la última contraseña del dominio que el directorio aceptó.
func offlineMatch(u db.User, password string) bool {
	return u.AuthSource == authSourceLDAP && u.LdapPasswordHash.Valid &&
		time.Since(u.LdapPasswordVerifiedAt.Time) < offlineLoginWindow &&
		auth.CheckPassword(u.LdapPasswordHash.String, password) == nil
}

// offlineLogin decide el ingreso de una cuenta vinculada con el directorio caído.
func (h *AuthHandler) offlineLogin(ctx context.Context, user db.User, password string) (db.User, bool, *loginFailure) {
	if !offlineMatch(user, password) {
		fail := *directoryDown
		fail.count = true // si no, con el directorio caído se podría probar sin límite
		return db.User{}, false, &fail
	}
	h.AuditLog.Log(ctx, "auth.ldap.offline", audit.LevelWarn, audit.Success(), map[string]any{"username": user.Username})
	return user, true, nil
}

// rememberPassword guarda el hash de la contraseña que el directorio aceptó.
func (h *AuthHandler) rememberPassword(ctx context.Context, u db.User, password string) {
	hash, err := auth.HashPassword(password)
	if err == nil {
		err = h.Queries.SaveLdapPassword(ctx, db.SaveLdapPasswordParams{ID: u.ID, Hash: pgtype.Text{String: hash, Valid: true}})
	}
	if err != nil {
		h.AuditLog.Log(ctx, "auth.ldap.remember", audit.LevelWarn, audit.Failure(err.Error()), map[string]any{"username": u.Username})
	}
}

// isDualAccount: la cuenta acepta la contraseña de la Bitácora y la del dominio (el admin de
// .env y los marcados «both»).
func isDualAccount(u db.User) bool {
	return isEnvAdmin(u) || u.IsSuperAdmin || u.AuthSource == authSourceBoth
}

// CanManageLDAP: quién ve y configura el directorio: los super admin y la cuenta
// de arranque. Mientras no haya ningún super admin activo, cualquier admin
// (si no, una instalación existente se quedaría sin poder tocar el LDAP).
func CanManageLDAP(ctx context.Context, q *db.Queries, u db.User) bool {
	if u.Role != db.UserRoleAdmin {
		return false
	}
	if u.IsSuperAdmin || isEnvAdmin(u) {
		return true
	}
	n, err := q.CountSuperAdmins(ctx)
	return err == nil && n == 0
}

// isEnvAdmin: el administrador definido en .env (BOOTSTRAP_ADMIN_USERNAME).
func isEnvAdmin(u db.User) bool {
	return u.Role == db.UserRoleAdmin && u.Username != "" && u.Username == envAdminUsername()
}

func envAdminUsername() string { return strings.TrimSpace(os.Getenv("BOOTSTRAP_ADMIN_USERNAME")) }

// loginFailure: el ingreso se corta con este problema. count: cuenta
// como fallo para la pausa.
type loginFailure struct {
	status       int
	code, detail string
	reason       string
	count        bool
}

func credentialsFailure(reason string) *loginFailure {
	return &loginFailure{http.StatusUnauthorized, "invalid-credentials", "credenciales inválidas", reason, true}
}

var directoryDown = &loginFailure{http.StatusServiceUnavailable, "directory-unavailable",
	"no se pudo consultar el directorio del dominio; prueba de nuevo en un momento o avisa a un administrador", "directorio no disponible", false}

// maxDirectoryAttempts: menos que el bloqueo habitual de un dominio (5), para
// que fallar acá no le bloquee la cuenta del equipo a la persona.
const maxDirectoryAttempts = 4

// ldapThrottle cuenta los fallos por persona en la misma tabla que el límite
// por IP, así vale para todos los servidores de la Bitácora.
type ldapThrottle struct {
	ctx     context.Context
	limiter *ratelimit.LoginLimiter
}

func throttleKey(dn string) string { return "ldap:" + strings.ToLower(dn) }

func (t ldapThrottle) Take(dn string) bool {
	blocked, _, err := t.limiter.RegisterAttempt(t.ctx, throttleKey(dn))
	return err != nil || !blocked
}
func (t ldapThrottle) Refund(dn string) { _ = t.limiter.Refund(t.ctx, throttleKey(dn)) }
func (t ldapThrottle) Reset(dn string)  { _ = t.limiter.Store.Reset(t.ctx, throttleKey(dn)) }

// directory arma el directorio para validar contraseñas, con su límite de intentos.
func (h *AuthHandler) directory(ctx context.Context) (ldapauth.Directory, error) {
	dir, err := ldapDirectory(ctx, h.Queries, h.Crypto, h.LdapDial)
	if err == nil && h.LoginLimiter != nil {
		l := *h.LoginLimiter
		l.MaxAttempts = maxDirectoryAttempts
		dir.Throttle = ldapThrottle{ctx, &l}
	}
	return dir, err
}

// directoryLogin decide el ingreso de quien no es «solo local» con LDAP
// encendido. ok=false y fail=nil: no está en el directorio (o no responde y
// la cuenta no está vinculada), sigue con la contraseña local.
func (h *AuthHandler) directoryLogin(ctx context.Context, login, password string, found bool, user db.User) (db.User, bool, *loginFailure) {
	linked := found && user.AuthSource == authSourceLDAP
	cfg, cfgErr := h.Queries.GetLdapConfig(ctx)
	rules, rulesErr := h.Queries.ListLdapRules(ctx)
	if cfgErr != nil || rulesErr != nil {
		return db.User{}, false, &loginFailure{http.StatusInternalServerError, "internal-error", "no se pudo leer la configuración del dominio", "error al leer LDAP", false}
	}
	dir, err := h.directory(ctx)
	if err != nil {
		if linked {
			return h.offlineLogin(ctx, user, password)
		}
		return db.User{}, false, nil
	}
	entry, groups, err := dir.AuthenticateWithGroups(login, password)
	var down *ldapauth.UnavailableError
	switch {
	case err == nil:
	case errors.Is(err, ldapauth.ErrNotFound):
		if linked {
			logged("ForgetLdapPassword", h.Queries.ForgetLdapPassword(ctx, user.ID))
			return db.User{}, false, credentialsFailure("ya no está en el directorio o salió del grupo permitido")
		}
		return db.User{}, false, nil
	case errors.Is(err, ldapauth.ErrInvalidCredentials):
		// La guardada ya no vale allá (la cambió o deshabilitaron la cuenta).
		if linked && offlineMatch(user, password) {
			logged("ForgetLdapPassword", h.Queries.ForgetLdapPassword(ctx, user.ID))
		}
		return db.User{}, false, credentialsFailure("contraseña del dominio incorrecta")
	case errors.Is(err, ldapauth.ErrPasswordExpired):
		return db.User{}, false, &loginFailure{http.StatusUnauthorized, "directory-password-expired",
			"tu contraseña del dominio venció o tienes que cambiarla: cámbiala en tu equipo y vuelve a entrar", "contraseña del dominio vencida", false}
	case errors.Is(err, ldapauth.ErrThrottled):
		return db.User{}, false, &loginFailure{http.StatusTooManyRequests, "directory-throttled",
			"demasiados intentos seguidos: espera 15 minutos antes de probar otra vez, así no se bloquea tu cuenta del dominio", "límite de intentos contra el directorio", false}
	case errors.Is(err, ldapauth.ErrAmbiguous):
		return db.User{}, false, credentialsFailure("el filtro de LDAP encuentra a más de una persona")
	case errors.As(err, &down):
		h.AuditLog.Log(ctx, "auth.ldap.unavailable", audit.LevelWarn, audit.Failure(err.Error()), map[string]any{"username": login})
		if linked {
			return h.offlineLogin(ctx, user, password)
		}
		if found {
			return db.User{}, false, nil
		}
		return db.User{}, false, directoryDown
	default:
		return db.User{}, false, directoryDown
	}

	target, ok := h.matchDirectoryAccount(ctx, entry, found, user)
	// Por usuario y no por correo: el correo del directorio lo puede editar más gente.
	if ok && isDualAccount(target) && strings.EqualFold(entry.Username, target.Username) {
		return target, true, nil
	}
	if ok && target.AuthSource == authSourceLocal {
		return db.User{}, false, credentialsFailure("la cuenta que coincide con el directorio es solo local")
	}
	if ok && !sameDirectoryPerson(target, entry) {
		return db.User{}, false, credentialsFailure("la cuenta está vinculada a otra persona del directorio")
	}
	if groups == nil && (cfg.RequireRule || len(rules) > 0) {
		h.AuditLog.Log(ctx, "auth.ldap.groups", audit.LevelWarn, audit.Failure("no se pudieron leer los grupos"), map[string]any{"username": login})
		if cfg.RequireRule {
			return db.User{}, false, directoryDown
		}
	}
	rule := matchLdapRule(rules, groups, target.LdapDepartmentID)
	if cfg.RequireRule && rule == nil {
		if ok && target.AuthSource != authSourceLDAP {
			return db.User{}, false, nil // como si no estuviera en el directorio: vale la local
		}
		return db.User{}, false, &loginFailure{http.StatusForbidden, "directory-not-allowed",
			"tu cuenta del dominio no tiene acceso a la Bitácora; pídeselo a un administrador", "ningún grupo con regla", false}
	}
	if !ok {
		created, fail := h.createDirectoryAccount(ctx, entry, login)
		if fail != nil {
			return db.User{}, false, fail
		}
		h.rememberPassword(ctx, created, password)
		if rule == nil {
			h.noticeWithoutRule(ctx, created)
			return created, true, nil
		}
		return h.withRule(ctx, created, rule), true, nil
	}
	if target.AuthSource != authSourceLDAP {
		linkedUser, err := h.Queries.LinkUserToLdap(ctx, db.LinkUserToLdapParams{ID: target.ID, Dn: pgtype.Text{String: entry.DN, Valid: true}, Guid: directoryGUID(entry)})
		if err != nil {
			return db.User{}, false, &loginFailure{http.StatusInternalServerError, "internal-error", "no se pudo vincular la cuenta con el dominio", "error al vincular", false}
		}
		h.AuditLog.Log(ctx, "auth.ldap.link", audit.LevelInfo, audit.Success(), map[string]any{"username": linkedUser.Username, "dn": entry.DN})
		target = linkedUser
	} else {
		h.refreshIdentity(ctx, target, entry)
	}
	h.rememberPassword(ctx, target, password)
	return h.withRule(ctx, target, rule), true, nil
}

// directoryGUID es su identidad fija, para guardarla.
func directoryGUID(e ldapauth.Entry) pgtype.Text {
	return pgtype.Text{String: e.ID, Valid: e.ID != ""}
}

// sameDirectoryPerson: la cuenta no está vinculada a otra persona. Manda la
// identidad fija: en el dominio alguien nuevo puede recibir el DN de otro que se fue.
func sameDirectoryPerson(u db.User, e ldapauth.Entry) bool {
	if u.LdapGuid.Valid && e.ID != "" {
		return u.LdapGuid.String == e.ID
	}
	return !u.LdapDn.Valid || strings.EqualFold(u.LdapDn.String, e.DN)
}

// refreshIdentity guarda el DN nuevo si la movieron en el directorio.
func (h *AuthHandler) refreshIdentity(ctx context.Context, u db.User, e ldapauth.Entry) {
	if u.LdapDn.String != e.DN || (e.ID != "" && !u.LdapGuid.Valid) {
		logged("RefreshLdapIdentity", h.Queries.RefreshLdapIdentity(ctx, db.RefreshLdapIdentityParams{ID: u.ID, Dn: pgtype.Text{String: e.DN, Valid: true}, Guid: directoryGUID(e)}))
	}
}

// matchDirectoryAccount busca la cuenta de la Bitácora de esa persona: la
// ya vinculada a ella, la que coincide con lo tipeado, y si no, la que
// tiene su usuario o su correo del directorio.
func (h *AuthHandler) matchDirectoryAccount(ctx context.Context, e ldapauth.Entry, found bool, user db.User) (db.User, bool) {
	if found && user.AuthSource == authSourceBoth && strings.EqualFold(e.Username, user.Username) {
		return user, true
	}
	if name := envAdminUsername(); name != "" && strings.EqualFold(e.Username, name) {
		if u, err := h.Queries.GetUserByUsername(ctx, name); err == nil && isEnvAdmin(u) {
			return u, true
		}
	}
	if u, err := h.Queries.GetUserByLdapIdentity(ctx, db.GetUserByLdapIdentityParams{Guid: directoryGUID(e), Dn: e.DN}); err == nil {
		return u, true
	}
	if found {
		return user, true
	}
	for _, key := range []string{e.Username, e.Email} {
		if key == "" {
			continue
		}
		u, err := h.Queries.GetUserForLogin(ctx, key)
		// Una cuenta admin solo se toma por su mismo usuario, nunca por el
		// correo: el atributo mail del directorio lo pueden editar más personas
		// que la contraseña (S-40).
		if err == nil && (string(u.Role) != "admin" || strings.EqualFold(u.Username, e.Username)) {
			return u, true
		}
	}
	return db.User{}, false
}

// createDirectoryAccount crea la cuenta de quien entra por primera vez:
// rol user, sin áreas, con nombre y correo del directorio (solo esta vez).
func (h *AuthHandler) createDirectoryAccount(ctx context.Context, e ldapauth.Entry, login string) (db.User, *loginFailure) {
	if e.Email == "" {
		return db.User{}, &loginFailure{http.StatusUnauthorized, "directory-no-email",
			"tu cuenta del dominio no tiene correo; pide a un administrador que te cree la cuenta en la Bitácora", "sin correo en el directorio", false}
	}
	username := e.Username
	if username == "" {
		username = ldapauth.CleanLogin(login)
	}
	// Nadie conoce esta contraseña: la cuenta entra con la del dominio.
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return db.User{}, &loginFailure{http.StatusInternalServerError, "internal-error", "no se pudo crear la cuenta", "error al crear", false}
	}
	hash, err := auth.HashPassword(hex.EncodeToString(raw))
	if err != nil {
		return db.User{}, &loginFailure{http.StatusInternalServerError, "internal-error", "no se pudo crear la cuenta", "error al crear", false}
	}
	u, err := h.Queries.CreateLdapUser(ctx, db.CreateLdapUserParams{Username: username, Email: e.Email,
		FullName: pgtype.Text{String: e.Name, Valid: e.Name != ""}, PasswordHash: hash, Dn: pgtype.Text{String: e.DN, Valid: true}, Guid: directoryGUID(e)})
	if err != nil {
		return db.User{}, &loginFailure{http.StatusConflict, "duplicate-user",
			"ya existe una cuenta con ese usuario o correo; pide a un administrador que la revise", "usuario o correo ya usado por otra cuenta", false}
	}
	h.AuditLog.Log(ctx, "users.create", audit.LevelInfo, audit.Success(), map[string]any{"username": u.Username, "role": string(u.Role), "source": authSourceLDAP})
	return u, nil
}

// noticeWithoutRule avisa a los admins que alguien entró y ninguna regla dice
// de qué departamento es.
func (h *AuthHandler) noticeWithoutRule(ctx context.Context, u db.User) {
	if admins, err := h.Queries.ListAdminUserIDs(ctx); err == nil {
		h.Notify.Send(ctx, admins, NotifMsg{Kind: NotifLdapUser, Title: "Cuenta nueva del dominio sin áreas: " + displayName(u),
			Body: "Entró por primera vez con su cuenta del dominio. Asígnale áreas en Usuarios y grupos.", Link: "/admin?section=access"})
	}
}

// domainManaged: la contraseña de esta cuenta es la del dominio. Con LDAP
// apagado, una cuenta vinculada vuelve a usar (y recuperar) la local.
func domainManaged(ctx context.Context, q *db.Queries, u db.User) bool {
	return u.AuthSource == authSourceLDAP && !isDualAccount(u) && featureEnabled(ctx, q, ldapFeature)
}

// ldapPasswordHelpURL es la página de la organización para la contraseña del
// dominio; vacía si no hay o si el ingreso por el dominio está apagado.
func ldapPasswordHelpURL(ctx context.Context, q *db.Queries) string {
	if !featureEnabled(ctx, q, ldapFeature) {
		return ""
	}
	c, err := q.GetLdapConfig(ctx)
	if err != nil {
		return ""
	}
	return c.PasswordHelpUrl
}

// passwordMatches valida la contraseña de alguien con sesión: la del dominio
// si su cuenta está vinculada, si no la local; el admin de .env, cualquiera de las dos.
func (h *AuthHandler) passwordMatches(ctx context.Context, u db.User, password string) bool {
	if !domainManaged(ctx, h.Queries, u) {
		if auth.CheckPassword(u.PasswordHash, password) == nil {
			return true
		}
		if !isDualAccount(u) || !featureEnabled(ctx, h.Queries, ldapFeature) {
			return false
		}
		dir, err := h.directory(ctx)
		if err != nil {
			return false
		}
		entry, err := dir.Authenticate(u.Username, password)
		return err == nil && strings.EqualFold(entry.Username, u.Username)
	}
	dir, err := h.directory(ctx)
	if err == nil {
		err = dir.VerifyDN(u.LdapDn.String, password)
	}
	var down *ldapauth.UnavailableError
	return err == nil || errors.As(err, &down) && offlineMatch(u, password)
}
