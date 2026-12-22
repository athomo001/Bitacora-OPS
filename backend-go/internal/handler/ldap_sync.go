package handler

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/ldapauth"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Sincronización con el directorio (spec/20): se entera de quién llega, cambia
// de departamento o se va sin esperar a que entre. Primero arma el plan
// completo y después lo aplica: si algo falla al leer, no se toca nada.

const (
	ldapNew     = "new"     // está en un grupo con regla y no tiene cuenta
	ldapMove    = "move"    // pasa a otro departamento
	ldapLeft    = "left"    // ya no está en ningún grupo con regla
	ldapDisable = "disable" // deshabilitada o borrada en el dominio

	// Motivos para detenerse sin tocar nada.
	ldapStopMass  = "mass"  // desactivaría a demasiada gente
	ldapStopEmpty = "empty" // un grupo que tenía gente llega vacío
	ldapStopLarge = "large" // un grupo no se alcanza a leer entero
)

type ldapChange struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	From       string `json:"from,omitempty"`
	Department string `json:"department,omitempty"`
	// Area: entra directo a esa área; vacío = queda por ubicar.
	Area string `json:"area,omitempty"`

	user  db.User
	entry ldapauth.Entry
	rule  *db.ListLdapRulesRow
}

type ldapPlan struct {
	Changes []ldapChange `json:"changes"`
	// Stopped: por qué no se aplica sola (vacío = se puede). Group: el grupo del problema.
	Stopped string `json:"stopped,omitempty"`
	Group   string `json:"group,omitempty"`

	rules []db.RefreshLdapRuleParams
	seen  []ldapChange // la cuenta y cómo la vio el directorio, para guardar su DN si cambió
}

// tooManyOut: más del 10 % de las cuentas del dominio, y más de una.
func tooManyOut(out, accounts int) bool { return out > 1 && out*10 > accounts }

// shortcut: una consulta al directorio por cuenta vinculada, pasar a leerlas
// por tandas si el dominio tiene miles.
func (h *LdapHandler) plan(ctx context.Context) (ldapPlan, error) {
	p := ldapPlan{Changes: []ldapChange{}}
	rules, err := h.Queries.ListLdapRules(ctx)
	if err != nil {
		return p, err
	}
	accounts, err := h.Queries.ListLdapAccounts(ctx)
	if err != nil {
		return p, err
	}
	departments, err := h.Queries.ListDepartments(ctx)
	if err != nil {
		return p, err
	}
	name := map[pgtype.UUID]string{}
	for _, d := range departments {
		name[pgUUIDOf(d.ID)] = d.Name
	}
	dir, err := ldapDirectory(ctx, h.Queries, h.Crypto, h.Dial)
	if err != nil {
		return p, err
	}
	s, err := dir.Open()
	if err != nil {
		return p, err
	}
	defer s.Close()

	groupsOf := map[string][]ldapauth.Group{} // Key de la persona → sus grupos con regla
	var people []ldapauth.Entry
	for _, r := range rules {
		g, err := s.Group(r.GroupID)
		var found []ldapauth.Entry
		more := false
		if err == nil {
			found, more, err = s.Members(g)
		} else if errors.Is(err, ldapauth.ErrGroupNotFound) {
			g, err = ldapauth.Group{ID: r.GroupID, DN: r.GroupDn, Name: r.GroupName}, nil // lo borraron: es un grupo vacío
		}
		if err != nil {
			return p, err
		}
		if more {
			p.Stopped, p.Group = ldapStopLarge, r.GroupName
			return p, nil
		}
		found = enabledOnly(found)
		if len(found) == 0 && r.Members > 0 && p.Stopped == "" {
			p.Stopped, p.Group = ldapStopEmpty, r.GroupName
		}
		p.rules = append(p.rules, db.RefreshLdapRuleParams{ID: r.ID, GroupDn: g.DN, GroupName: g.Name, Members: int32(len(found))}) //nolint:gosec // no hay dominios de 2.000 millones de personas
		for _, e := range found {
			if groupsOf[e.Key()] == nil {
				people = append(people, e)
			}
			groupsOf[e.Key()] = append(groupsOf[e.Key()], g)
		}
	}

	known := map[string]bool{}
	out := 0
	for _, u := range accounts {
		e, err := s.FindByID(u.LdapGuid.String, u.LdapDn.String)
		if errors.Is(err, ldapauth.ErrNotFound) && !u.LdapGuid.Valid {
			// Sin identidad guardada pudo ser solo un cambio de carpeta: si su
			// usuario sigue ahí no es una baja, y al entrar se aclara quién es.
			if _, again := s.Find(u.Username); again == nil {
				continue
			} else if !errors.Is(again, ldapauth.ErrNotFound) {
				err = again
			}
		}
		switch {
		case errors.Is(err, ldapauth.ErrAmbiguous):
			continue // un error del directorio, no una baja
		case errors.Is(err, ldapauth.ErrNotFound), err == nil && !e.Enabled:
			out++
			p.Changes = append(p.Changes, ldapChange{Kind: ldapDisable, Name: displayName(u), user: u})
			continue
		case err != nil:
			return p, err
		}
		known[e.Key()] = true
		p.seen = append(p.seen, ldapChange{user: u, entry: e})
		rule := matchLdapRule(rules, groupsOf[e.Key()], u.LdapDepartmentID)
		switch {
		case rule == nil && u.LdapDepartmentID.Valid:
			p.Changes = append(p.Changes, ldapChange{Kind: ldapLeft, Name: displayName(u), From: name[u.LdapDepartmentID], user: u})
		case rule != nil && u.LdapDepartmentID != pgUUIDOf(rule.DepartmentID):
			p.Changes = append(p.Changes, ldapChange{Kind: ldapMove, Name: displayName(u), From: name[u.LdapDepartmentID], Department: rule.DepartmentName, user: u, rule: rule})
		}
	}
	for _, e := range people {
		// Sin correo no se puede crear; con una cuenta hecha a mano, se vincula cuando entra.
		if known[e.Key()] || e.Email == "" || e.Username == "" {
			continue
		}
		has, err := h.hasAccount(ctx, e)
		if err != nil {
			return p, err
		}
		if has {
			continue
		}
		rule := matchLdapRule(rules, groupsOf[e.Key()], pgtype.UUID{})
		c := ldapChange{Kind: ldapNew, Name: cmp.Or(e.Name, e.Username), Department: rule.DepartmentName, entry: e, rule: rule}
		if rule.AreaActive {
			c.Area = rule.AreaName
		}
		p.Changes = append(p.Changes, c)
	}
	if p.Stopped == "" && tooManyOut(out, len(accounts)) {
		p.Stopped = ldapStopMass
	}
	return p, nil
}

// hasAccount: esa persona ya tiene cuenta (activa o no), vinculada o hecha a mano.
func (h *LdapHandler) hasAccount(ctx context.Context, e ldapauth.Entry) (bool, error) {
	_, err := h.Queries.GetUserByLdapIdentity(ctx, db.GetUserByLdapIdentityParams{Guid: directoryGUID(e), Dn: e.DN})
	for _, key := range []string{e.Username, e.Email} {
		if errors.Is(err, pgx.ErrNoRows) {
			_, err = h.Queries.GetUserForLogin(ctx, key)
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// apply hace lo que dice el plan y devuelve cuántas personas fallaron: se
// registran y se reintentan en la próxima vuelta.
func (h *LdapHandler) apply(ctx context.Context, p ldapPlan) int {
	failed := 0
	var left []string
	for _, c := range p.Changes {
		var err error
		switch c.Kind {
		case ldapNew:
			u, fail := h.Auth.createDirectoryAccount(ctx, c.entry, c.entry.Username)
			if fail != nil {
				err = errors.New(fail.reason)
			} else {
				err = h.Auth.applyLdapRule(ctx, u, c.rule)
			}
		case ldapMove:
			err = h.Auth.applyLdapRule(ctx, c.user, c.rule)
		case ldapLeft:
			if _, err = h.Queries.SetUserLdapDepartment(ctx, db.SetUserLdapDepartmentParams{ID: c.user.ID}); err == nil {
				left = append(left, c.Name)
			}
		case ldapDisable:
			if err = h.Queries.DeactivateUser(ctx, c.user.ID); err == nil {
				h.AuditLog.Log(ctx, "users.deactivate", audit.LevelWarn, audit.Success(), map[string]any{
					"userId": c.user.ID.String(), "username": c.user.Username, "reason": "ya no está habilitada en el dominio"})
			}
		}
		if err != nil {
			failed++
			h.AuditLog.Log(ctx, "ldap.sync.person", audit.LevelWarn, audit.Failure(err.Error()), map[string]any{"name": c.Name, "change": c.Kind})
		}
	}
	for _, c := range p.seen {
		h.Auth.refreshIdentity(ctx, c.user, c.entry)
	}
	for _, r := range p.rules {
		logged("RefreshLdapRule", h.Queries.RefreshLdapRule(ctx, r))
	}
	if len(left) > 0 {
		h.noticeAdmins(ctx, "Ya no están en ningún grupo con regla", strings.Join(left, ", ")+". Conservan sus áreas: revísalas en Usuarios y grupos.", "/admin?section=access")
	}
	return failed
}

func (h *LdapHandler) noticeAdmins(ctx context.Context, title, body, link string) {
	if admins, err := h.Queries.ListAdminUserIDs(ctx); err == nil {
		h.Auth.Notify.Send(ctx, admins, NotifMsg{Kind: NotifLdapUser, Title: title, Body: body, Link: link})
	}
}

// ldapSyncResult queda en ldap_config.last_sync.
type ldapSyncResult struct {
	Error   string `json:"error,omitempty"`
	Stopped string `json:"stopped,omitempty"`
	Group   string `json:"group,omitempty"`
	// Changes: cuántos hizo (o haría, si se detuvo). Failed: cuántos no pudo.
	Changes int `json:"changes"`
	Failed  int `json:"failed"`
}

// sync arma el plan y lo aplica si puede (force: aunque desactive a muchos o
// llegue un grupo vacío). Avisa solo la primera vez que se detiene por lo mismo.
func (h *LdapHandler) sync(ctx context.Context, force bool, trigger string) (ldapSyncResult, error) {
	var last ldapSyncResult
	if c, err := h.Queries.GetLdapConfig(ctx); err == nil {
		_ = json.Unmarshal(c.LastSync, &last)
	}
	p, err := h.plan(ctx)
	res := ldapSyncResult{Stopped: p.Stopped, Group: p.Group, Changes: len(p.Changes)}
	switch {
	case err != nil:
		res = ldapSyncResult{Error: err.Error()}
	case p.Stopped == "" || (force && p.Stopped != ldapStopLarge):
		res.Stopped, res.Group = "", ""
		res.Failed = h.apply(ctx, p)
	case last.Stopped != p.Stopped || last.Group != p.Group:
		h.noticeAdmins(ctx, "La revisión del dominio se detuvo", "No se cambió nada. Revísala en Administración → LDAP → Sincronización.", "/admin?section=ldap")
	}
	raw, _ := json.Marshal(res)
	logged("RecordLdapSync", h.Queries.RecordLdapSync(ctx, raw))
	// La revisión de cada hora solo se registra si pasó algo nuevo.
	if trigger == "manual" || (res.Changes > 0 && res.Stopped == "") || res.Error != last.Error || res.Stopped != last.Stopped {
		outcome := audit.Success()
		if res.Error != "" || res.Stopped != "" {
			outcome = audit.Failure(cmp.Or(res.Error, res.Stopped))
		}
		h.AuditLog.Log(ctx, "ldap.sync", audit.LevelInfo, outcome, map[string]any{"trigger": trigger, "forced": force, "changes": res.Changes, "failed": res.Failed, "group": res.Group})
	}
	return res, err
}

// SyncTick es la revisión de cada hora. Sin la funcionalidad o sin el
// interruptor no hace nada.
func (h *LdapHandler) SyncTick(ctx context.Context) error {
	c, err := h.Queries.GetLdapConfig(ctx)
	if err != nil || !c.SyncEnabled || !featureEnabled(ctx, h.Queries, ldapFeature) {
		return err
	}
	_, err = h.sync(ctx, false, "periodic")
	return err
}

// SyncPreview es GET /api/ldap/sync: qué cambiaría ahora, sin tocar nada.
func (h *LdapHandler) SyncPreview(w http.ResponseWriter, r *http.Request) {
	p, err := h.plan(r.Context())
	if err != nil {
		writeDirectoryError(w, r, err)
		return
	}
	writeData(w, http.StatusOK, p)
}

// SyncNow es POST /api/ldap/sync {force}: «Aplicar ahora».
func (h *LdapHandler) SyncNow(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Force bool `json:"force"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	res, err := h.sync(r.Context(), req.Force, "manual")
	if err != nil {
		writeDirectoryError(w, r, err)
		return
	}
	writeData(w, http.StatusOK, res)
}

// SetOptions es PUT /api/ldap/options {requireRule, syncEnabled}.
func (h *LdapHandler) SetOptions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req struct {
		RequireRule bool `json:"requireRule"`
		SyncEnabled bool `json:"syncEnabled"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	rules, err := h.Queries.ListLdapRules(ctx)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer las reglas")
		return
	}
	if req.RequireRule && len(rules) == 0 {
		problemdetails.Write(w, r, http.StatusConflict, "no-rules", "crea una regla antes: si no, nadie del dominio podría entrar")
		return
	}
	if err := h.Queries.SetLdapOptions(ctx, db.SetLdapOptionsParams{RequireRule: req.RequireRule, SyncEnabled: req.SyncEnabled}); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar")
		return
	}
	h.AuditLog.Log(ctx, "config.ldap.options", audit.LevelWarn, audit.Success(), map[string]any{"requireRule": req.RequireRule, "syncEnabled": req.SyncEnabled})
	h.GetConfig(w, r)
}

// ===== Probar un usuario =====

type ldapUserReport struct {
	Found bool `json:"found"`
	// Reason: por qué no puede entrar (vacío = puede): not_found, ambiguous,
	// disabled, no_rule, no_email, inactive (desactivada en la Bitácora) o
	// local (su cuenta es solo local).
	Reason   string `json:"reason,omitempty"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Email    string `json:"email"`
	DN       string `json:"dn"`
	// Groups: todos los del directorio, también los heredados.
	Groups     []string `json:"groups"`
	Department string   `json:"department,omitempty"`
	Via        string   `json:"via,omitempty"`
	// Account: ya tiene cuenta en la Bitácora; Areas, las que tiene.
	Account bool     `json:"account"`
	Areas   []string `json:"areas"`
	// Como en Kudawiki: si está habilitada, su identificador fijo, los nombres
	// de sus atributos (no sus valores), los que faltan, el filtro usado, el
	// servidor que respondió, a quiénes encuentra si hay más de uno, y sus
	// grupos con su ubicación.
	Enabled     bool             `json:"enabled"`
	ID          string           `json:"id,omitempty"`
	Attributes  []string         `json:"attributes"`
	Missing     []string         `json:"missing"`
	Filter      string           `json:"filter"`
	Server      string           `json:"server"`
	DNs         []string         `json:"dns,omitempty"`
	GroupDetail []ldapauth.Group `json:"groupDetail"`
}

// TestUser es POST /api/ldap/test-user {username}: cómo ve el directorio a
// esa persona y qué recibiría al entrar. No pide su contraseña ni cambia nada.
func (h *LdapHandler) TestUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req struct {
		Username string `json:"username"`
	}
	if err := decodeJSON(w, r, &req); err != nil || strings.TrimSpace(req.Username) == "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "escribe un usuario o un correo")
		return
	}
	s, ok := h.session(w, r)
	if !ok {
		return
	}
	defer s.Close()
	h.AuditLog.Log(ctx, "config.ldap.test", audit.LevelInfo, audit.Success(), map[string]any{"username": req.Username})
	out := ldapUserReport{Groups: []string{}, Areas: []string{}, Attributes: []string{}, Missing: []string{}, GroupDetail: []ldapauth.Group{}}
	in, err := s.Inspect(req.Username)
	e := in.Entry
	out.Filter, out.Server, out.DNs = in.Filter, in.Server, in.DNs
	switch {
	case errors.Is(err, ldapauth.ErrNotFound):
		out.Reason = "not_found"
	case errors.Is(err, ldapauth.ErrAmbiguous):
		out.Reason = "ambiguous"
	case err != nil:
		writeDirectoryError(w, r, err)
		return
	}
	if out.Reason != "" {
		writeData(w, http.StatusOK, out)
		return
	}
	out.Found, out.Name, out.Username, out.Email, out.DN = true, e.Name, e.Username, e.Email, e.DN
	out.Enabled, out.ID, out.Attributes, out.Missing = e.Enabled, in.ID, in.Attributes, in.Missing
	groups, err := s.Groups(e)
	if err != nil {
		writeDirectoryError(w, r, err)
		return
	}
	for _, g := range groups {
		out.Groups = append(out.Groups, g.Name)
		out.GroupDetail = append(out.GroupDetail, g)
	}
	cfg, cfgErr := h.Queries.GetLdapConfig(ctx)
	rules, err := h.Queries.ListLdapRules(ctx)
	if err != nil || cfgErr != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer las reglas")
		return
	}
	u, has := h.Auth.matchDirectoryAccount(ctx, e, false, db.User{})
	rule := matchLdapRule(rules, groups, u.LdapDepartmentID)
	if rule != nil {
		out.Department, out.Via = rule.DepartmentName, rule.GroupName
	}
	if has {
		out.Account = true
		if out.Areas, err = h.areaSummary(ctx, u); err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer sus áreas")
			return
		}
	}
	switch {
	case !e.Enabled:
		out.Reason = "disabled"
	case has && !u.Active:
		out.Reason = "inactive"
	case has && isDualAccount(u):
	case has && u.AuthSource == authSourceLocal:
		out.Reason = "local"
	case rule == nil && cfg.RequireRule:
		out.Reason = "no_rule"
	case !has && e.Email == "":
		out.Reason = "no_email"
	}
	writeData(w, http.StatusOK, out)
}

// areaSummary: sus áreas con su nivel («Área 1 (Nivel 2)»).
func (h *LdapHandler) areaSummary(ctx context.Context, u db.User) ([]string, error) {
	areas, levels, err := placementCatalog(ctx, h.Queries)
	if err != nil {
		return nil, err
	}
	now, err := placementOf(ctx, h.Queries, u.ID)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, a := range now.Areas {
		text := areas[a.Code].Name
		if a.LevelID != "" {
			text += " (" + levels[a.LevelID].Name + ")"
		}
		out = append(out, text)
	}
	slices.Sort(out)
	return out, nil
}
