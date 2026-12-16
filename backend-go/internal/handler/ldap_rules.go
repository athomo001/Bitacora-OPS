package handler

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/ldapauth"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// Reglas del dominio (spec/20, diseño aprobado por el dueño 2026-12-16): un
// grupo del directorio corresponde a un departamento. Quien llega a un
// departamento queda «por ubicar» hasta que su jefatura o un admin le pone
// áreas y nivel, o entra directo a un área si la regla lo dice. El dominio
// nunca quita áreas, ni cambia niveles, jefaturas o roles.

func displayName(u db.User) string { return cmp.Or(u.FullName.String, u.Username) }

// matchLdapRule elige la regla de una persona entre las de sus grupos (nil si
// ninguna). Si varias le tocan, se queda en el departamento que ya tiene; si
// no, la primera en el orden de los departamentos.
func matchLdapRule(rules []db.ListLdapRulesRow, groups []ldapauth.Group, current pgtype.UUID) *db.ListLdapRulesRow {
	var first *db.ListLdapRulesRow
	for i := range rules {
		r := &rules[i]
		if !slices.ContainsFunc(groups, func(g ldapauth.Group) bool { return g.ID == r.GroupID }) {
			continue
		}
		if current == pgUUIDOf(r.DepartmentID) {
			return r
		}
		if first == nil {
			first = r
		}
	}
	return first
}

// withRule aplica la regla al entrar. Si falla, la persona entra igual y se
// reintenta la próxima vez.
func (h *AuthHandler) withRule(ctx context.Context, u db.User, rule *db.ListLdapRulesRow) db.User {
	if rule == nil || !u.Active {
		return u
	}
	if err := h.applyLdapRule(ctx, u, rule); err != nil {
		h.AuditLog.Log(ctx, "auth.ldap.department", audit.LevelWarn, audit.Failure(err.Error()), map[string]any{"username": u.Username, "department": rule.DepartmentName})
	}
	return u
}

// applyLdapRule pasa a la persona al departamento de la regla, si no estaba.
// Conserva las áreas que tenga: las cambia quien la ubica.
func (h *AuthHandler) applyLdapRule(ctx context.Context, u db.User, rule *db.ListLdapRulesRow) error {
	department := pgUUIDOf(rule.DepartmentID)
	if u.LdapDepartmentID == department {
		return nil
	}
	pending, changed := false, false
	err := pgx.BeginFunc(ctx, h.Pool, func(tx pgx.Tx) error {
		q := h.Queries.WithTx(tx)
		areas, levels, err := placementCatalog(ctx, q)
		if err != nil {
			return err
		}
		now, err := placementOf(ctx, q, u.ID)
		if err != nil {
			return err
		}
		placed := slices.ContainsFunc(now.Areas, func(a placementArea) bool { return areas[a.Code].DepartmentID == department })
		direct := u.Role == db.UserRoleUser && len(now.Areas) == 0 && rule.AreaActive
		pending = u.Role == db.UserRoleUser && !placed && !direct
		n, err := q.SetUserLdapDepartment(ctx, db.SetUserLdapDepartmentParams{ID: u.ID, DepartmentID: department, Pending: pending})
		if err != nil || n == 0 {
			return err
		}
		changed = true
		if !direct {
			return nil
		}
		level := ""
		if rule.LevelID.Valid {
			level = rule.LevelID.String()
		}
		return placeIn(ctx, q, u.ID, []string{rule.AreaCode}, level, areas, levels, uuid.Nil)
	})
	if err != nil || !changed {
		return err
	}
	h.AuditLog.Log(ctx, "auth.ldap.department", audit.LevelInfo, audit.Success(), map[string]any{
		"username": u.Username, "department": rule.DepartmentName, "group": rule.GroupName, "pending": pending})
	if pending {
		h.noticePending(ctx, u, rule)
	}
	return nil
}

// placeIn deja a la persona solo en esas áreas (y las que comparten equipo con
// ellas), con ese nivel. Conserva sus permisos extra y la jefatura de las
// áreas en que sigue.
func placeIn(ctx context.Context, q *db.Queries, userID uuid.UUID, codes []string, level string,
	areas map[string]db.Area, levels map[string]db.Level, actor uuid.UUID) error {
	now, err := placementOf(ctx, q, userID)
	if err != nil {
		return err
	}
	sets, err := sharedSets(ctx, q)
	if err != nil {
		return err
	}
	want := placementDTO{Extras: now.Extras}
	for _, c := range codes {
		lead := slices.ContainsFunc(now.Areas, func(a placementArea) bool { return a.Code == c && a.Lead })
		want.Areas = append(want.Areas, placementArea{Code: c, LevelID: level, Lead: lead})
	}
	_, _, err = applyPlacement(ctx, q, userID, shareTeam(placementDTO{}, want, sets), areas, levels, actor)
	return err
}

// noticePending avisa a la jefatura del departamento; si no tiene, a los admins.
func (h *AuthHandler) noticePending(ctx context.Context, u db.User, rule *db.ListLdapRulesRow) {
	leads, err := h.Queries.ListDepartmentLeads(ctx)
	if err != nil {
		return
	}
	to, link := []uuid.UUID{}, "/team"
	for _, l := range leads {
		if l.DepartmentID == rule.DepartmentID && l.UserID != u.ID {
			to = append(to, l.UserID)
		}
	}
	if len(to) == 0 {
		if to, err = h.Queries.ListAdminUserIDs(ctx); err != nil {
			return
		}
		link = "/admin?section=ldap"
	}
	h.Notify.Send(ctx, to, NotifMsg{Kind: NotifLdapUser, Title: "Por ubicar en " + rule.DepartmentName + ": " + displayName(u),
		Body: "Llegó desde el dominio. Dale sus áreas y su nivel.", Link: link})
}

// ===== Reglas (admin) =====

type ldapRuleDTO struct {
	ID             uuid.UUID `json:"id"`
	GroupName      string    `json:"groupName"`
	GroupDN        string    `json:"groupDn"`
	DepartmentID   uuid.UUID `json:"departmentId"`
	DepartmentName string    `json:"departmentName"`
	// AreaName vacío = queda por ubicar.
	AreaName  string `json:"areaName"`
	LevelName string `json:"levelName"`
	Members   int32  `json:"members"`
}

func (h *LdapHandler) writeRules(w http.ResponseWriter, r *http.Request, status int) {
	rows, err := h.Queries.ListLdapRules(r.Context())
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer las reglas")
		return
	}
	out := make([]ldapRuleDTO, 0, len(rows))
	for _, x := range rows {
		d := ldapRuleDTO{ID: x.ID, GroupName: x.GroupName, GroupDN: x.GroupDn, DepartmentID: x.DepartmentID, DepartmentName: x.DepartmentName, Members: x.Members}
		if x.AreaActive {
			d.AreaName, d.LevelName = x.AreaName, x.LevelName
		}
		out = append(out, d)
	}
	writeData(w, status, out)
}

// Rules es GET /api/ldap/rules.
func (h *LdapHandler) Rules(w http.ResponseWriter, r *http.Request) {
	h.writeRules(w, r, http.StatusOK)
}

// session abre el directorio guardado o escribe el error.
func (h *LdapHandler) session(w http.ResponseWriter, r *http.Request) (*ldapauth.Session, bool) {
	dir, err := ldapDirectory(r.Context(), h.Queries, h.Crypto, h.Dial)
	if err != nil {
		problemdetails.Write(w, r, http.StatusConflict, "ldap-incomplete", err.Error())
		return nil, false
	}
	s, err := dir.Open()
	if err != nil {
		writeDirectoryError(w, r, err)
		return nil, false
	}
	return s, true
}

func writeDirectoryError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, ldapauth.ErrGroupNotFound) {
		problemdetails.Write(w, r, http.StatusNotFound, "ldap-group-not-found", err.Error())
		return
	}
	problemdetails.Write(w, r, http.StatusBadGateway, "directory-unavailable", err.Error())
}

// Groups es GET /api/ldap/groups?q=: los grupos del directorio cuyo nombre
// contiene lo escrito.
func (h *LdapHandler) Groups(w http.ResponseWriter, r *http.Request) {
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	defer s.Close()
	groups, more, err := s.SearchGroups(r.URL.Query().Get("q"))
	if err != nil {
		writeDirectoryError(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"groups": groups, "more": more})
}

type ldapRuleRequest struct {
	GroupID      string    `json:"groupId"`
	DepartmentID uuid.UUID `json:"departmentId"`
	// AreaCode vacío = queda por ubicar.
	AreaCode string `json:"areaCode"`
	LevelID  string `json:"levelId"`
}

// groupPeople lee el grupo y su gente habilitada, o escribe el error.
func (h *LdapHandler) groupPeople(w http.ResponseWriter, r *http.Request, id string) (g ldapauth.Group, people []ldapauth.Entry, more, ok bool) {
	s, ok := h.session(w, r)
	if !ok {
		return g, nil, false, false
	}
	defer s.Close()
	g, err := s.Group(id)
	if err == nil {
		people, more, err = s.Members(g)
	}
	if err != nil {
		writeDirectoryError(w, r, err)
		return g, nil, false, false
	}
	return g, enabledOnly(people), more, true
}

func enabledOnly(people []ldapauth.Entry) []ldapauth.Entry {
	return slices.DeleteFunc(people, func(e ldapauth.Entry) bool { return !e.Enabled })
}

// PreviewRule es POST /api/ldap/rules/preview {groupId}: cuánta gente
// habilitada tiene el grupo y cuántos ya entran con esa cuenta.
func (h *LdapHandler) PreviewRule(w http.ResponseWriter, r *http.Request) {
	var req ldapRuleRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	_, people, more, ok := h.groupPeople(w, r, req.GroupID)
	if !ok {
		return
	}
	accounts, err := h.Queries.ListLdapAccounts(r.Context())
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer las cuentas")
		return
	}
	linked := 0
	for _, u := range accounts {
		if slices.ContainsFunc(people, func(e ldapauth.Entry) bool { return sameDirectoryPerson(u, e) }) {
			linked++
		}
	}
	writeData(w, http.StatusOK, map[string]any{"members": len(people), "more": more, "accounts": linked})
}

// CreateRule es POST /api/ldap/rules. Le llega a cada persona cuando entra o
// en la próxima sincronización.
func (h *LdapHandler) CreateRule(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req ldapRuleRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	areas, levels, err := placementCatalog(ctx, h.Queries)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer las áreas")
		return
	}
	params := db.CreateLdapRuleParams{DepartmentID: req.DepartmentID}
	if req.AreaCode != "" {
		a, ok := areas[req.AreaCode]
		if !ok || a.DepartmentID != pgUUIDOf(req.DepartmentID) {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "elige un área encendida de ese departamento")
			return
		}
		params.AreaID = pgUUIDOf(a.ID)
		if req.LevelID != "" {
			l, ok := levels[req.LevelID]
			if !ok {
				problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "nivel inválido")
				return
			}
			params.LevelID = pgUUIDOf(l.ID)
		}
	}
	g, people, _, ok := h.groupPeople(w, r, req.GroupID)
	if !ok {
		return
	}
	params.GroupID, params.GroupDn, params.GroupName, params.Members = g.ID, g.DN, g.Name, int32(len(people)) //nolint:gosec // no hay dominios de 2.000 millones de personas
	if _, err := h.Queries.CreateLdapRule(ctx, params); err != nil {
		var pg *pgconn.PgError
		switch {
		case errors.As(err, &pg) && pg.Code == "23505":
			problemdetails.Write(w, r, http.StatusConflict, "duplicate-rule", "ese grupo ya tiene una regla: quítala primero")
		case isForeignKeyViolation(err):
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "elige un departamento")
		default:
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo crear la regla")
		}
		return
	}
	h.AuditLog.Log(ctx, "config.ldap.rule.create", audit.LevelWarn, audit.Success(), map[string]any{
		"group": g.Name, "groupDn": g.DN, "departmentId": req.DepartmentID.String(), "area": req.AreaCode, "members": len(people)})
	h.writeRules(w, r, http.StatusCreated)
}

// DeleteRule es DELETE /api/ldap/rules/{id}: la gente conserva sus áreas.
func (h *LdapHandler) DeleteRule(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "id inválido")
		return
	}
	cfg, cfgErr := h.Queries.GetLdapConfig(ctx)
	rules, err := h.Queries.ListLdapRules(ctx)
	if err != nil || cfgErr != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer las reglas")
		return
	}
	if cfg.RequireRule && len(rules) == 1 {
		problemdetails.Write(w, r, http.StatusConflict, "last-rule", "es la última regla y hoy solo entra quien está en una: cambia primero qué pasa con quien no está en ningún grupo")
		return
	}
	var gone db.DeleteLdapRuleRow
	err = pgx.BeginFunc(ctx, h.Auth.Pool, func(tx pgx.Tx) error {
		q := h.Queries.WithTx(tx)
		var err error
		if gone, err = q.DeleteLdapRule(ctx, id); err != nil {
			return err
		}
		return q.ForgetLdapDepartment(ctx, gone.DepartmentID)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "regla no encontrada")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo quitar la regla")
		return
	}
	h.AuditLog.Log(ctx, "config.ldap.rule.delete", audit.LevelWarn, audit.Success(), map[string]any{"group": gone.GroupName})
	h.writeRules(w, r, http.StatusOK)
}

// ===== Por ubicar (admin y jefatura del departamento) =====

type ldapPendingArea struct {
	Code string `json:"code"`
	Name string `json:"name"`
	// Shared: comparte equipo con las otras marcadas, se eligen juntas.
	Shared bool `json:"shared"`
}

type ldapPendingLevel struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type ldapPendingPerson struct {
	ID             uuid.UUID `json:"id"`
	Name           string    `json:"name"`
	Username       string    `json:"username"`
	DepartmentName string    `json:"departmentName"`
	// Areas: las de su departamento, para elegir.
	Areas []ldapPendingArea `json:"areas"`
	// Current: las que tiene hoy y deja al ubicarla (cambió de departamento).
	Current []string `json:"current"`
}

type ldapPendingDTO struct {
	People []ldapPendingPerson `json:"people"`
	Levels []ldapPendingLevel  `json:"levels"`
}

// mayPlace: un admin, o la jefatura de ese departamento (nunca a sí misma).
func (h *LdapHandler) mayPlace(ctx context.Context, department, person uuid.UUID) (bool, error) {
	me, ok := middleware.UserFromContext(ctx)
	if !ok {
		return false, nil
	}
	if me.Role == "admin" {
		return true, nil
	}
	leads, err := h.Queries.ListDepartmentLeads(ctx)
	if err != nil || me.ID == person {
		return false, err
	}
	return slices.ContainsFunc(leads, func(l db.ListDepartmentLeadsRow) bool { return l.DepartmentID == department && l.UserID == me.ID }), nil
}

// pending arma la lista que puede ver quien pregunta. Con LDAP apagado, vacía.
func (h *LdapHandler) pending(ctx context.Context) (ldapPendingDTO, error) {
	out := ldapPendingDTO{People: []ldapPendingPerson{}, Levels: []ldapPendingLevel{}}
	if !featureEnabled(ctx, h.Queries, ldapFeature) {
		return out, nil
	}
	rows, err := h.Queries.ListLdapPending(ctx)
	if err != nil || len(rows) == 0 {
		return out, err
	}
	areas, err := h.Queries.ListAreas(ctx)
	if err != nil {
		return out, err
	}
	levels, err := h.Queries.ListLevels(ctx)
	if err != nil {
		return out, err
	}
	for _, l := range levels {
		out.Levels = append(out.Levels, ldapPendingLevel{ID: l.ID, Name: l.Name})
	}
	for _, p := range rows {
		ok, err := h.mayPlace(ctx, p.DepartmentID, p.ID)
		if err != nil {
			return out, err
		}
		if !ok || p.Role != db.UserRoleUser {
			continue
		}
		now, err := placementOf(ctx, h.Queries, p.ID)
		if err != nil {
			return out, err
		}
		person := ldapPendingPerson{ID: p.ID, Name: p.Name, Username: p.Username, DepartmentName: p.DepartmentName, Areas: []ldapPendingArea{}, Current: []string{}}
		for _, a := range areas {
			if a.Active && a.DepartmentID == pgUUIDOf(p.DepartmentID) {
				person.Areas = append(person.Areas, ldapPendingArea{Code: a.Code, Name: a.Name, Shared: a.SharesTeam})
			}
			if slices.ContainsFunc(now.Areas, func(x placementArea) bool { return x.Code == a.Code }) {
				person.Current = append(person.Current, a.Name)
			}
		}
		out.People = append(out.People, person)
	}
	return out, nil
}

// Pending es GET /api/ldap/pending.
func (h *LdapHandler) Pending(w http.ResponseWriter, r *http.Request) {
	out, err := h.pending(r.Context())
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer quién está por ubicar")
		return
	}
	writeData(w, http.StatusOK, out)
}

var errAlreadyPlaced = errors.New("ya la ubicaron")

// Place es PUT /api/ldap/pending/{id} {areas, levelId}: la deja en esas áreas
// de su departamento, con ese nivel, y sale de las que tenía.
func (h *LdapHandler) Place(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req struct {
		Areas   []string `json:"areas"`
		LevelID string   `json:"levelId"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	var person db.User
	if err == nil {
		person, err = h.Queries.GetUserByID(ctx, id)
	}
	if err != nil || !person.LdapPending || !person.LdapDepartmentID.Valid || person.Role != db.UserRoleUser || !featureEnabled(ctx, h.Queries, ldapFeature) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "esa persona ya no está por ubicar")
		return
	}
	department := uuid.UUID(person.LdapDepartmentID.Bytes)
	if ok, err := h.mayPlace(ctx, department, id); err != nil || !ok {
		problemdetails.Write(w, r, http.StatusForbidden, "not-department-lead", "solo la ubica la jefatura de su departamento o un administrador")
		return
	}
	areas, levels, err := placementCatalog(ctx, h.Queries)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer las áreas")
		return
	}
	slices.Sort(req.Areas)
	codes := slices.Compact(req.Areas)
	if len(codes) == 0 || slices.ContainsFunc(codes, func(c string) bool { return areas[c].DepartmentID != person.LdapDepartmentID }) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "elige al menos un área de su departamento")
		return
	}
	if _, ok := levels[req.LevelID]; req.LevelID != "" && !ok {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "nivel inválido")
		return
	}
	actor, _ := middleware.UserFromContext(ctx)
	err = pgx.BeginFunc(ctx, h.Auth.Pool, func(tx pgx.Tx) error {
		q := h.Queries.WithTx(tx)
		n, err := q.ClaimLdapPending(ctx, db.ClaimLdapPendingParams{ID: id, DepartmentID: department})
		if err != nil {
			return err
		}
		if n == 0 {
			return errAlreadyPlaced
		}
		return placeIn(ctx, q, id, codes, req.LevelID, areas, levels, actor.ID)
	})
	if errors.Is(err, errAlreadyPlaced) {
		problemdetails.Write(w, r, http.StatusConflict, "already-placed", "alguien la ubicó recién")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo ubicar a la persona")
		return
	}
	h.AuditLog.Log(ctx, "user.placement.ldap", audit.LevelInfo, audit.Success(), map[string]any{
		"userId": id.String(), "username": person.Username, "areas": codes, "level": levels[req.LevelID].Name})
	h.Pending(w, r)
}
