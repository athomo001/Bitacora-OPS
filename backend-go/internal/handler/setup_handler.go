package handler

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/auth"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/jackc/pgx/v5/pgtype"
)

// SetupHandler cubre GET /api/setup/status y POST /api/setup/bootstrap
// (spec/04-contratos-api.md). bootstrap vive en la Fase 4 (no en la Fase 5,
// donde vivía originalmente) — ver la nota de reordenamiento en
// spec/02-alcance-y-roadmap.md Fase 4 tarea 0: sin esto, la Fase 4 no podía
// probar login sin depender de una tarea de la Fase 5.
type SetupHandler struct {
	Pool     txBeginner
	Queries  *db.Queries
	JWT      *auth.JWTIssuer
	AuditLog *audit.Logger
}

type setupStatusResponse struct {
	SetupCompleted bool `json:"setupCompleted"`
	SocEnabled     bool `json:"socEnabled"`
	NocEnabled     bool `json:"nocEnabled"`
	// CodeRequired: se purgó la base y el asistente pide el código que se mostró.
	CodeRequired bool `json:"codeRequired"`
}

func (h *SetupHandler) Status(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := h.Queries.EnsureAppConfigRow(ctx); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer la configuración")
		return
	}
	config, err := h.Queries.GetAppConfig(ctx)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer la configuración")
		return
	}
	flags, err := repository.ModuleFlags(ctx, h.Queries)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer la configuración")
		return
	}
	writeData(w, http.StatusOK, setupStatusResponse{
		SetupCompleted: config.SetupCompletedAt.Valid,
		SocEnabled:     flags.SOC,
		NocEnabled:     flags.NOC,
		CodeRequired:   config.SetupCodeHash.Valid,
	})
}

// newSetupCode es el código para reinstalar tras una purga (80 bits, en
// grupos de 4) y el hash que se guarda. Sin él, el primero que abriera la
// página después de purgar quedaba como administrador.
func newSetupCode() (code, hash string) {
	raw := rand.Text()[:16]
	return raw[:4] + "-" + raw[4:8] + "-" + raw[8:12] + "-" + raw[12:], setupCodeHash(raw)
}

func setupCodeHash(typed string) string {
	sum := sha256.Sum256([]byte(strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(typed))))
	return hex.EncodeToString(sum[:])
}

const minAdminPasswordLength = 12

type bootstrapRequest struct {
	AdminUsername string `json:"adminUsername"`
	AdminEmail    string `json:"adminEmail"`
	AdminPassword string `json:"adminPassword"`
	SocEnabled    bool   `json:"socEnabled"`
	NocEnabled    bool   `json:"nocEnabled"`
	// TicketsEnabled enciende la Ticketera; sola (sin SOC ni NOC) es la
	// instalación "solo Ticketera".
	TicketsEnabled bool `json:"ticketsEnabled"`
	// SetupCode: el que mostró la purga; solo se pide después de una.
	SetupCode string `json:"setupCode"`
	// fromEnv: lo pide el .env del servidor, que no necesita código.
	fromEnv bool
}

type bootstrapResponse struct {
	User  UserDTO `json:"user"`
	Token string  `json:"token"`
}

// bootstrapError es un rechazo del bootstrap con su status/slug HTTP.
type bootstrapError struct {
	status int
	slug   string
	msg    string
}

func (e *bootstrapError) Error() string { return e.msg }

// runBootstrap es la única implementación del primer arranque: la usan el
// endpoint (asistente /setup) y BootstrapFromEnv, con las mismas reglas. Todo
// o nada y de a uno: dos solicitudes a la vez creaban dos administradores, y
// una falla a medias dejaba un admin sin setup terminado.
func (h *SetupHandler) runBootstrap(ctx context.Context, req bootstrapRequest) (db.User, *bootstrapError) {
	failed := &bootstrapError{http.StatusInternalServerError, "internal-error", "no se pudo completar el setup"}
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		return db.User{}, failed
	}
	defer tx.Rollback(ctx) //nolint:errcheck // tras el commit no hace nada
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('bitacora.setup'))`); err != nil {
		return db.User{}, failed
	}
	user, berr := bootstrapTx(ctx, h.Queries.WithTx(tx), req)
	if berr != nil {
		return db.User{}, berr
	}
	if err := tx.Commit(ctx); err != nil {
		return db.User{}, failed
	}
	return user, nil
}

func bootstrapTx(ctx context.Context, q *db.Queries, req bootstrapRequest) (db.User, *bootstrapError) {
	if !req.SocEnabled && !req.NocEnabled && !req.TicketsEnabled {
		return db.User{}, &bootstrapError{http.StatusBadRequest, "no-module-selected", "activa al menos uno: SOC, NOC o Ticketera"}
	}
	if req.AdminUsername == "" || req.AdminEmail == "" || req.AdminPassword == "" {
		return db.User{}, &bootstrapError{http.StatusBadRequest, "invalid-payload", "adminUsername/adminEmail/adminPassword son obligatorios"}
	}
	// Fase 5: el wizard pide 12+ caracteres para el primer admin y la regla
	// vive también acá — una validación solo de frontend se salta con curl.
	// (El legacy exigía 6; NIST SP 800-63B recomienda 15 para un solo factor,
	// 12 es el piso razonable para la cuenta con más privilegios del sistema.)
	if len([]rune(req.AdminPassword)) < minAdminPasswordLength {
		return db.User{}, &bootstrapError{http.StatusBadRequest, "weak-password", "la contraseña del admin debe tener al menos 12 caracteres"}
	}
	if err := q.EnsureAppConfigRow(ctx); err != nil {
		return db.User{}, &bootstrapError{http.StatusInternalServerError, "internal-error", "no se pudo preparar la configuración"}
	}
	config, err := q.GetAppConfig(ctx)
	if err != nil {
		return db.User{}, &bootstrapError{http.StatusInternalServerError, "internal-error", "no se pudo leer la configuración"}
	}
	if config.SetupCompletedAt.Valid {
		return db.User{}, &bootstrapError{http.StatusConflict, "setup-already-completed", "el setup inicial ya se completó — no puede reejecutarse"}
	}
	if config.SetupCodeHash.Valid && !req.fromEnv &&
		subtle.ConstantTimeCompare([]byte(setupCodeHash(req.SetupCode)), []byte(config.SetupCodeHash.String)) != 1 {
		return db.User{}, &bootstrapError{http.StatusForbidden, "setup-code-required", "el código de instalación no es correcto: es el que se mostró al purgar. Si lo perdiste, define BOOTSTRAP_ADMIN_USERNAME y BOOTSTRAP_ADMIN_PASSWORD en el .env y reinicia"}
	}
	passwordHash, err := auth.HashPassword(req.AdminPassword)
	if err != nil {
		return db.User{}, &bootstrapError{http.StatusInternalServerError, "internal-error", "no se pudo procesar la contraseña"}
	}
	user, err := q.CreateUser(ctx, db.CreateUserParams{
		Username: req.AdminUsername, Email: req.AdminEmail, PasswordHash: passwordHash,
		Role: db.UserRoleAdmin, MustChangePassword: false,
	})
	if err != nil {
		return db.User{}, &bootstrapError{http.StatusConflict, "duplicate-user", "el username o email ya existe"}
	}
	// El primer admin es la puerta de emergencia: nunca se vincula al
	// directorio del dominio (spec/20), así entra aunque LDAP falle.
	if user, err = q.SetUserAuthSource(ctx, db.SetUserAuthSourceParams{ID: user.ID, AuthSource: authSourceLocal}); err != nil {
		return db.User{}, &bootstrapError{http.StatusInternalServerError, "internal-error", "no se pudo crear el admin"}
	}
	if req.TicketsEnabled {
		if _, err := q.UpdateSystemFeature(ctx, db.UpdateSystemFeatureParams{
			Code: ticketsFeature, IsEnabled: true, UpdatedBy: pgtype.UUID{Bytes: user.ID, Valid: true},
		}); err != nil {
			return db.User{}, &bootstrapError{http.StatusInternalServerError, "internal-error", "no se pudo encender la Ticketera"}
		}
	}
	if err := setModuleFlags(ctx, q, req.SocEnabled, req.NocEnabled); err != nil {
		return db.User{}, &bootstrapError{http.StatusInternalServerError, "internal-error", "no se pudieron activar los módulos"}
	}
	if _, err := q.CompleteSetup(ctx); err != nil {
		return db.User{}, &bootstrapError{http.StatusInternalServerError, "internal-error", "no se pudo completar el setup"}
	}
	return user, nil
}

func (h *SetupHandler) Bootstrap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req bootstrapRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	user, berr := h.runBootstrap(ctx, req)
	if berr != nil {
		if berr.slug == "setup-code-required" {
			h.AuditLog.Log(ctx, "setup.bootstrap", audit.LevelWarn, audit.Failure("código de instalación incorrecto"), nil)
		}
		problemdetails.Write(w, r, berr.status, berr.slug, berr.msg)
		return
	}
	token, err := h.JWT.Issue(auth.Claims{UserID: user.ID, Username: user.Username, Role: string(user.Role)}, 24*time.Hour)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo emitir el token")
		return
	}
	h.AuditLog.Log(ctx, "setup.bootstrap", audit.LevelInfo, audit.Success(), map[string]any{
		"username": user.Username, "socEnabled": req.SocEnabled, "nocEnabled": req.NocEnabled, "ticketsEnabled": req.TicketsEnabled,
	})
	writeData(w, http.StatusCreated, bootstrapResponse{User: toUserDTO(user), Token: token})
}

// EnvBootstrap es el admin por defecto opcional de .env (BOOTSTRAP_ADMIN_*).
type EnvBootstrap struct {
	Username, Email, Password string
	SOC, NOC, Tickets         bool
}

// EnvBootstrapFromEnv lee BOOTSTRAP_ADMIN_USERNAME/EMAIL/PASSWORD y
// BOOTSTRAP_MODULES (soc | noc | both | tickets, default both; "tickets" =
// solo Ticketera). Devuelve ok=false si no
// hay usuario/contraseña configurados (el caso normal: se usa el asistente).
func EnvBootstrapFromEnv() (EnvBootstrap, bool) {
	cfg := EnvBootstrap{
		Username: strings.TrimSpace(os.Getenv("BOOTSTRAP_ADMIN_USERNAME")),
		Email:    strings.TrimSpace(os.Getenv("BOOTSTRAP_ADMIN_EMAIL")),
		Password: os.Getenv("BOOTSTRAP_ADMIN_PASSWORD"),
	}
	if cfg.Username == "" || cfg.Password == "" {
		return cfg, false
	}
	if cfg.Email == "" {
		cfg.Email = cfg.Username + "@bitacora.local"
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("BOOTSTRAP_MODULES"))) {
	case "soc":
		cfg.SOC = true
	case "noc":
		cfg.NOC = true
	case "tickets":
		cfg.Tickets = true
	default:
		cfg.SOC, cfg.NOC = true, true
	}
	return cfg, true
}

// BootstrapFromEnv completa el setup al arrancar con el admin de .env, SOLO
// si el setup todavía no se hizo — para entrar rápido en desarrollo/pruebas
// sin pasar por el asistente. Si el setup ya existe no hace nada (no es una
// puerta trasera para crear admins ni para cambiar contraseñas): lo avisa en
// el log y sigue. Un error nunca impide arrancar el servidor.
func (h *SetupHandler) BootstrapFromEnv(ctx context.Context, cfg EnvBootstrap, logger *slog.Logger) {
	user, berr := h.runBootstrap(ctx, bootstrapRequest{
		AdminUsername: cfg.Username, AdminEmail: cfg.Email, AdminPassword: cfg.Password,
		SocEnabled: cfg.SOC, NocEnabled: cfg.NOC, TicketsEnabled: cfg.Tickets, fromEnv: true,
	})
	switch {
	case berr == nil:
		logger.Info("setup completado con el admin por defecto de .env (BOOTSTRAP_ADMIN_*)", "username", user.Username, "soc", cfg.SOC, "noc", cfg.NOC)
		h.AuditLog.Log(ctx, "setup.bootstrap.env", audit.LevelWarn, audit.Success(), map[string]any{
			"username": user.Username, "socEnabled": cfg.SOC, "nocEnabled": cfg.NOC,
		})
	case berr.slug == "setup-already-completed":
		logger.Info("BOOTSTRAP_ADMIN_* ignorado: el setup ya estaba completo (no se crean ni modifican usuarios)")
	default:
		logger.Error("BOOTSTRAP_ADMIN_* rechazado; se sigue con el asistente /setup", "motivo", berr.msg)
	}
}
