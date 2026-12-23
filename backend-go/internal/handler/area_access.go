package handler

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// txBeginner abre transacciones: el pgxpool, o en las pruebas una
// transacción externa que se deshace al final.
type txBeginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// areaAccess dice qué áreas ve y cuáles edita el usuario en guardias y
// escalamiento (9e, spec/16 §3.6): ve las áreas de sus grupos (cualquier
// perfil) y edita las de las que es jefatura; el administrador, todas. El
// auditor ve todas sin editar (spec/16 §3.7.2).
type areaAccess struct {
	all     bool
	auditor bool
	view    map[string]bool
	// dept: las áreas de los departamentos de quien mira (spec/16 §3.7.5), para
	// lo del escalamiento que se ve por departamento; departments, cuáles son.
	dept        map[uuid.UUID]bool
	departments map[uuid.UUID]bool
	manage      map[string]bool
	// escalate: áreas donde además edita el escalamiento por ser N2 o más
	// (pedido del dueño: N2, N3, jefatura y admin; las guardias, no).
	escalate map[string]bool
	// codeOf: id → código de todas las áreas (para guardias y políticas, que
	// guardan el id).
	codeOf map[uuid.UUID]string
	nameOf map[string]string
	// deptOf: id → departamento de las áreas que están en uno.
	deptOf map[uuid.UUID]uuid.UUID
}

func loadAreaAccess(ctx context.Context, q *db.Queries) (areaAccess, error) {
	user, _ := middleware.UserFromContext(ctx)
	acc := areaAccess{view: map[string]bool{}, manage: map[string]bool{}, escalate: map[string]bool{}, codeOf: map[uuid.UUID]string{}, nameOf: map[string]string{},
		dept: map[uuid.UUID]bool{}, departments: map[uuid.UUID]bool{}, deptOf: map[uuid.UUID]uuid.UUID{}}
	areas, err := q.ListAreas(ctx)
	if err != nil {
		return acc, err
	}
	for _, a := range areas {
		acc.codeOf[a.ID] = a.Code
		acc.nameOf[a.Code] = a.Name
		if a.DepartmentID.Valid {
			acc.deptOf[a.ID] = uuid.UUID(a.DepartmentID.Bytes)
		}
	}
	if user.Role == "admin" {
		acc.all = true
		return acc, nil
	}
	if user.Role == "auditor" {
		acc.auditor = true
		return acc, nil
	}
	deptAreas, err := q.ListUserDepartmentAreas(ctx, user.ID)
	if err != nil {
		return acc, err
	}
	for _, a := range deptAreas {
		acc.dept[a.ID] = true
		if a.DepartmentID.Valid {
			acc.departments[uuid.UUID(a.DepartmentID.Bytes)] = true
		}
	}
	codes, err := q.ListUserAreaCodes(ctx, user.ID)
	if err != nil {
		return acc, err
	}
	for _, c := range codes {
		acc.view[c] = true
	}
	leads, err := q.ListLeadAreas(ctx, user.ID)
	if err != nil {
		return acc, err
	}
	for _, a := range leads {
		acc.manage[a.Code] = true
		acc.view[a.Code] = true
	}
	return acc, acc.loadEscalate(ctx, q, user.ID)
}

// escalationMinLevel: desde este nivel (y los de más rango) se edita el
// escalamiento del área donde se está.
const escalationMinLevel = "n2"

func (a areaAccess) loadEscalate(ctx context.Context, q *db.Queries, userID uuid.UUID) error {
	levels, err := q.ListLevels(ctx)
	if err != nil {
		return err
	}
	rank, min := map[string]int32{}, int32(-1)
	for _, l := range levels {
		rank[l.ID.String()] = l.Rank
		if l.Code == escalationMinLevel {
			min = l.Rank
		}
	}
	if min < 0 {
		return nil // sin ese nivel, solo jefatura y admin
	}
	p, err := placementOf(ctx, q, userID)
	if err != nil {
		return err
	}
	for _, area := range p.Areas {
		if r, ok := rank[area.LevelID]; ok && r >= min {
			a.escalate[area.Code] = true
		}
	}
	return nil
}

// canEditEscalation: políticas y llamados del área (jefatura, N2 o más, admin).
func (a areaAccess) canEditEscalation(code string) bool {
	return a.canManage(code) || a.escalate[code]
}

func requireEscalationEdit(w http.ResponseWriter, r *http.Request, acc areaAccess, code string) bool {
	if acc.canEditEscalation(code) {
		return true
	}
	problemdetails.Write(w, r, http.StatusForbidden, "area-not-managed", "solo N2, N3, la jefatura de esa área o un administrador puede cambiar su escalamiento")
	return false
}

// code: el código del área de una guardia o política (vacío si no tiene).
func (a areaAccess) code(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	return a.codeOf[uuid.UUID(id.Bytes)]
}

// idOf: el id de un área por su código.
func (a areaAccess) idOf(code string) (uuid.UUID, bool) {
	for id, c := range a.codeOf {
		if c == code {
			return id, true
		}
	}
	return uuid.Nil, false
}

func (a areaAccess) canView(code string) bool { return a.all || a.auditor || a.view[code] }

// policyMarks valida las áreas marcadas de una política (000081): existen y
// son del departamento de su área dueña. Devuelve sus ids (sin la dueña, que
// la ve siempre) o el mensaje del 400.
func (a areaAccess) policyMarks(owner uuid.UUID, codes []string) ([]uuid.UUID, string) {
	out := []uuid.UUID{}
	for _, c := range codes {
		id, ok := a.idOf(c)
		if !ok {
			return nil, "área inválida: " + c
		}
		if id == owner {
			continue
		}
		dept, ok := a.deptOf[id]
		if ownerDept, ownerOK := a.deptOf[owner]; !ok || !ownerOK || dept != ownerDept {
			return nil, "una política solo se marca para áreas del departamento de su área dueña"
		}
		out = append(out, id)
	}
	return out, ""
}

// areaByCode: el id del área indicada, o false si no existe (ya respondió el 400).
func areaByCode(w http.ResponseWriter, r *http.Request, acc areaAccess, code string) (uuid.UUID, bool) {
	id, ok := acc.idOf(code)
	if !ok {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "área inválida")
	}
	return id, ok
}

// defaultArea: def, salvo que quien hace algo no esté en esa área: entonces
// una de las suyas (siempre la misma).
func (a areaAccess) defaultArea(def uuid.UUID) uuid.UUID {
	own := a.ownAreas()
	if len(own) > 0 && !slices.Contains(own, def) {
		slices.SortFunc(own, func(x, y uuid.UUID) int { return strings.Compare(x.String(), y.String()) })
		return own[0]
	}
	return def
}

// seesArea: lo de esa área se ve por departamento (incidentes, pools, RACI).
func (a areaAccess) seesArea(id uuid.UUID) bool { return a.all || a.auditor || a.dept[id] }

// deptAreas: las áreas de sus departamentos, para filtrar en SQL; nil = todas.
func (a areaAccess) deptAreas() []uuid.UUID {
	if a.all || a.auditor {
		return nil
	}
	return uuidKeys(a.dept)
}

// ownAreas: las áreas propias, para filtrar en SQL; nil = todas.
func (a areaAccess) ownAreas() []uuid.UUID {
	if a.all || a.auditor {
		return nil
	}
	out := []uuid.UUID{}
	for id, code := range a.codeOf {
		if a.view[code] {
			out = append(out, id)
		}
	}
	return out
}

// departmentIDs: sus departamentos, para filtrar clientes; nil = todos.
func (a areaAccess) departmentIDs() []uuid.UUID {
	if a.all || a.auditor {
		return nil
	}
	return uuidKeys(a.departments)
}
func (a areaAccess) canManage(code string) bool { return a.all || a.manage[code] }

// manageable: las áreas que el usuario edita (para que la pantalla muestre
// o esconda los botones). El admin: todas.
func (a areaAccess) manageable() []string {
	out := []string{}
	for id := range a.codeOf {
		if code := a.codeOf[id]; a.canManage(code) {
			out = append(out, code)
		}
	}
	return out
}

// mustLoadAreaAccess escribe el 500 si no se puede leer.
func mustLoadAreaAccess(w http.ResponseWriter, r *http.Request, q *db.Queries) (areaAccess, bool) {
	acc, err := loadAreaAccess(r.Context(), q)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer tus áreas")
		return acc, false
	}
	return acc, true
}

// requireManage responde 403 si el usuario no edita esa área.
func requireManage(w http.ResponseWriter, r *http.Request, acc areaAccess, code string) bool {
	if acc.canManage(code) {
		return true
	}
	problemdetails.Write(w, r, http.StatusForbidden, "area-not-managed", "solo la jefatura de esa área o un administrador puede cambiarlo")
	return false
}
