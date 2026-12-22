package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/agenda"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
)

// Metas (§4.4.5): de un cliente (con área opcional), de un área o de una
// persona. Decisiones del dueño (2026-10-20, las propuestas de §4.4.10):
//   - Crean metas Gestión, las jefaturas y el admin; las de una persona, la
//     jefatura de su área y el admin. El responsable (o la persona) marca los hitos.
//   - «En riesgo» sola: faltan 10 días hábiles o menos y va en menos de la
//     mitad de los hitos.
//   - Las que cuentan para el bono las confirma la jefatura (o el admin)
//     antes de darlas por cumplidas, y queda en Auditoría.
//   - La de una persona la ven la persona, la jefatura de su área, quien la
//     creó y el admin; no los demás CSM.

// goalRiskBizDays: con cuántos días hábiles o menos una meta atrasada pasa a «en riesgo».
const goalRiskBizDays = 10

type goalMilestoneDTO struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	DoneAt     *time.Time `json:"doneAt,omitempty"`
	DoneByName string     `json:"doneByName,omitempty"`
	DoneSource string     `json:"doneSource,omitempty"`
	// Enlace: un ticket o una tarea de la Agenda (se marca solo).
	TicketID     *uuid.UUID `json:"ticketId,omitempty"`
	TicketNumber string     `json:"ticketNumber,omitempty"`
	TicketStatus string     `json:"ticketStatus,omitempty"`
	TicketArea   string     `json:"ticketArea,omitempty"`
	TaskID       *uuid.UUID `json:"taskId,omitempty"`
	TaskName     string     `json:"taskName,omitempty"`
	TaskArea     string     `json:"taskArea,omitempty"`
	TaskNextDue  *string    `json:"taskNextDue,omitempty"`
}

type goalEventDTO struct {
	Text     string    `json:"text"`
	At       time.Time `json:"at"`
	UserName string    `json:"userName,omitempty"`
}

type goalDTO struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	Scope      string     `json:"scope"`
	ClientID   *uuid.UUID `json:"clientId,omitempty"`
	ClientName string     `json:"clientName,omitempty"`
	AreaID     *uuid.UUID `json:"areaId,omitempty"`
	AreaName   string     `json:"areaName,omitempty"`
	PersonID   *uuid.UUID `json:"personId,omitempty"`
	PersonName string     `json:"personName,omitempty"`
	// Solo alguien sin cuenta (000057): el correo con que pasará a su cuenta.
	PersonEmail     string     `json:"personEmail,omitempty"`
	PersonAreas     []string   `json:"personAreas,omitempty"`
	OwnerID         *uuid.UUID `json:"ownerId,omitempty"`
	OwnerName       string     `json:"ownerName,omitempty"`
	Kind            *string    `json:"kind,omitempty"`
	Bonus           *string    `json:"bonus,omitempty"`
	DueDate         string     `json:"dueDate"`
	BizDaysLeft     int        `json:"bizDaysLeft"`
	EstimateBizDays *int32     `json:"estimateBizDays,omitempty"`
	// Certificación que valida la CSM (000062; antes se adjuntaba el PDF).
	ValidationRequired bool       `json:"validationRequired"`
	ValidatedAt        *time.Time `json:"validatedAt,omitempty"`
	ValidatedByName    string     `json:"validatedByName,omitempty"`
	ManualRisk         bool       `json:"manualRisk"`
	AutoRisk           bool       `json:"autoRisk"`
	State              string     `json:"state"` // open | risk | confirm | done (lograda) | failed (no lograda) | not_needed
	// No lograda o no hace falta: el motivo (vacía y vencida: «Venció el plazo»).
	OutcomeReason string `json:"outcomeReason,omitempty"`
	// La regla de la persona (all | any | primary | secondary), solo con cuenta.
	PersonRule      string     `json:"personRule,omitempty"`
	Milestones      int32      `json:"milestones"`
	MilestonesDone  int32      `json:"milestonesDone"`
	CompletedAt     *time.Time `json:"completedAt,omitempty"`
	ConfirmedAt     *time.Time `json:"confirmedAt,omitempty"`
	ConfirmedByName string     `json:"confirmedByName,omitempty"`
	CreatedByName   string     `json:"createdByName,omitempty"`
	CanEdit         bool       `json:"canEdit"`
	CanMark         bool       `json:"canMark"`
	CanConfirm      bool       `json:"canConfirm"`
	// Validar la certificación: la CSM o el admin, con los hitos hechos.
	CanValidate bool `json:"canValidate"`
	// Marcarla no lograda (la jefatura o el admin, nunca la persona).
	CanOutcome bool `json:"canOutcome"`
	// Cambiar la regla de la persona.
	CanRule bool               `json:"canRule"`
	Steps   []goalMilestoneDTO `json:"steps,omitempty"`
	Events  []goalEventDTO     `json:"events,omitempty"`
}

// goalState calcula el estado (nadie lo guarda salvo cumplida y confirmada).
func goalState(done, total int, bonus, completed, confirmed, manualRisk bool, due, today time.Time, bizLeft int) (string, bool) {
	autoRisk := total > 0 && bizLeft <= goalRiskBizDays && done*2 < total
	switch {
	case completed && (!bonus || confirmed):
		return "done", false
	case completed:
		return "confirm", false
	case due.Before(today):
		return "failed", false
	case manualRisk || autoRisk:
		return "risk", autoRisk && !manualRisk
	}
	return "open", false
}

// goalPerms: quién ve, edita, marca, confirma y valida una meta.
type goalPerms struct {
	see, edit, mark, confirm, rule, validate bool
}

// goalPermsFor: personLeads son las jefaturas de la persona y validators las
// CSM que validan su certificación (solo si la meta la pide).
func (h *ManagementHandler) goalPermsFor(u agendaUser, g db.ListGoalsRow, personLeads, validators map[uuid.UUID]bool) goalPerms {
	creator := uuidEq(g.CreatedBy, u.id)
	owner := uuidEq(g.OwnerUserID, u.id)
	csm := g.ValidationRequired && validators[u.id]
	p := goalPerms{}
	if g.Scope == "person" && !g.PersonUserID.Valid {
		// Alguien sin cuenta: es un registro de quien la creó (admin o jefatura).
		p.see = u.admin || creator || owner || csm
		p.edit = u.admin || creator
		p.mark = p.edit || owner
		p.confirm = p.edit
		p.validate = g.ValidationRequired && (u.admin || csm)
		return p
	}
	if g.Scope == "person" {
		person := uuidEq(g.PersonUserID, u.id)
		lead := personLeads[u.id]
		p.see = u.admin || person || lead || creator || owner || csm
		p.edit = u.admin || lead || creator
		p.mark = p.edit || person || owner
		// Confirma (y marca no lograda) la jefatura de la persona o el admin;
		// nunca la persona misma.
		p.confirm = (u.admin || lead) && !person
		p.rule = p.confirm
		p.validate = g.ValidationRequired && (u.admin || csm) && !person
		return p
	}
	areaLead := g.AreaID.Valid && u.leads[uuid.UUID(g.AreaID.Bytes)]
	p.see = u.canManage() || creator || owner
	p.edit = u.admin || creator || u.gestion || areaLead
	p.mark = p.edit || owner
	p.confirm = p.edit
	return p
}

// loadGoals arma las metas visibles para el usuario.
func (h *ManagementHandler) loadGoals(ctx context.Context, params db.ListGoalsParams, u agendaUser, c mgmtClock) ([]goalDTO, error) {
	rows, err := h.Queries.ListGoals(ctx, params)
	if err != nil {
		return nil, err
	}
	out := []goalDTO{}
	leadsOf := map[uuid.UUID]map[uuid.UUID]bool{}
	validatorsOf := map[uuid.UUID]map[uuid.UUID]bool{}
	for _, g := range rows {
		leads, validators := map[uuid.UUID]bool{}, map[uuid.UUID]bool{}
		if g.Scope == "person" && g.PersonUserID.Valid {
			pid := uuid.UUID(g.PersonUserID.Bytes)
			if leadsOf[pid] == nil {
				leadsOf[pid] = map[uuid.UUID]bool{}
				ids, err := h.Queries.ListLeadUserIDsOfPerson(ctx, pid)
				if err != nil {
					return nil, err
				}
				for _, id := range ids {
					leadsOf[pid][id] = true
				}
			}
			leads = leadsOf[pid]
		}
		if g.ValidationRequired {
			pid := uuid.UUID(g.PersonUserID.Bytes) // uuid.Nil: alguien sin cuenta
			if validatorsOf[pid] == nil {
				ids, err := h.Queries.ListGoalValidators(ctx, g.PersonUserID)
				if err != nil {
					return nil, err
				}
				validatorsOf[pid] = map[uuid.UUID]bool{}
				for _, id := range ids {
					validatorsOf[pid][id] = true
				}
			}
			validators = validatorsOf[pid]
		}
		perms := h.goalPermsFor(u, g, leads, validators)
		if !perms.see {
			continue
		}
		out = append(out, h.goalDTOOf(g, perms, c))
	}
	return out, nil
}

func (h *ManagementHandler) goalDTOOf(g db.ListGoalsRow, p goalPerms, c mgmtClock) goalDTO {
	due := g.DueDate.Time
	left := c.ac.cal.BusinessDaysBetween(c.today, due)
	state, autoRisk := goalState(int(g.MilestonesDone), int(g.Milestones), g.BonusRank.Valid, g.CompletedAt.Valid, g.ConfirmedAt.Valid,
		g.ManualRisk, due, c.today, left)
	switch g.Outcome.String {
	case "not_achieved":
		state, autoRisk = "failed", false
	case "not_needed":
		state, autoRisk = "not_needed", false
	}
	d := goalDTO{ID: g.ID, Name: g.Name, Scope: g.Scope, ClientID: uuidPtr(g.ClientID), ClientName: g.ClientName, AreaID: uuidPtr(g.AreaID),
		AreaName: g.AreaName, PersonID: uuidPtr(g.PersonUserID), PersonName: g.PersonDisplay, PersonEmail: g.PersonEmail.String, OwnerID: uuidPtr(g.OwnerUserID), OwnerName: g.OwnerName,
		Kind: textPtr(g.Kind), Bonus: textPtr(g.BonusRank), DueDate: agenda.FormatDate(due), BizDaysLeft: left, ValidationRequired: g.ValidationRequired,
		ValidatedAt: timestamptzPtr(g.ValidatedAt), ValidatedByName: g.ValidatedByName, ManualRisk: g.ManualRisk, AutoRisk: autoRisk, State: state, Milestones: g.Milestones,
		MilestonesDone: g.MilestonesDone, CompletedAt: timestamptzPtr(g.CompletedAt), ConfirmedAt: timestamptzPtr(g.ConfirmedAt),
		ConfirmedByName: g.ConfirmedByName, CreatedByName: g.CreatedByName, CanEdit: p.edit, CanMark: p.mark,
		CanConfirm: p.confirm && state == "confirm", OutcomeReason: g.OutcomeReason.String,
		CanOutcome: p.confirm && (state == "open" || state == "risk" || state == "confirm"), CanRule: p.rule && g.PersonUserID.Valid,
		CanValidate: p.validate && !g.ValidatedAt.Valid && g.MilestonesDone == g.Milestones && (state == "open" || state == "risk")}
	if g.PersonUserID.Valid {
		d.PersonRule = g.PersonRule
	}
	if g.EstimateBizDays.Valid {
		d.EstimateBizDays = &g.EstimateBizDays.Int32
	}
	return d
}

// Goals es GET /api/goals?mine=1|person=&client=: Gestión → Metas (lo que el
// usuario puede ver), «Mis metas» de la Agenda (mine) o las de una persona
// (Mi equipo).
func (h *ManagementHandler) Goals(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, err := loadAgendaUser(ctx, h.Queries)
	if err != nil {
		mgmtFail(w, r)
		return
	}
	c, err := h.clock(ctx)
	if err != nil {
		mgmtFail(w, r)
		return
	}
	h.syncLinked(ctx)
	q := r.URL.Query()
	params := db.ListGoalsParams{}
	if id, err := uuid.Parse(q.Get("person")); err == nil {
		params.PersonID = pgUUIDOf(id)
	}
	if id, err := uuid.Parse(q.Get("client")); err == nil {
		params.ClientID = pgUUIDOf(id)
	}
	goals, err := h.loadGoals(ctx, params, u, c)
	if err != nil {
		mgmtFail(w, r)
		return
	}
	// Con alcance, las metas de sus áreas y de los clientes que ve.
	if u.limited() && q.Get("mine") != "1" {
		scope, err := h.clientScope(ctx, u)
		if err != nil {
			mgmtFail(w, r)
			return
		}
		kept := goals[:0]
		for _, g := range goals {
			switch {
			case g.AreaID != nil && !u.seesArea(*g.AreaID):
			case g.ClientID != nil && !scope[*g.ClientID] && !(g.OwnerID != nil && *g.OwnerID == u.id):
			default:
				kept = append(kept, g)
			}
		}
		goals = kept
	}
	if q.Get("mine") == "1" {
		mine := []goalDTO{}
		for _, g := range goals {
			if (g.PersonID != nil && *g.PersonID == u.id) || (g.OwnerID != nil && *g.OwnerID == u.id) {
				mine = append(mine, g)
			}
		}
		goals = mine
	} else if !u.canManage() && !params.PersonID.Valid {
		problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "Gestión es del perfil Gestión, las jefaturas y el admin")
		return
	}
	writeData(w, http.StatusOK, goals)
}

// goalFor carga una meta con sus permisos; 404 si no la ve.
func (h *ManagementHandler) goalFor(w http.ResponseWriter, r *http.Request) (agendaUser, mgmtClock, goalDTO, db.ListGoalsRow, bool) {
	ctx := r.Context()
	var zero goalDTO
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "meta no encontrada")
		return agendaUser{}, mgmtClock{}, zero, db.ListGoalsRow{}, false
	}
	u, err := loadAgendaUser(ctx, h.Queries)
	if err != nil {
		mgmtFail(w, r)
		return u, mgmtClock{}, zero, db.ListGoalsRow{}, false
	}
	c, err := h.clock(ctx)
	if err != nil {
		mgmtFail(w, r)
		return u, c, zero, db.ListGoalsRow{}, false
	}
	rows, err := h.Queries.ListGoals(ctx, db.ListGoalsParams{GoalID: pgUUIDOf(id)})
	if err != nil {
		mgmtFail(w, r)
		return u, c, zero, db.ListGoalsRow{}, false
	}
	goals, err := h.loadGoals(ctx, db.ListGoalsParams{GoalID: pgUUIDOf(id)}, u, c)
	if err != nil {
		mgmtFail(w, r)
		return u, c, zero, db.ListGoalsRow{}, false
	}
	if len(goals) == 0 || len(rows) == 0 {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "meta no encontrada")
		return u, c, zero, db.ListGoalsRow{}, false
	}
	return u, c, goals[0], rows[0], true
}

// writeGoal devuelve la meta con hitos e historial.
func (h *ManagementHandler) writeGoal(w http.ResponseWriter, r *http.Request, status int) {
	ctx := r.Context()
	_, _, g, row, ok := h.goalFor(w, r)
	if !ok {
		return
	}
	g.Steps, g.Events = []goalMilestoneDTO{}, []goalEventDTO{}
	steps, err := h.Queries.ListGoalMilestones(ctx, []uuid.UUID{g.ID})
	if err != nil {
		mgmtFail(w, r)
		return
	}
	for _, m := range steps {
		s := goalMilestoneDTO{ID: m.ID, Name: m.Name, DoneAt: timestamptzPtr(m.DoneAt), DoneByName: m.DoneByName.String, DoneSource: m.DoneSource.String,
			TicketID: uuidPtr(m.TicketID), TicketNumber: m.TicketNumber, TicketStatus: m.TicketStatus, TicketArea: m.TicketArea,
			TaskID: uuidPtr(m.AgendaTaskID), TaskName: m.TaskName, TaskArea: m.TaskArea, TaskNextDue: dateStrPtr(m.TaskNextDue)}
		g.Steps = append(g.Steps, s)
	}
	if evs, err := h.Queries.ListGoalEvents(ctx, g.ID); err == nil {
		for _, e := range evs {
			g.Events = append(g.Events, goalEventDTO{Text: e.Text, At: e.CreatedAt.Time, UserName: e.UserName})
		}
	}
	if row.PersonUserID.Valid {
		if names, err := h.Queries.ListPersonAreaNames(ctx, uuid.UUID(row.PersonUserID.Bytes)); err == nil {
			for _, n := range names {
				g.PersonAreas = append(g.PersonAreas, n.Name)
			}
		}
	}
	writeData(w, status, g)
}

// Goal es GET /api/goals/{id}.
func (h *ManagementHandler) Goal(w http.ResponseWriter, r *http.Request) {
	h.syncLinked(r.Context())
	h.writeGoal(w, r, http.StatusOK)
}
