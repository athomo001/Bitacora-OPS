package handler

import (
	"context"
	"net/http"
	"slices"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
)

// adminScope: hasta dónde administra personas y grupos quien llama (spec/16
// §3.7.2). El admin (super admin), todo; el admin de departamento, las áreas
// de los departamentos que tiene a cargo; el resto, nada.
type adminScope struct {
	all   bool
	depts map[uuid.UUID]bool
	areas map[string]bool
}

func loadAdminScope(ctx context.Context, q *db.Queries, user middleware.AuthenticatedUser) (adminScope, error) {
	if user.Role == "admin" {
		return adminScope{all: true}, nil
	}
	s := adminScope{depts: map[uuid.UUID]bool{}, areas: map[string]bool{}}
	if user.Role != "user" {
		return s, nil
	}
	rows, err := q.ListAdminScope(ctx, user.ID)
	if err != nil {
		return s, err
	}
	for _, r := range rows {
		s.depts[r.DepartmentID] = true
		if r.Code.Valid {
			s.areas[r.Code.String] = true
		}
	}
	return s, nil
}

func (s adminScope) any() bool { return s.all || len(s.depts) > 0 }

// userAdminScope: el alcance de quien llama, o 403 si no administra personas.
func userAdminScope(w http.ResponseWriter, r *http.Request, q *db.Queries) (adminScope, bool) {
	user, _ := middleware.UserFromContext(r.Context())
	s, err := loadAdminScope(r.Context(), q, user)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer qué administras")
		return s, false
	}
	if !s.any() {
		problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "solo el admin o el admin de un departamento")
		return s, false
	}
	return s, true
}

// covers: todas esas áreas son suyas (un grupo sin áreas lo maneja solo el admin).
func (s adminScope) covers(codes []string) bool {
	if s.all {
		return true
	}
	if len(codes) == 0 {
		return false
	}
	for _, c := range codes {
		if !s.areas[c] {
			return false
		}
	}
	return true
}

// deptCapabilities: lo único que un admin de departamento pone en un grupo;
// lo demás (directorio, ticketera, avisos, CSM) se comparte entre departamentos.
var deptCapabilities = []string{CapAreaLead}

func (s adminScope) allowsCapabilities(caps []string) bool {
	if s.all {
		return true
	}
	for _, c := range caps {
		if !slices.Contains(deptCapabilities, c) {
			return false
		}
	}
	return true
}

// managesGroup: el grupo es de sus áreas, no lleva permisos compartidos y no
// es la jefatura de un departamento (esa la pone el admin en Departamentos).
func (s adminScope) managesGroup(g db.PermissionGroup, areas []string) bool {
	return s.all || (!g.DepartmentID.Valid && s.covers(areas) && s.allowsCapabilities(g.Capabilities))
}

// managesCodes: una persona con esas áreas es suya si está en alguna de sus
// áreas o si todavía no tiene ninguna (para ubicarla).
func (s adminScope) managesCodes(codes []string) bool {
	if s.all || len(codes) == 0 {
		return true
	}
	return slices.ContainsFunc(codes, func(c string) bool { return s.areas[c] })
}

// managedUser carga a la persona del path. Para el admin de departamento,
// solo gente con rol usuario de sus áreas o sin área; si no, 404 (no se
// revela que existe).
func managedUser(w http.ResponseWriter, r *http.Request, q *db.Queries, s adminScope) (db.User, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "id inválido")
		return db.User{}, false
	}
	u, err := q.GetUserByID(r.Context(), id)
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "usuario no encontrado")
		return db.User{}, false
	}
	if s.all {
		return u, true
	}
	codes, err := q.ListUserAreaCodes(r.Context(), u.ID)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer sus áreas")
		return db.User{}, false
	}
	if u.Role != db.UserRoleUser || !s.managesCodes(codes) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "usuario no encontrado")
		return db.User{}, false
	}
	return u, true
}
