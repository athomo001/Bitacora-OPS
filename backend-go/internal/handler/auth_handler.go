package handler

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/branding"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/mailtpl"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/auth"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/crypto"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/ldapauth"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/ratelimit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	accountLockThreshold = 5
	accountLockDuration  = 15 * time.Minute
	accessTokenTTL       = 8 * time.Hour
	mfaPendingTokenTTL   = 5 * time.Minute
	resetTokenTTL        = 5 * time.Minute // spec/03-esquema-db.sql: recortado del legacy (1h -> 5min, "C5")
)

// AuthHandler cubre /api/auth/* y las rutas de perfil propio
// (spec/04-contratos-api.md sección Auth).
type AuthHandler struct {
	Queries       *db.Queries
	JWT           *auth.JWTIssuer
	Crypto        *crypto.Box
	LoginLimiter  *ratelimit.LoginLimiter
	AuditLog      *audit.Logger
	PublicBaseURL string
	// Notify avisa a los admins de una cuenta nueva del dominio (spec/20).
	Notify *Notifier
	// LdapDial abre la conexión con el directorio (nil = la real; en las
	// pruebas, un directorio falso).
	LdapDial func(ldapauth.Config, string) (ldapauth.Conn, error)
	// Pool: ubicar a alguien según una regla del dominio cambia varias tablas.
	Pool interface {
		Begin(ctx context.Context) (pgx.Tx, error)
	}
	// directoryHelpSent: cuándo se mandó el último aviso de contraseña del
	// dominio a cada cuenta, para no llenarle el buzón (user ID → time.Time).
	directoryHelpSent sync.Map
}

// unknownUserHash es un hash cualquiera del mismo costo que los reales.
var unknownUserHash = sync.OnceValue(func() string {
	hash, _ := auth.HashPassword("usuario-inexistente")
	return hash
})

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	// Privacy lo manda la pantalla de ingreso; sin él (un script) no se exige.
	Privacy *struct {
		Version  string `json:"version"`
		Accepted bool   `json:"accepted"`
	} `json:"privacy"`
}

var privacyVersionFormat = regexp.MustCompile(`^\d{4}-\d{2}$`)

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req loginRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	if req.Privacy != nil && !privacyVersionFormat.MatchString(req.Privacy.Version) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "versión del aviso de privacidad inválida")
		return
	}

	ip := ""
	if meta, ok := audit.RequestMetaFromContext(ctx); ok {
		ip = meta.IP
	}
	if h.LoginLimiter != nil {
		blocked, retryAfter, err := h.LoginLimiter.RegisterAttempt(ctx, ip)
		if err == nil && blocked {
			h.AuditLog.Log(ctx, "auth.login.fail", audit.LevelWarn, audit.Failure("rate limit por IP"), map[string]any{"username": req.Username})
			problemdetails.WriteRateLimited(w, r, int(retryAfter.Seconds()), "demasiados intentos de login desde esta IP, espera unos minutos")
			return
		}
	}

	login := ldapauth.CleanLogin(req.Username) // también EMPRESA\usuario
	user, err := h.Queries.GetUserForLogin(ctx, login)
	found := err == nil
	// Con fallos seguidos espera la persona desde esa red, exista o no el
	// usuario: así la respuesta no dice qué cuentas hay.
	pauseKey := "login:" + strings.ToLower(login) + "|" + ip
	if found {
		pauseKey = "login:" + user.ID.String() + "|" + ip
	}
	if wait := h.LoginLimiter.Pause(ctx, pauseKey); wait > 0 {
		h.AuditLog.Log(ctx, "auth.login.fail", audit.LevelWarn, audit.Failure("pausa por intentos fallidos"), map[string]any{"username": req.Username})
		problemdetails.WriteRateLimited(w, r, int(wait.Seconds())+1, "demasiados intentos seguidos, espera un momento antes de probar otra vez")
		return
	}
	// Inactiva se corta antes de preguntarle al directorio: los intentos no
	// llegan al AD (que tiene su propio bloqueo).
	if found && h.rejectInactive(w, r, user, req.Username, pauseKey) {
		return
	}

	// Cuenta del dominio (spec/20): con LDAP encendido, todo lo que no es
	// «solo local» pasa primero por el directorio. El admin de .env, al
	// revés: primero su contraseña de la Bitácora, y si no es esa, el dominio.
	viaDirectory := false
	askDirectory := !found || user.AuthSource != authSourceLocal
	if found && isDualAccount(user) {
		askDirectory = auth.CheckPassword(user.PasswordHash, req.Password) != nil
	}
	if askDirectory && featureEnabled(ctx, h.Queries, ldapFeature) {
		dirUser, ok, fail := h.directoryLogin(ctx, login, req.Password, found, user)
		if fail != nil {
			if fail.count {
				logged("RegisterLoginFailure", h.LoginLimiter.Fail(ctx, pauseKey))
			}
			h.AuditLog.Log(ctx, "auth.login.fail", audit.LevelWarn, audit.Failure(fail.reason), map[string]any{"username": req.Username, "source": authSourceLDAP})
			problemdetails.Write(w, r, fail.status, fail.code, fail.detail)
			return
		}
		if ok {
			// La cuenta reconocida puede no ser la que se buscó por lo tipeado.
			if dirUser.ID != user.ID && h.rejectInactive(w, r, dirUser, req.Username, pauseKey) {
				return
			}
			user, found, viaDirectory = dirUser, true, true
		}
	}

	if !found {
		// Mismo trabajo que con un usuario real: si no, el tiempo de respuesta
		// dice qué usuarios existen.
		_ = auth.CheckPassword(unknownUserHash(), req.Password)
		logged("RegisterLoginFailure", h.LoginLimiter.Fail(ctx, pauseKey))
		h.AuditLog.Log(ctx, "auth.login.fail", audit.LevelWarn, audit.Failure("usuario inexistente"), map[string]any{"username": req.Username})
		problemdetails.Write(w, r, http.StatusUnauthorized, "invalid-credentials", "credenciales inválidas")
		return
	}

	if !viaDirectory {
		if err := auth.CheckPassword(user.PasswordHash, req.Password); err != nil {
			logged("RegisterLoginFailure", h.LoginLimiter.Fail(ctx, pauseKey))
			h.AuditLog.Log(ctx, "auth.login.fail", audit.LevelWarn, audit.Failure("contraseña incorrecta"), map[string]any{"username": req.Username})
			problemdetails.Write(w, r, http.StatusUnauthorized, "invalid-credentials", "credenciales inválidas")
			return
		}
	}

	// Contraseña correcta: limpiar intentos fallidos y, si el hash viene del
	// legacy (costo < 12), re-hashearlo transparentemente.
	if h.LoginLimiter != nil {
		_ = h.LoginLimiter.Refund(ctx, ip)
	}
	logged("ForgetLoginFailures", h.LoginLimiter.Forget(ctx, pauseKey))
	if req.Privacy != nil && !h.privacyAccepted(w, r, user, req.Privacy.Version, req.Privacy.Accepted) {
		return
	}
	logged("TouchLastLogin", h.Queries.TouchLastLogin(ctx, user.ID))
	if !viaDirectory && auth.NeedsRehash(user.PasswordHash) {
		if newHash, err := auth.HashPassword(req.Password); err == nil {
			logged("RehashPassword", h.Queries.RehashPassword(ctx, db.RehashPasswordParams{ID: user.ID, PasswordHash: newHash}))
		}
	}

	if user.MfaEnabled {
		tempToken, err := h.JWT.Issue(auth.Claims{UserID: user.ID, Username: user.Username, Role: string(user.Role), Purpose: auth.PurposeMFAPending}, mfaPendingTokenTTL)
		if err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo iniciar el segundo factor")
			return
		}
		h.AuditLog.Log(ctx, "auth.login.mfa_required", audit.LevelInfo, audit.Success(), map[string]any{"username": user.Username})
		writeData(w, http.StatusOK, map[string]any{"tempToken": tempToken, "mfaPending": true})
		return
	}

	token, err := h.JWT.Issue(auth.Claims{UserID: user.ID, Username: user.Username, Role: string(user.Role)}, accessTokenTTL)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo emitir el token")
		return
	}
	h.AuditLog.Log(ctx, "auth.login.success", audit.LevelInfo, audit.Success(), map[string]any{"username": user.Username})
	writeData(w, http.StatusOK, map[string]any{"token": token, "mustChangePassword": user.MustChangePassword})
}

// privacyAccepted deja constancia de quién aceptó qué versión del aviso de
// privacidad. Sin aceptación ahora ni antes (por ejemplo, en un equipo
// compartido donde ya la aceptó otra persona) no hay ingreso: la pantalla la pide.
func (h *AuthHandler) privacyAccepted(w http.ResponseWriter, r *http.Request, user db.User, version string, accepted bool) bool {
	ctx := r.Context()
	if !accepted {
		has, err := h.Queries.HasAcceptedPrivacy(ctx, db.HasAcceptedPrivacyParams{UserID: user.ID, Version: version})
		if err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo revisar el aviso de privacidad")
		} else if !has {
			problemdetails.Write(w, r, http.StatusPreconditionRequired, "privacy-required", "falta aceptar el aviso de privacidad")
		}
		return err == nil && has
	}
	n, err := h.Queries.AcceptPrivacy(ctx, db.AcceptPrivacyParams{UserID: user.ID, Version: version})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar la aceptación del aviso de privacidad")
		return false
	}
	if n == 1 {
		h.AuditLog.Log(ctx, "auth.privacy.accepted", audit.LevelInfo, audit.Success(), map[string]any{"username": user.Username, "version": version})
	}
	return true
}

// rejectInactive corta el ingreso de una cuenta inactiva, con la misma demora y
// la misma pausa que una contraseña mala.
func (h *AuthHandler) rejectInactive(w http.ResponseWriter, r *http.Request, user db.User, typed, pauseKey string) bool {
	if user.Active {
		return false
	}
	_ = auth.CheckPassword(unknownUserHash(), typed)
	logged("RegisterLoginFailure", h.LoginLimiter.Fail(r.Context(), pauseKey))
	h.AuditLog.Log(r.Context(), "auth.login.fail", audit.LevelWarn, audit.Failure("cuenta inactiva"), map[string]any{"username": typed})
	problemdetails.Write(w, r, http.StatusUnauthorized, "invalid-credentials", "credenciales inválidas")
	return true
}

type mfaAuthenticateRequest struct {
	TempToken string `json:"tempToken"`
	Code      string `json:"code"`
}

func (h *AuthHandler) MFAAuthenticate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req mfaAuthenticateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}

	claims, err := h.JWT.Verify(req.TempToken)
	if err != nil || claims.Purpose != auth.PurposeMFAPending {
		problemdetails.Write(w, r, http.StatusUnauthorized, "invalid-token", "código inválido o expirado")
		return
	}

	user, err := h.Queries.GetUserByID(ctx, claims.UserID)
	if err != nil || !user.MfaSecretEncrypted.Valid {
		problemdetails.Write(w, r, http.StatusUnauthorized, "invalid-token", "código inválido o expirado")
		return
	}
	if !user.Active {
		problemdetails.Write(w, r, http.StatusUnauthorized, "invalid-token", "código inválido o expirado")
		return
	}
	// 6 dígitos se adivinan: el intento se cuenta antes de revisar el código y
	// al quinto se bloquea la cuenta desde cualquier red (llegar acá ya exige la
	// contraseña). Sin fila = bloqueada.
	attempts, err := h.Queries.ReserveMfaAttempt(ctx, db.ReserveMfaAttemptParams{
		ID:        user.ID,
		Threshold: accountLockThreshold,
		LockUntil: pgtype.Timestamptz{Time: time.Now().Add(accountLockDuration), Valid: true},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		h.AuditLog.Log(ctx, "auth.mfa.fail", audit.LevelWarn, audit.Failure("códigos bloqueados"), map[string]any{"username": user.Username})
		problemdetails.Write(w, r, http.StatusLocked, "account-locked", "demasiados códigos malos, prueba en 15 minutos")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo revisar el código")
		return
	}
	secret, err := h.Crypto.Decrypt(user.MfaSecretEncrypted.String)
	step, valid := auth.VerifyTOTPCode(secret, req.Code)
	if err == nil && valid {
		// El mismo código no abre dos sesiones, aunque siga vigente.
		n, claimErr := h.Queries.ClaimMfaStep(ctx, db.ClaimMfaStepParams{ID: user.ID, Step: step})
		valid = claimErr == nil && n == 1
	}
	if err != nil || !valid {
		h.AuditLog.Log(ctx, "auth.mfa.fail", audit.LevelWarn, audit.Failure("código TOTP inválido o ya usado"), map[string]any{"username": user.Username, "failedAttempts": attempts})
		problemdetails.Write(w, r, http.StatusUnauthorized, "invalid-code", "código inválido o expirado")
		return
	}
	logged("ResetFailedLoginAttempts", h.Queries.ResetFailedLoginAttempts(ctx, user.ID))

	token, err := h.JWT.Issue(auth.Claims{UserID: user.ID, Username: user.Username, Role: string(user.Role)}, accessTokenTTL)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo emitir el token")
		return
	}
	h.AuditLog.Log(ctx, "auth.login.success", audit.LevelInfo, audit.Success(), map[string]any{"username": user.Username, "viaMfa": true})
	writeData(w, http.StatusOK, map[string]any{"token": token, "mustChangePassword": user.MustChangePassword})
}

func (h *AuthHandler) MFASetup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, ok := middleware.UserFromContext(ctx)
	if !ok {
		problemdetails.Write(w, r, http.StatusUnauthorized, "missing-token", "no autenticado")
		return
	}
	// Con MFA activo, reemplazar el secreto aquí dejaba el segundo factor en
	// manos de quien tuviera la sesión (sin contraseña): el secreto nuevo
	// quedaba vigente al instante y el dueño de la cuenta perdía el acceso.
	// Para cambiar de dispositivo, primero se desactiva (eso sí pide contraseña).
	dbUser, err := h.Queries.GetUserByID(ctx, user.ID)
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "usuario no encontrado")
		return
	}
	if dbUser.MfaEnabled {
		h.AuditLog.Log(ctx, "auth.mfa.setup", audit.LevelWarn, audit.Failure("MFA ya activo"), nil)
		problemdetails.Write(w, r, http.StatusConflict, "mfa-already-enabled", "MFA ya está activo: desactívalo con tu contraseña antes de configurar otro dispositivo")
		return
	}

	enrollment, err := auth.GenerateTOTPSecret(user.Username, "Bitácora Ops")
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo generar el secreto TOTP")
		return
	}
	encryptedSecret, err := h.Crypto.Encrypt(enrollment.Secret)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo cifrar el secreto TOTP")
		return
	}
	if err := h.Queries.SetMFASecret(ctx, db.SetMFASecretParams{ID: user.ID, MfaSecretEncrypted: pgtype.Text{String: encryptedSecret, Valid: true}}); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar el secreto TOTP")
		return
	}
	h.AuditLog.Log(ctx, "auth.mfa.setup", audit.LevelInfo, audit.Success(), nil)

	writeData(w, http.StatusOK, map[string]any{"qrCodeDataUrl": enrollment.QRCodeDataURL, "secret": enrollment.Secret})
}

type mfaVerifyRequest struct {
	Code string `json:"code"`
}

func (h *AuthHandler) MFAVerify(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, ok := middleware.UserFromContext(ctx)
	if !ok {
		problemdetails.Write(w, r, http.StatusUnauthorized, "missing-token", "no autenticado")
		return
	}
	var req mfaVerifyRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}

	dbUser, err := h.Queries.GetUserByID(ctx, user.ID)
	if err != nil || !dbUser.MfaSecretEncrypted.Valid {
		problemdetails.Write(w, r, http.StatusBadRequest, "mfa-not-setup", "primero llama a /api/auth/mfa/setup")
		return
	}
	secret, err := h.Crypto.Decrypt(dbUser.MfaSecretEncrypted.String)
	if _, valid := auth.VerifyTOTPCode(secret, req.Code); err != nil || !valid {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-code", "código inválido")
		return
	}

	if err := h.Queries.EnableMFA(ctx, user.ID); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo activar MFA")
		return
	}
	h.AuditLog.Log(ctx, "auth.mfa.enabled", audit.LevelInfo, audit.Success(), nil)
	w.WriteHeader(http.StatusOK)
}

type mfaDisableRequest struct {
	Password string `json:"password"`
}

// pausedPasswordCheck frena a quien, con una sesión robada, prueba contraseñas
// sin pausa en las rutas que piden la actual (S-43). Misma pausa que el login.
func (h *AuthHandler) pausedPasswordCheck(w http.ResponseWriter, r *http.Request, key string) bool {
	wait := h.LoginLimiter.Pause(r.Context(), key)
	if wait > 0 {
		problemdetails.WriteRateLimited(w, r, int(wait.Seconds())+1, "demasiados intentos seguidos, espera un momento antes de probar otra vez")
	}
	return wait > 0
}

func (h *AuthHandler) MFADisable(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, ok := middleware.UserFromContext(ctx)
	if !ok {
		problemdetails.Write(w, r, http.StatusUnauthorized, "missing-token", "no autenticado")
		return
	}
	var req mfaDisableRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}

	pwKey := "pwcheck:" + user.ID.String()
	if h.pausedPasswordCheck(w, r, pwKey) {
		return
	}
	dbUser, err := h.Queries.GetUserByID(ctx, user.ID)
	if err != nil || !h.passwordMatches(ctx, dbUser, req.Password) {
		logged("RegisterLoginFailure", h.LoginLimiter.Fail(ctx, pwKey))
		problemdetails.Write(w, r, http.StatusUnauthorized, "invalid-credentials", "contraseña incorrecta")
		return
	}
	logged("ForgetLoginFailures", h.LoginLimiter.Forget(ctx, pwKey))
	if err := h.Queries.DisableMFA(ctx, user.ID); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo desactivar MFA")
		return
	}
	h.AuditLog.Log(ctx, "auth.mfa.disabled", audit.LevelWarn, audit.Success(), nil)
	w.WriteHeader(http.StatusOK)
}

func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, ok := middleware.UserFromContext(ctx)
	if ok {
		if err := h.Queries.DenylistToken(ctx, db.DenylistTokenParams{
			Jti:       user.JTI,
			UserID:    user.ID,
			ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(accessTokenTTL), Valid: true},
		}); err != nil {
			h.AuditLog.Log(ctx, "auth.logout", audit.LevelWarn, audit.Failure("no se pudo anular la sesión"), nil)
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo cerrar la sesión en el servidor")
			return
		}
		h.AuditLog.Log(ctx, "auth.logout", audit.LevelInfo, audit.Success(), nil)
	}
	writeNoContent(w)
}

func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, ok := middleware.UserFromContext(ctx)
	if !ok {
		problemdetails.Write(w, r, http.StatusUnauthorized, "missing-token", "no autenticado")
		return
	}
	dbUser, err := h.Queries.GetUserByID(ctx, user.ID)
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "usuario no encontrado")
		return
	}
	dto := toUserDTO(dbUser)
	dto.LdapAccess = CanManageLDAP(ctx, h.Queries, dbUser)
	writeData(w, http.StatusOK, dto)
}

type updateProfileRequest struct {
	FullName  *string `json:"fullName"`
	Phone     *string `json:"phone"`
	Birthday  *string `json:"birthday"`
	AvatarURL *string `json:"avatarUrl"`
}

func (h *AuthHandler) UpdateMyProfile(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	authUser, ok := middleware.UserFromContext(ctx)
	if !ok {
		problemdetails.Write(w, r, http.StatusUnauthorized, "missing-token", "no autenticado")
		return
	}
	var req updateProfileRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	params := db.UpdateMyProfileParams{ID: authUser.ID}
	if req.FullName != nil {
		params.FullName = pgtype.Text{String: *req.FullName, Valid: true}
	}
	if req.Phone != nil {
		params.Phone = pgtype.Text{String: *req.Phone, Valid: true}
	}
	if req.Birthday != nil {
		parsed, err := time.Parse("2006-01-02", *req.Birthday)
		if err != nil {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "birthday debe tener formato YYYY-MM-DD")
			return
		}
		params.Birthday = pgtype.Date{Time: parsed, Valid: true}
	}
	if req.AvatarURL != nil {
		params.AvatarUrl = pgtype.Text{String: *req.AvatarURL, Valid: true}
	}
	updated, err := h.Queries.UpdateMyProfile(ctx, params)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo actualizar el perfil")
		return
	}
	h.AuditLog.Log(ctx, "users.profile.update", audit.LevelInfo, audit.Success(), nil)
	writeData(w, http.StatusOK, toUserDTO(updated))
}

type changePasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

func (h *AuthHandler) ChangeMyPassword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	authUser, ok := middleware.UserFromContext(ctx)
	if !ok {
		problemdetails.Write(w, r, http.StatusUnauthorized, "missing-token", "no autenticado")
		return
	}
	var req changePasswordRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	if req.NewPassword == "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "newPassword es obligatorio")
		return
	}
	if rejectShortPassword(w, r, h.Queries, req.NewPassword) {
		return
	}

	dbUser, err := h.Queries.GetUserByID(ctx, authUser.ID)
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "usuario no encontrado")
		return
	}
	if domainManaged(ctx, h.Queries, dbUser) {
		problemdetails.Write(w, r, http.StatusConflict, "password-managed-by-directory", "tu contraseña es la del dominio: se cambia allá")
		return
	}

	// currentPassword no se exige si mustChangePassword=true — spec/04-contratos-api.md:
	// "el usuario no debería tener que recordar la temporal que le dieron".
	if !dbUser.MustChangePassword {
		pwKey := "pwcheck:" + authUser.ID.String()
		if h.pausedPasswordCheck(w, r, pwKey) {
			return
		}
		if req.CurrentPassword == "" || auth.CheckPassword(dbUser.PasswordHash, req.CurrentPassword) != nil {
			logged("RegisterLoginFailure", h.LoginLimiter.Fail(ctx, pwKey))
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-current-password", "la contraseña actual no es correcta")
			return
		}
		logged("ForgetLoginFailures", h.LoginLimiter.Forget(ctx, pwKey))
	}

	newHash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo procesar la nueva contraseña")
		return
	}
	if err := h.Queries.UpdateUserPassword(ctx, db.UpdateUserPasswordParams{ID: authUser.ID, PasswordHash: newHash}); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo actualizar la contraseña")
		return
	}

	h.AuditLog.Log(ctx, "auth.password.change", audit.LevelInfo, audit.Success(), nil)
	updated, _ := h.Queries.GetUserByID(ctx, authUser.ID)
	// El cambio cerró todas las sesiones, también esta: sigue con un token nuevo.
	token, err := h.JWT.Issue(auth.Claims{UserID: authUser.ID, Username: authUser.Username, Role: authUser.Role}, accessTokenTTL)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "la contraseña cambió, pero no se pudo renovar la sesión: vuelve a entrar")
		return
	}
	writeData(w, http.StatusOK, map[string]any{"user": toUserDTO(updated), "token": token})
}

type forgotPasswordRequest struct {
	Email string `json:"email"`
}

// ForgotPassword genera un token de reseteo (32 bytes aleatorios, se
// persiste solo su hash SHA-256) y lo envía por correo. Siempre responde
// 202 sin importar si el email existe (spec/04-contratos-api.md:
// "no filtra existencia") — mismo criterio anti-enumeración que el legacy.
func (h *AuthHandler) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req forgotPasswordRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}

	user, err := h.Queries.GetUserByEmail(ctx, req.Email)
	if err != nil || !user.Active {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	// Una cuenta del dominio no tiene contraseña que recuperar acá (spec/20):
	// el correo la manda a la página de su organización.
	if domainManaged(ctx, h.Queries, user) {
		h.sendDirectoryHelp(ctx, user)
		w.WriteHeader(http.StatusAccepted)
		return
	}

	// Sin otro enlace si el vigente salió hace menos de 60 s: evita llenar el buzón y pisar el enlace.
	if e := user.ResetPasswordExpiresAt; e.Valid && e.Time.After(time.Now().Add(resetTokenTTL-time.Minute)) {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	rawToken := make([]byte, 32)
	if _, err := rand.Read(rawToken); err != nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	rawTokenHex := hex.EncodeToString(rawToken)
	tokenHash := sha256.Sum256([]byte(rawTokenHex))
	tokenHashHex := hex.EncodeToString(tokenHash[:])

	if err := h.Queries.SetPasswordResetToken(ctx, db.SetPasswordResetTokenParams{
		ID:                     user.ID,
		ResetPasswordTokenHash: pgtype.Text{String: tokenHashHex, Valid: true},
		ResetPasswordExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(resetTokenTTL), Valid: true},
	}); err != nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	if sender, _, err := buildMailSender(ctx, h.Queries, h.Crypto); err == nil {
		resetURL := h.PublicBaseURL + "/reset-password?token=" + rawTokenHex
		// Plantilla del legacy (buildPasswordRecoveryEmail), estándar del área.
		m := mailtpl.PasswordRecovery(resetURL, branding.Title(ctx, h.Queries))
		// Aparte: esperar al servidor de correo delataba qué correos existen.
		// Queda en Auditoría si falla, que antes se perdía.
		auditCtx := context.WithoutCancel(ctx)
		go func() {
			if err := sender.SendAlternative([]string{user.Email}, nil, m.Subject, m.Text, m.HTML); err != nil {
				h.AuditLog.Log(auditCtx, "auth.password.forgot", audit.LevelWarn, audit.Failure(err.Error()), map[string]any{"username": user.Username})
			}
		}()
	}

	h.AuditLog.Log(ctx, "auth.password.forgot", audit.LevelInfo, audit.Success(), map[string]any{"username": user.Username})
	w.WriteHeader(http.StatusAccepted)
}

// sendDirectoryHelp manda el aviso a una cuenta del dominio, como mucho uno
// por minuto. No crea enlace de reseteo: no cambia nada.
func (h *AuthHandler) sendDirectoryHelp(ctx context.Context, user db.User) {
	now := time.Now()
	if last, ok := h.directoryHelpSent.Load(user.ID); ok && now.Sub(last.(time.Time)) < time.Minute {
		return
	}
	sender, _, err := buildMailSender(ctx, h.Queries, h.Crypto)
	if err != nil {
		return
	}
	h.directoryHelpSent.Store(user.ID, now)
	m := mailtpl.DirectoryPasswordHelp(ldapPasswordHelpURL(ctx, h.Queries), branding.Title(ctx, h.Queries))
	auditCtx := context.WithoutCancel(ctx)
	go func() {
		if err := sender.SendAlternative([]string{user.Email}, nil, m.Subject, m.Text, m.HTML); err != nil {
			h.AuditLog.Log(auditCtx, "auth.password.forgot", audit.LevelWarn, audit.Failure(err.Error()), map[string]any{"username": user.Username, "domain": true})
		}
	}()
	h.AuditLog.Log(ctx, "auth.password.forgot", audit.LevelInfo, audit.Success(), map[string]any{"username": user.Username, "domain": true})
}

type resetPasswordRequest struct {
	Token       string `json:"token"`
	NewPassword string `json:"newPassword"`
}

func (h *AuthHandler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req resetPasswordRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	if req.Token == "" || req.NewPassword == "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "token y newPassword son obligatorios")
		return
	}
	if rejectShortPassword(w, r, h.Queries, req.NewPassword) {
		return
	}

	tokenHash := sha256.Sum256([]byte(req.Token))
	tokenHashHex := hex.EncodeToString(tokenHash[:])

	user, err := h.Queries.GetUserByResetTokenHash(ctx, pgtype.Text{String: tokenHashHex, Valid: true})
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo validar el token")
			return
		}
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-token", "token inválido o expirado")
		return
	}
	if !user.ResetPasswordExpiresAt.Valid || user.ResetPasswordExpiresAt.Time.Before(time.Now()) || domainManaged(ctx, h.Queries, user) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-token", "token inválido o expirado")
		return
	}

	newHash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo procesar la nueva contraseña")
		return
	}
	// Primero se gasta el enlace: si algo falla después, se pide otro, pero nunca sirve dos veces.
	if err := h.Queries.ClearPasswordResetToken(ctx, user.ID); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo actualizar la contraseña")
		return
	}
	if err := h.Queries.UpdateUserPassword(ctx, db.UpdateUserPasswordParams{ID: user.ID, PasswordHash: newHash}); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo actualizar la contraseña")
		return
	}
	h.AuditLog.Log(ctx, "auth.password.reset", audit.LevelInfo, audit.Success(), map[string]any{"username": user.Username})
	w.WriteHeader(http.StatusOK)
}
