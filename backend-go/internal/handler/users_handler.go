package handler

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/auth"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/branding"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/crypto"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/directory"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/mailtpl"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/service/mail"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// UsersHandler cubre /api/users/* — spec/04-contratos-api.md sección
// Usuarios. Listar, crear y editar también lo hace el admin de departamento,
// con la gente de sus áreas (spec/16 §3.7.2); lo demás es del admin.
type UsersHandler struct {
	Queries *db.Queries
	// Pool: eliminar va en su propia transacción (si la base lo rechaza por
	// historial, no deja abortada ninguna otra).
	Pool     txBeginner
	Crypto   *crypto.Box
	AuditLog *audit.Logger
}

func (h *UsersHandler) List(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope, ok := userAdminScope(w, r, h.Queries)
	if !ok {
		return
	}

	var roleFilter db.NullUserRole
	if role := r.URL.Query().Get("role"); role != "" {
		roleFilter = db.NullUserRole{UserRole: db.UserRole(role), Valid: true}
	}
	var activeFilter pgtype.Bool
	if active := r.URL.Query().Get("active"); active != "" {
		activeFilter = pgtype.Bool{Bool: active == "true", Valid: true}
	}

	users, err := h.Queries.ListUsers(ctx, db.ListUsersParams{Role: roleFilter, Active: activeFilter})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo listar usuarios")
		return
	}
	// El admin de departamento ve a la gente con rol usuario de sus áreas y a
	// la que todavía no tiene área.
	codesOf := map[uuid.UUID][]string{}
	if !scope.all {
		rows, err := h.Queries.ListUsersAreaCodes(ctx)
		if err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo listar usuarios")
			return
		}
		for _, row := range rows {
			codesOf[row.UserID] = row.Codes
		}
	}
	dtos := make([]UserDTO, 0, len(users))
	for _, u := range users {
		if !scope.all && (u.Role != db.UserRoleUser || !scope.managesCodes(codesOf[u.ID])) {
			continue
		}
		dtos = append(dtos, toUserDTO(u))
	}
	writeData(w, http.StatusOK, dtos)
}

// validUserRole: guest no se asigna (las cuentas de invitado no vuelven).
func validUserRole(role string) bool { return role == "admin" || role == "user" || role == "auditor" }

type createUserRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

func (h *UsersHandler) Create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope, ok := userAdminScope(w, r, h.Queries)
	if !ok {
		return
	}
	var req createUserRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	req.Username, req.Email = strings.TrimSpace(req.Username), strings.TrimSpace(req.Email)
	if req.Username == "" || req.Email == "" || req.Password == "" || req.Role == "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "username/email/password/role son obligatorios")
		return
	}
	if !validUserRole(req.Role) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "rol inválido")
		return
	}
	if !scope.all && req.Role != string(db.UserRoleUser) {
		problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "el admin de departamento solo crea cuentas con rol usuario")
		return
	}
	if !directory.ValidEmail(req.Email) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el correo no es válido")
		return
	}
	if rejectShortPassword(w, r, h.Queries, req.Password) {
		return
	}

	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo procesar la contraseña")
		return
	}

	user, err := h.Queries.CreateUser(ctx, db.CreateUserParams{
		Username:     req.Username,
		Email:        req.Email,
		PasswordHash: hash,
		Role:         db.UserRole(req.Role),
		// Un admin crea la cuenta con contraseña temporal — el usuario la
		// cambia en su primer login (spec/04-contratos-api.md).
		MustChangePassword: true,
	})
	if err != nil && !isUniqueViolation(err) {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo crear el usuario")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusConflict, "duplicate-user", "el username o email ya existe")
		return
	}

	h.AuditLog.Log(ctx, "users.create", audit.LevelInfo, audit.Success(), map[string]any{"username": user.Username, "role": string(user.Role)})
	writeData(w, http.StatusCreated, toUserDTO(user))
}

type patchUserRequest struct {
	Email      *string `json:"email"`
	Role       *string `json:"role"`
	CargoLabel *string `json:"cargoLabel"`
	Active     *bool   `json:"active"`
	// Forzar cambio de contraseña a UNA persona (la pantalla de Usuarios);
	// force-reset-all sigue siendo el botón para todos.
	MustChangePassword *bool `json:"mustChangePassword"`
	// Cumpleaños "AAAA-MM-DD" ("" lo borra), como el formulario de usuarios
	// del legacy; lo usan los correos de cumpleaños.
	Birthday *string `json:"birthday"`
	// De dónde sale la contraseña (spec/20): auto (la del dominio si está en
	// el directorio) o local (solo la de la Bitácora). ldap lo pone el ingreso.
	AuthSource *string `json:"authSource"`
	// Super admin: solo lo da o quita otro super admin (no a uno mismo).
	SuperAdmin *bool `json:"superAdmin"`
}

func (h *UsersHandler) Patch(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope, ok := userAdminScope(w, r, h.Queries)
	if !ok {
		return
	}
	target, ok := managedUser(w, r, h.Queries, scope)
	if !ok {
		return
	}
	id := target.ID
	var req patchUserRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	// El rol, el super admin y el origen de la contraseña los cambia el admin.
	if !scope.all && ((req.Role != nil && *req.Role != string(db.UserRoleUser)) || req.SuperAdmin != nil || req.AuthSource != nil) {
		problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "el rol y el origen de la contraseña los cambia el admin")
		return
	}

	if req.Role != nil && !validUserRole(*req.Role) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "rol inválido")
		return
	}
	// Un admin no puede quitarse a sí mismo el rol ni desactivarse: dejaría la
	// instalación sin nadie que pueda deshacerlo desde la pantalla.
	if me, ok := middleware.UserFromContext(ctx); ok && me.ID == id {
		if (req.Role != nil && *req.Role != "admin") || (req.Active != nil && !*req.Active) {
			problemdetails.Write(w, r, http.StatusConflict, "self-lockout", "no puedes quitarte el rol de administrador ni desactivarte a ti mismo")
			return
		}
		// Pasar la propia cuenta del dominio a local la deja sin contraseña conocida.
		if req.AuthSource != nil {
			problemdetails.Write(w, r, http.StatusConflict, "self-lockout", "no puedes cambiar de dónde sale tu propia contraseña")
			return
		}
	}
	if req.SuperAdmin != nil {
		me, _ := middleware.UserFromContext(ctx)
		actor, err := h.Queries.GetUserByID(ctx, me.ID)
		if err != nil || !CanManageLDAP(ctx, h.Queries, actor) {
			problemdetails.Write(w, r, http.StatusForbidden, "super-admin-required", "solo un super admin puede dar o quitar ese rol")
			return
		}
		if me.ID == id && !*req.SuperAdmin {
			problemdetails.Write(w, r, http.StatusConflict, "self-lockout", "no puedes quitarte tu propio rol de super admin")
			return
		}
		// Excepción de arranque: sin ningún super admin (y sin cuenta de arranque),
		// un admin puede darse el rol a sí mismo, y solo el primero que lo haga.
		if !actor.IsSuperAdmin && !isEnvAdmin(actor) {
			if me.ID != id || !*req.SuperAdmin || (req.Role != nil && *req.Role != "admin") {
				problemdetails.Write(w, r, http.StatusForbidden, "super-admin-required", "mientras no haya super admin, un admin solo puede darse el rol a sí mismo")
				return
			}
			if !h.claimFirstSuperAdmin(ctx, id) {
				problemdetails.Write(w, r, http.StatusConflict, "super-admin-exists", "ya hay un super admin: pídele el rol a él")
				return
			}
			h.AuditLog.Log(ctx, "users.super-admin.claim", audit.LevelWarn, audit.Success(), map[string]any{"userId": id.String()})
			req.SuperAdmin = nil
		}
		if req.SuperAdmin != nil && *req.SuperAdmin && (req.Role != nil && *req.Role != "admin") {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "un super admin es administrador")
			return
		}
	}
	if req.AuthSource != nil && *req.AuthSource != authSourceAuto && *req.AuthSource != authSourceLocal && *req.AuthSource != authSourceBoth {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "origen de la contraseña: auto, local o both")
		return
	}
	// «both» (contraseña de la Bitácora o del dominio) es solo para administradores.
	if req.AuthSource != nil && *req.AuthSource == authSourceBoth {
		if cur, err := h.Queries.GetUserByID(ctx, id); err != nil || cur.Role != db.UserRoleAdmin {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "«both» es solo para administradores")
			return
		}
	}
	if req.MustChangePassword != nil && *req.MustChangePassword {
		if cur, err := h.Queries.GetUserByID(ctx, id); err == nil && domainManaged(ctx, h.Queries, cur) && req.AuthSource == nil {
			problemdetails.Write(w, r, http.StatusConflict, "password-managed-by-directory", "la contraseña de esta cuenta es la del dominio: se cambia allá")
			return
		}
	}

	params := db.UpdateUserAdminParams{ID: id}
	if req.Email != nil {
		params.Email = pgtype.Text{String: *req.Email, Valid: true}
	}
	if req.Role != nil {
		params.Role = db.NullUserRole{UserRole: db.UserRole(*req.Role), Valid: true}
	}
	if req.CargoLabel != nil {
		params.CargoLabel = pgtype.Text{String: *req.CargoLabel, Valid: true}
	}
	if req.Active != nil {
		params.Active = pgtype.Bool{Bool: *req.Active, Valid: true}
	}
	if req.MustChangePassword != nil {
		params.MustChangePassword = pgtype.Bool{Bool: *req.MustChangePassword, Valid: true}
	}
	if req.Birthday != nil {
		params.SetBirthday = true
		if v := strings.TrimSpace(*req.Birthday); v != "" {
			day, err := time.Parse("2006-01-02", v)
			if err != nil || day.After(time.Now()) || day.Year() < 1900 {
				problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el cumpleaños va como AAAA-MM-DD y no puede ser futuro")
				return
			}
			params.Birthday = pgtype.Date{Time: day, Valid: true}
		}
	}

	// Quien deja de ser administrador deja de ser super admin (lo exige la base).
	wantSuper := req.SuperAdmin
	if req.Role != nil && *req.Role != "admin" {
		off := false
		wantSuper = &off
	}
	if wantSuper != nil && *wantSuper {
		cur, err := h.Queries.GetUserByID(ctx, id)
		if err != nil || (cur.Role != db.UserRoleAdmin && (req.Role == nil || *req.Role != "admin")) {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "un super admin es administrador")
			return
		}
	}
	// Quitar la marca va antes de bajar el rol (la base lo exige); ponerla, después.
	setSuper := func() bool {
		if err := h.Queries.SetUserSuperAdmin(ctx, db.SetUserSuperAdminParams{ID: id, IsSuperAdmin: *wantSuper}); err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo cambiar el rol de super admin")
			return false
		}
		return true
	}
	if wantSuper != nil && !*wantSuper && !setSuper() {
		return
	}
	user, err := h.Queries.UpdateUserAdmin(ctx, params)
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "usuario no encontrado")
		return
	}
	details := map[string]any{"userId": id.String()}
	if wantSuper != nil {
		if *wantSuper && !setSuper() {
			return
		}
		user.IsSuperAdmin = *wantSuper
		details["superAdmin"] = *wantSuper
	}
	if req.AuthSource != nil && *req.AuthSource != user.AuthSource {
		if user, err = h.Queries.SetUserAuthSource(ctx, db.SetUserAuthSourceParams{ID: id, AuthSource: *req.AuthSource}); err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo cambiar el origen de la contraseña")
			return
		}
		details["authSource"] = *req.AuthSource
	}
	h.AuditLog.Log(ctx, "users.update", audit.LevelInfo, audit.Success(), details)
	writeData(w, http.StatusOK, toUserDTO(user))
}

// Delete es DELETE /api/users/:id (decisión del dueño, 2026-10-21): borra de
// verdad, y de todos lados, a quien no tiene historial (un usuario creado por
// error). Si tiene historial —entró alguna vez, escribió entradas, tickets…—
// la base lo rechaza (audit_log y el resto lo referencian sin ON DELETE) y
// queda bloqueado: su nombre se sigue viendo en lo que hizo.
func (h *UsersHandler) Delete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "id inválido")
		return
	}
	if me, ok := middleware.UserFromContext(ctx); ok && me.ID == id {
		problemdetails.Write(w, r, http.StatusConflict, "self-lockout", "no puedes eliminarte a ti mismo")
		return
	}
	user, err := h.Queries.GetUserByID(ctx, id)
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "usuario no encontrado")
		return
	}
	n, err := h.deleteForever(ctx, id)
	if err == nil && n == 1 {
		h.AuditLog.Log(ctx, "users.delete", audit.LevelWarn, audit.Success(), map[string]any{"userId": id.String(), "username": user.Username})
		writeData(w, http.StatusOK, map[string]any{"deleted": true})
		return
	}
	if err != nil && !isForeignKeyViolation(err) {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo eliminar el usuario")
		return
	}
	if err := h.Queries.DeactivateUser(ctx, id); err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "usuario no encontrado")
		return
	}
	h.AuditLog.Log(ctx, "users.deactivate", audit.LevelWarn, audit.Success(), map[string]any{"userId": id.String(), "reason": "tiene historial"})
	writeData(w, http.StatusOK, map[string]any{"deleted": false})
}

func (h *UsersHandler) deleteForever(ctx context.Context, id uuid.UUID) (int64, error) {
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // tras Commit no hace nada
	q := h.Queries.WithTx(tx)
	if err := q.DeleteBareTeamMemberships(ctx, pgUUIDOf(id)); err != nil {
		return 0, err
	}
	n, err := q.DeleteUserForever(ctx, id)
	if err != nil {
		return 0, err
	}
	return n, tx.Commit(ctx)
}

// Anonymize es POST /api/users/:id/anonymize: para cuando alguien pide borrar
// sus datos y tiene historial. Solo cuentas ya desactivadas.
func (h *UsersHandler) Anonymize(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "id inválido")
		return
	}
	user, err := h.Queries.GetUserByID(ctx, id)
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "usuario no encontrado")
		return
	}
	if user.Active {
		problemdetails.Write(w, r, http.StatusConflict, "user-active", "desactiva la cuenta antes de borrar sus datos personales")
		return
	}
	if err := h.Queries.AnonymizeUser(ctx, db.AnonymizeUserParams{ID: id, Username: user.Username, Alias: "anonimo-" + id.String()[:8]}); err != nil {
		h.AuditLog.Log(ctx, "users.anonymize", audit.LevelWarn, audit.Failure(err.Error()), map[string]any{"userId": id.String()})
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron borrar sus datos personales")
		return
	}
	h.AuditLog.Log(ctx, "users.anonymize", audit.LevelWarn, audit.Success(), map[string]any{"userId": id.String()})
	user, err = h.Queries.GetUserByID(ctx, id)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer la cuenta")
		return
	}
	writeData(w, http.StatusOK, toUserDTO(user))
}

type userLinkDTO struct {
	Kind   string `json:"kind"` // guard | escalation | pool | shift | client | ticket | task | goal | asset
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
}

// Links es GET /api/users/:id/links: lo que la persona tiene a su nombre y
// habría que reasignar al bloquearla (al bloquear desaparece de guardias,
// escalamiento y pools; lo demás queda a su nombre hasta reasignarlo).
func (h *UsersHandler) Links(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "id inválido")
		return
	}
	rows, err := h.Queries.ListUserLinks(r.Context(), pgUUIDOf(id))
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer lo que tiene a su nombre")
		return
	}
	out := make([]userLinkDTO, 0, len(rows))
	for _, l := range rows {
		out = append(out, userLinkDTO{Kind: l.Kind, Label: l.Label, Detail: l.Detail})
	}
	writeData(w, http.StatusOK, out)
}

type forceResetAllRequest struct {
	Reason string `json:"reason"`
}

func (h *UsersHandler) ForceResetAll(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req forceResetAllRequest
	if err := decodeJSON(w, r, &req); err != nil || req.Reason == "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "reason es obligatorio")
		return
	}

	affected, err := h.Queries.ForceResetAllActivePasswords(ctx)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo forzar el reseteo")
		return
	}

	notified := 0
	sender, _, mailErr := buildMailSender(ctx, h.Queries, h.Crypto)
	for _, u := range affected {
		if mailErr == nil {
			if err := sendForceResetNotice(sender, branding.Title(ctx, h.Queries), u); err == nil {
				notified++
			}
		}
	}

	h.AuditLog.Log(ctx, "users.force_reset_all", audit.LevelWarn, audit.Success(), map[string]any{
		"reason":        req.Reason,
		"modifiedCount": len(affected),
	})
	writeData(w, http.StatusOK, map[string]any{"modifiedCount": len(affected), "notifiedCount": notified})
}

// sendForceResetNotice es el aviso del legacy (routes/users.js), estándar del área.
func sendForceResetNotice(sender *mail.Sender, appTitle string, u db.User) error {
	name := u.FullName.String
	if strings.TrimSpace(name) == "" {
		name = u.Username
	}
	m := mailtpl.ForcedPasswordChange(appTitle, name)
	return sender.SendAlternative([]string{u.Email}, nil, m.Subject, m.Text, m.HTML)
}

// Cargos es GET /api/users/cargos (admin): los cargos en uso y cuántas
// personas activas tiene cada uno (a quién avisa la alerta NOK del checklist).
func (h *UsersHandler) Cargos(w http.ResponseWriter, r *http.Request) {
	if _, ok := userAdminScope(w, r, h.Queries); !ok {
		return
	}
	rows, err := h.Queries.ListCargoLabelCounts(r.Context())
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer los cargos")
		return
	}
	type cargoDTO struct {
		Cargo  string `json:"cargo"`
		People int32  `json:"people"`
	}
	out := make([]cargoDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, cargoDTO{Cargo: row.Cargo, People: row.People})
	}
	writeData(w, http.StatusOK, out)
}

// claimFirstSuperAdmin marca a id como super admin solo si todavía no hay ninguno.
// Va en una transacción con un candado, para que dos admin a la vez no lleguen
// los dos (sin Pool, como en las pruebas, sin candado).
func (h *UsersHandler) claimFirstSuperAdmin(ctx context.Context, id uuid.UUID) bool {
	q := h.Queries
	if h.Pool != nil {
		tx, err := h.Pool.Begin(ctx)
		if err != nil {
			return false
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7401)`); err != nil {
			return false
		}
		q = h.Queries.WithTx(tx)
		if !claimWith(ctx, q, id) {
			return false
		}
		return tx.Commit(ctx) == nil
	}
	return claimWith(ctx, q, id)
}

func claimWith(ctx context.Context, q *db.Queries, id uuid.UUID) bool {
	if n, err := q.CountSuperAdmins(ctx); err != nil || n > 0 {
		return false
	}
	return q.SetUserSuperAdmin(ctx, db.SetUserSuperAdminParams{ID: id, IsSuperAdmin: true}) == nil
}
