package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/crypto"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/escalation"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/modules"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// EscalationHandler es el motor de escalamiento unificado SOC/NOC de la Fase 7
// (spec/04-contratos-api.md "Escalamiento NOC/SOC", docs/adr/0004): resolver a
// quién avisar, registrar cada intento de contacto (inmutable) y despachar el
// aviso por correo. La app nunca llama por teléfono: el operador llama desde
// su teléfono y la app solo registra el resultado (ver memoria del proyecto:
// "no es una central telefónica").
type EscalationHandler struct {
	// DB: transacciones (lista de personas de un pool).
	DB       txBeginner
	Queries  *db.Queries
	Crypto   *crypto.Box
	AuditLog *audit.Logger
	Modules  middleware.ModuleAccess
	Now      func() time.Time
	// ClientNotice: una ventana que afecta a un cliente le deja al CSM a
	// cargo la tarea «Avisar al cliente» (Gestión, spec/16 §4.6); nil = no.
	ClientNotice func(ctx context.Context, client uuid.UUID, title string, start time.Time, actor uuid.UUID)
}

func (h *EscalationHandler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// scope es exactamente uno de serviceId / assetId / territorialUnitId.
type scope struct {
	ServiceID         *uuid.UUID `json:"serviceId,omitempty"`
	AssetID           *uuid.UUID `json:"assetId,omitempty"`
	TerritorialUnitID *uuid.UUID `json:"territorialUnitId,omitempty"`
}

func (s scope) count() int {
	n := 0
	for _, p := range []*uuid.UUID{s.ServiceID, s.AssetID, s.TerritorialUnitID} {
		if p != nil {
			n++
		}
	}
	return n
}

func (s scope) module() modules.Module {
	if s.ServiceID != nil {
		return modules.SOC
	}
	return modules.NOC
}

func scopeFromQuery(r *http.Request) (scope, error) {
	var s scope
	for key, dst := range map[string]**uuid.UUID{"serviceId": &s.ServiceID, "assetId": &s.AssetID, "territorialUnitId": &s.TerritorialUnitID} {
		if raw := r.URL.Query().Get(key); raw != "" {
			id, err := uuid.Parse(raw)
			if err != nil {
				return s, fmt.Errorf("%s inválido", key)
			}
			*dst = &id
		}
	}
	return s, nil
}

// checkModule aplica el mismo gate que middleware.RequireModule, pero según
// el scope del request: serviceId es SOC, assetId/territorialUnitId es NOC
// (spec/01-arquitectura.md sección 5: "se gatean por el tipo de scope que
// reciben"). Devuelve false y ya escribió el 403 si no corresponde.
func (h *EscalationHandler) checkModule(w http.ResponseWriter, r *http.Request, s scope) bool {
	ctx := r.Context()
	flags, err := h.Modules.InstanceFlags(ctx)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer la configuración de módulos")
		return false
	}
	m := s.module()
	if !flags.Enabled(m) {
		problemdetails.Write(w, r, http.StatusForbidden, "module-disabled", "el módulo "+string(m)+" está desactivado en esta instalación")
		return false
	}
	user, _ := middleware.UserFromContext(ctx)
	if user.Role == "admin" {
		return true
	}
	scopes, err := h.Modules.UserModuleAreaCodes(ctx, user.ID)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el alcance del usuario")
		return false
	}
	if modules.EffectiveScope(flags, scopes).Includes(m) {
		return true
	}
	// 9e: quien está en un área propia (TI, Infra…) usa el escalamiento de
	// su área aunque no sea Operativo de SOC/NOC; qué políticas ve y edita lo
	// decide el área dueña de cada una.
	areas, err := h.Queries.ListUserAreaCodes(ctx, user.ID)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el alcance del usuario")
		return false
	}
	if slices.ContainsFunc(areas, func(c string) bool { return c != string(modules.SOC) && c != string(modules.NOC) }) {
		return true
	}
	problemdetails.Write(w, r, http.StatusForbidden, "module-not-in-scope", "tu grupo de permisos no incluye el módulo "+string(m))
	return false
}

// ===== DTOs de resolución (forma de spec/04: la misma para SOC y NOC, HU-2) =====

type resolvedChannelDTO struct {
	ChannelType string  `json:"channelType"`
	Value       string  `json:"value"`
	Label       *string `json:"label,omitempty"`
	Preferred   bool    `json:"preferred"`
	// Href es la acción directa lista para el botón (HU-1z): tel:, https://wa.me/, sms:, mailto:.
	Href string `json:"href,omitempty"`
}

type resolvedMemberDTO struct {
	ID            uuid.UUID            `json:"id"` // team_member id
	ContactID     *uuid.UUID           `json:"contactId,omitempty"`
	UserID        *uuid.UUID           `json:"userId,omitempty"`
	Name          string               `json:"name"`
	Position      *string              `json:"position,omitempty"`
	Specialty     *string              `json:"specialty,omitempty"`
	Organization  *string              `json:"organization,omitempty"`
	RoleInTeam    string               `json:"roleInTeam"`
	RecipientType string               `json:"recipientType"`
	Priority      int32                `json:"priority"`
	OnCallNow     bool                 `json:"onCallNow"` // Fase 8: true si el equipo tiene rotación activa y este es quien está de guardia ahora
	Channels      []resolvedChannelDTO `json:"channels"`
	// Pool: la persona viene de un pool del nivel (TI-Nexo…), que se llama
	// en orden (PoolPosition); el id es el de la persona dentro del pool.
	Pool         *resolvedPoolDTO `json:"pool,omitempty"`
	PoolPosition int32            `json:"poolPosition,omitempty"`
}

type resolvedPoolDTO struct {
	ID           uuid.UUID `json:"id"`
	Name         string    `json:"name"`
	Organization *string   `json:"organization,omitempty"`
}

type resolvedTeamDTO struct {
	ID           uuid.UUID `json:"id"`
	Name         string    `json:"name"`
	Kind         string    `json:"kind"`
	Audience     string    `json:"audience"`
	Organization *struct {
		Name string `json:"name"`
		Type string `json:"type"`
	} `json:"organization,omitempty"`
	Members []resolvedMemberDTO `json:"members"`
}

type resolvedStepDTO struct {
	Order                     int32           `json:"order"`
	Mode                      string          `json:"mode"`
	WaitBeforeEscalateMinutes int32           `json:"waitBeforeEscalateMinutes"`
	Team                      resolvedTeamDTO `json:"team"`
}

type resolvedUnitDTO struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Code string    `json:"code"`
	Kind string    `json:"kind"`
}

type resolutionDTO struct {
	ResolvedVia  string            `json:"resolvedVia"`
	PolicyID     *uuid.UUID        `json:"policyId,omitempty"`
	ResolvedUnit *resolvedUnitDTO  `json:"resolvedUnit,omitempty"`
	Scope        scope             `json:"scope"`
	Steps        []resolvedStepDTO `json:"steps"`
	// Reminder: el Recordatorio del cliente bajo el flujo ("Llamar 3 veces…").
	Reminder *string `json:"reminder,omitempty"`
	// CanEdit: quien mira puede editar estos llamados (jefatura, N2 o más, admin).
	CanEdit bool `json:"canEdit"`

	unitPath []uuid.UUID       // camino territorial (para ventanas de mantenimiento)
	steps    []escalation.Step // lo mismo en el modelo puro (para Next/Recipients)
	members  map[uuid.UUID]memberInfo
	// stepTitles: el nombre del llamado ("1er llamado") por orden, si tiene.
	stepTitles map[int32]string
}

type memberInfo struct {
	dto    resolvedMemberDTO
	stepOr int32
}

// channelHref arma la acción directa de un canal (HU-1z).
func channelHref(channelType, value string) string {
	digits := strings.TrimPrefix(normalizeDigits(value), "+")
	switch channelType {
	case "call":
		return "tel:" + normalizeDigits(value)
	case "sms":
		return "sms:" + normalizeDigits(value)
	case "whatsapp":
		if digits == "" {
			return ""
		}
		return "https://wa.me/" + digits
	case "email":
		return "mailto:" + value
	}
	return ""
}

func normalizeDigits(v string) string {
	var b strings.Builder
	for i, r := range strings.TrimSpace(v) {
		if (r >= '0' && r <= '9') || (r == '+' && i == 0) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var errNoPolicy = errors.New("no hay política de escalamiento ni cobertura aplicable")

// resolve implementa GET /api/escalation/resolve y es la base de notify y
// actions: misma resolución en los tres (un solo motor, docs/adr/0004).
func (h *EscalationHandler) resolve(ctx context.Context, s scope) (*resolutionDTO, error) {
	res := &resolutionDTO{Scope: s, members: map[uuid.UUID]memberInfo{}}
	var choice escalation.Choice

	switch {
	case s.ServiceID != nil:
		pid, err := h.Queries.FindPolicyByService(ctx, pgtype.UUID{Bytes: *s.ServiceID, Valid: true})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errNoPolicy
		}
		if err != nil {
			return nil, err
		}
		choice = escalation.Choice{Via: escalation.ViaService, PolicyID: &pid}
	default:
		unitID := uuid.Nil
		var assetPolicy *uuid.UUID
		if s.AssetID != nil {
			asset, err := h.Queries.GetAssetForResolve(ctx, *s.AssetID)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, errNotFoundScope
			}
			if err != nil {
				return nil, err
			}
			// Un equipo sin localidad (000040) solo escala por su propia política.
			if asset.TerritorialUnitID.Valid {
				unitID = uuid.UUID(asset.TerritorialUnitID.Bytes)
			}
			if pid, err := h.Queries.FindPolicyByAsset(ctx, pgtype.UUID{Bytes: asset.ID, Valid: true}); err == nil {
				assetPolicy = &pid
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return nil, err
			}
		} else {
			unitID = *s.TerritorialUnitID
		}
		ancestors, err := h.Queries.ListUnitAncestors(ctx, unitID)
		if err != nil {
			return nil, err
		}
		if len(ancestors) == 0 && assetPolicy == nil {
			return nil, errNotFoundScope
		}
		unitIDs := make([]uuid.UUID, 0, len(ancestors))
		for _, a := range ancestors {
			unitIDs = append(unitIDs, a.ID)
		}
		res.unitPath = unitIDs
		policies, err := h.Queries.ListPoliciesForUnits(ctx, unitIDs)
		if err != nil {
			return nil, err
		}
		coverage, err := h.Queries.ListCoverageForUnits(ctx, unitIDs)
		if err != nil {
			return nil, err
		}
		policyByUnit := map[uuid.UUID]uuid.UUID{}
		for _, p := range policies {
			policyByUnit[uuid.UUID(p.TerritorialUnitID.Bytes)] = p.ID
		}
		coverageByUnit := map[uuid.UUID][]escalation.CoverageTeam{}
		for _, c := range coverage {
			coverageByUnit[c.TerritorialUnitID] = append(coverageByUnit[c.TerritorialUnitID], escalation.CoverageTeam{TeamID: c.TeamID, Priority: c.Priority})
		}
		levels := make([]escalation.Level, 0, len(ancestors))
		for _, a := range ancestors {
			l := escalation.Level{UnitID: a.ID, Coverage: coverageByUnit[a.ID]}
			if pid, ok := policyByUnit[a.ID]; ok {
				pid := pid
				l.PolicyID = &pid
			}
			levels = append(levels, l)
		}
		var ok bool
		choice, ok = escalation.Choose(assetPolicy, levels)
		if !ok {
			return nil, errNoPolicy
		}
		if choice.UnitID != nil {
			for _, a := range ancestors {
				if a.ID == *choice.UnitID {
					res.ResolvedUnit = &resolvedUnitDTO{ID: a.ID, Name: a.Name, Code: a.Code, Kind: string(a.Kind)}
				}
			}
		}
	}

	res.ResolvedVia = string(choice.Via)
	res.PolicyID = choice.PolicyID
	var steps []escalation.Step
	if choice.PolicyID != nil {
		if policy, err := h.Queries.GetPolicy(ctx, *choice.PolicyID); err == nil && strings.TrimSpace(policy.Reminder.String) != "" {
			res.Reminder = &policy.Reminder.String
		}
		rows, err := h.Queries.ListPolicySteps(ctx, []uuid.UUID{*choice.PolicyID})
		if err != nil {
			return nil, err
		}
		for _, st := range rows {
			steps = append(steps, escalation.Step{Order: st.StepOrder, TeamID: st.TeamID, Mode: escalation.Mode(st.Mode), WaitMinutes: st.WaitBeforeEscalateMinutes})
			if title := strings.TrimSpace(st.Title.String); title != "" {
				if res.stepTitles == nil {
					res.stepTitles = map[int32]string{}
				}
				res.stepTitles[st.StepOrder] = title
			}
		}
	} else {
		steps = escalation.CoverageSteps(choice.Coverage)
	}
	if err := h.fillSteps(ctx, res, steps); err != nil {
		return nil, err
	}
	return res, nil
}

var errNotFoundScope = errors.New("el servicio, activo o unidad territorial no existe")

// fillSteps carga equipos, miembros y canales (con el valor descifrado y el
// preferido primero) de todos los pasos en pocas queries.
func (h *EscalationHandler) fillSteps(ctx context.Context, res *resolutionDTO, steps []escalation.Step) error {
	teamIDs := make([]uuid.UUID, 0, len(steps))
	for _, st := range steps {
		teamIDs = append(teamIDs, st.TeamID)
	}
	teams, err := h.Queries.ListTeamsForResolve(ctx, teamIDs)
	if err != nil {
		return err
	}
	teamByID := map[uuid.UUID]db.ListTeamsForResolveRow{}
	for _, t := range teams {
		teamByID[t.ID] = t
	}
	members, err := h.Queries.ListMembersForTeams(ctx, teamIDs)
	if err != nil {
		return err
	}
	poolMembers, err := h.Queries.ListPoolMembersForTeams(ctx, teamIDs)
	if err != nil {
		return err
	}
	var contactIDs, userIDs []uuid.UUID
	for _, m := range members {
		if m.ContactID.Valid {
			contactIDs = append(contactIDs, uuid.UUID(m.ContactID.Bytes))
		}
		if m.UserID.Valid {
			userIDs = append(userIDs, uuid.UUID(m.UserID.Bytes))
		}
	}
	for _, m := range poolMembers {
		if m.ContactID.Valid {
			contactIDs = append(contactIDs, uuid.UUID(m.ContactID.Bytes))
		}
		if m.UserID.Valid {
			userIDs = append(userIDs, uuid.UUID(m.UserID.Bytes))
		}
	}
	poolsByTeam := map[uuid.UUID][]db.ListPoolMembersForTeamsRow{}
	for _, m := range poolMembers {
		poolsByTeam[m.TeamID] = append(poolsByTeam[m.TeamID], m)
	}
	channelsByOwner := map[uuid.UUID][]resolvedChannelDTO{}
	addChannels := func(chans []db.ContactChannel) {
		for _, c := range chans {
			owner := c.ContactID
			if !owner.Valid {
				owner = c.UserID
			}
			value, err := h.Crypto.Decrypt(c.ValueEncrypted)
			if err != nil {
				continue
			}
			channelsByOwner[uuid.UUID(owner.Bytes)] = append(channelsByOwner[uuid.UUID(owner.Bytes)], resolvedChannelDTO{
				ChannelType: string(c.ChannelType), Value: value, Label: textPtr(c.Label), Preferred: c.Preferred,
				Href: channelHref(string(c.ChannelType), value),
			})
		}
	}
	if len(contactIDs) > 0 {
		chans, err := h.Queries.ListChannelsForContacts(ctx, contactIDs)
		if err != nil {
			return err
		}
		addChannels(chans)
	}
	if len(userIDs) > 0 {
		chans, err := h.Queries.ListChannelsForUsers(ctx, userIDs)
		if err != nil {
			return err
		}
		addChannels(chans)
	}

	membersByTeam := map[uuid.UUID][]db.ListMembersForTeamsRow{}
	for _, m := range members {
		membersByTeam[m.TeamID] = append(membersByTeam[m.TeamID], m)
	}
	for _, st := range steps {
		t := teamByID[st.TeamID]
		teamDTO := resolvedTeamDTO{ID: t.ID, Name: t.Name, Kind: t.Kind, Audience: string(t.Audience), Members: []resolvedMemberDTO{}}
		if title, ok := res.stepTitles[st.Order]; ok {
			teamDTO.Name = title
		}
		if t.OrganizationName.Valid {
			teamDTO.Organization = &struct {
				Name string `json:"name"`
				Type string `json:"type"`
			}{Name: t.OrganizationName.String, Type: t.OrganizationType.String}
		}
		pureMembers := []escalation.Member{}
		byID := map[uuid.UUID]resolvedMemberDTO{}
		for _, m := range membersByTeam[st.TeamID] {
			owner := m.ContactID
			if !owner.Valid {
				owner = m.UserID
			}
			dto := resolvedMemberDTO{
				ID: m.ID, ContactID: uuidPtr(m.ContactID), UserID: uuidPtr(m.UserID), Name: m.Name,
				Position: textPtr(m.Position), Specialty: textPtr(m.Specialty), Organization: textPtr(m.ContactOrganizationName),
				RoleInTeam: string(m.RoleInTeam), RecipientType: string(m.RecipientType), Priority: m.Priority,
				Channels: channelsByOwner[uuid.UUID(owner.Bytes)],
			}
			if dto.Channels == nil {
				dto.Channels = []resolvedChannelDTO{} // el frontend muestra "sin canal de contacto configurado"
			}
			byID[m.ID] = dto
			res.members[m.ID] = memberInfo{dto: dto, stepOr: st.Order}
			pureMembers = append(pureMembers, escalation.Member{ID: m.ID, Name: m.Name, Role: escalation.Role(m.RoleInTeam), Priority: m.Priority})
		}
		for _, m := range poolsByTeam[st.TeamID] {
			// El mismo pool puede estar en varios niveles: el id de la persona
			// se deriva del integrante del nivel para que no choquen.
			id := uuid.NewSHA1(m.TeamMemberID, m.PoolMemberID[:])
			owner := m.ContactID
			if !owner.Valid {
				owner = m.UserID
			}
			dto := resolvedMemberDTO{
				ID: id, ContactID: uuidPtr(m.ContactID), UserID: uuidPtr(m.UserID), Name: m.Name,
				Position: textPtr(m.Position), Specialty: textPtr(m.Specialty), Organization: textPtr(m.ContactOrganizationName),
				RoleInTeam: string(m.RoleInTeam), RecipientType: string(m.RecipientType), Priority: m.Priority,
				Channels: channelsByOwner[uuid.UUID(owner.Bytes)],
				Pool:     &resolvedPoolDTO{ID: m.PoolID, Name: m.PoolName, Organization: textPtr(m.PoolOrganizationName)}, PoolPosition: m.PoolPosition,
			}
			if dto.Channels == nil {
				dto.Channels = []resolvedChannelDTO{}
			}
			byID[id] = dto
			res.members[id] = memberInfo{dto: dto, stepOr: st.Order}
			pureMembers = append(pureMembers, escalation.Member{ID: id, Name: m.Name, Role: escalation.Role(m.RoleInTeam), Priority: m.Priority, PoolID: m.PoolID, PoolPos: m.PoolPosition})
		}
		// Fase 8: si el equipo tiene un ciclo de rotación activo, marca quién
		// está de guardia ahora para que se llame primero — cierra el gap
		// dejado por la Fase 7 (onCallNow hoy siempre false, ver
		// resolvedMemberDTO). Un error acá no debe tumbar /resolve: sin datos
		// de rotación, el equipo simplemente se ordena como antes.
		if current, err := resolveCurrentTeamMembers(ctx, h.Queries, st.TeamID, h.now()); err == nil {
			onCall := map[uuid.UUID]bool{}
			for _, c := range current {
				onCall[c.TeamMemberID] = true
			}
			for i := range pureMembers {
				if !onCall[pureMembers[i].ID] {
					continue
				}
				pureMembers[i].OnCall = true
				if dto, ok := byID[pureMembers[i].ID]; ok {
					dto.OnCallNow = true
					byID[pureMembers[i].ID] = dto
				}
			}
		}
		// Los miembros salen en el orden de llamada (de guardia primero,
		// luego principales).
		for _, pm := range escalation.OrderMembers(pureMembers) {
			teamDTO.Members = append(teamDTO.Members, byID[pm.ID])
		}
		st.Members = pureMembers
		res.steps = append(res.steps, st)
		res.Steps = append(res.Steps, resolvedStepDTO{Order: st.Order, Mode: string(st.Mode), WaitBeforeEscalateMinutes: st.WaitMinutes, Team: teamDTO})
	}
	if res.Steps == nil {
		res.Steps = []resolvedStepDTO{}
	}
	return nil
}

func (h *EscalationHandler) writeResolveError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errNoPolicy):
		problemdetails.Write(w, r, http.StatusNotFound, "no-escalation-policy",
			"no hay política de escalamiento ni equipo con cobertura para este caso — configúrala en Administración → Escalamiento")
	case errors.Is(err, errNotFoundScope):
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", err.Error())
	default:
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo resolver el escalamiento")
	}
}

// resolveVisible resuelve el escalamiento y oculta la política de un área que
// el usuario no ve (9e), como si no hubiera. Si devuelve false ya respondió.
// Resolver, avisar y registrar intentos pasan todos por aquí.
func (h *EscalationHandler) resolveVisible(w http.ResponseWriter, r *http.Request, s scope) (*resolutionDTO, bool) {
	res, err := h.resolve(r.Context(), s)
	if err == nil && res.PolicyID != nil {
		if p, perr := h.Queries.GetPolicy(r.Context(), *res.PolicyID); perr == nil {
			acc, ok := mustLoadAreaAccess(w, r, h.Queries)
			if !ok {
				return nil, false
			}
			if !acc.canView(acc.codeOf[p.AreaID]) {
				err = errNoPolicy
			}
		}
	}
	if err != nil {
		h.writeResolveError(w, r, err)
		return nil, false
	}
	return res, true
}

// Resolve es GET /api/escalation/resolve?serviceId=|assetId=|territorialUnitId=.
func (h *EscalationHandler) Resolve(w http.ResponseWriter, r *http.Request) {
	s, err := scopeFromQuery(r)
	if err != nil || s.count() != 1 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-scope", "indica exactamente uno: serviceId, assetId o territorialUnitId")
		return
	}
	if !h.checkModule(w, r, s) {
		return
	}
	res, ok := h.resolveVisible(w, r, s)
	if !ok {
		return
	}
	if res.PolicyID != nil {
		if p, err := h.Queries.GetPolicy(r.Context(), *res.PolicyID); err == nil {
			if acc, err := loadAreaAccess(r.Context(), h.Queries); err == nil {
				res.CanEdit = acc.canEditEscalation(acc.codeOf[p.AreaID])
			}
		}
	}
	// Ver a quién llamar (nombres y teléfonos) es lectura de PII: auditada
	// como en el legacy (escalation.view.contacts.read).
	h.AuditLog.Log(r.Context(), "escalation.view.contacts.read", audit.LevelInfo, audit.Success(), map[string]any{
		"serviceId": uuidString(s.ServiceID), "assetId": uuidString(s.AssetID), "territorialUnitId": uuidString(s.TerritorialUnitID),
		"resolvedVia": res.ResolvedVia, "contacts": len(res.members),
	})
	writeData(w, http.StatusOK, res)
}
