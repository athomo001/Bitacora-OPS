package handler

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/agenda"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type goalRequest struct {
	Name     string     `json:"name"`
	Scope    string     `json:"scope"`
	ClientID *uuid.UUID `json:"clientId"`
	AreaID   *uuid.UUID `json:"areaId"`
	PersonID *uuid.UUID `json:"personId"`
	// Alguien sin cuenta: nombre y correo, en vez de personId.
	PersonName  string     `json:"personName"`
	PersonEmail string     `json:"personEmail"`
	OwnerID     *uuid.UUID `json:"ownerId"`
	Kind        string     `json:"kind"`
	Bonus       string     `json:"bonus"`
	// Plazo: una fecha límite o un tiempo estimado en días hábiles desde hoy.
	DueDate            string   `json:"dueDate"`
	EstimateBizDays    int32    `json:"estimateBizDays"`
	ValidationRequired bool     `json:"validationRequired"`
	Steps              []string `json:"steps"`
}

// due: la fecha límite (la del pedido o la que sale de los días hábiles).
func (req *goalRequest) due(c mgmtClock) (time.Time, error) {
	if req.EstimateBizDays > 0 {
		if req.EstimateBizDays > 500 {
			return time.Time{}, errors.New("el tiempo estimado va hasta 500 días hábiles")
		}
		return c.ac.cal.AddBusinessDays(c.today, int(req.EstimateBizDays)), nil
	}
	d, err := agenda.ParseDate(req.DueDate)
	if err != nil {
		return time.Time{}, errors.New("elige la fecha límite (YYYY-MM-DD) o el tiempo estimado")
	}
	return d, nil
}

func (req *goalRequest) validate() error {
	req.Name = strings.TrimSpace(req.Name)
	switch {
	case req.Name == "" || len([]rune(req.Name)) > 200:
		return errors.New("el nombre va de 1 a 200 caracteres")
	case req.Kind != "" && req.Kind != "certification" && req.Kind != "action" && req.Kind != "other":
		return errors.New("tipo: certification, action u other")
	case req.Bonus != "" && req.Bonus != "primary" && req.Bonus != "secondary" && req.Bonus != "tertiary":
		return errors.New("escalón: primary, secondary o tertiary")
	case len(req.Steps) > 30:
		return errors.New("hasta 30 hitos")
	}
	for i, s := range req.Steps {
		req.Steps[i] = strings.TrimSpace(s)
		if req.Steps[i] == "" || len([]rune(req.Steps[i])) > 200 {
			return errors.New("cada hito va de 1 a 200 caracteres")
		}
	}
	return nil
}

// CreateGoal es POST /api/goals.
func (h *ManagementHandler) CreateGoal(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, err := loadAgendaUser(ctx, h.Queries)
	if err != nil {
		mgmtFail(w, r)
		return
	}
	var req goalRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "JSON inválido")
		return
	}
	if err := req.validate(); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", err.Error())
		return
	}
	c, err := h.clock(ctx)
	if err != nil {
		mgmtFail(w, r)
		return
	}
	due, err := req.due(c)
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", err.Error())
		return
	}
	if due.Before(c.today) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "la fecha límite ya pasó")
		return
	}
	p := db.CreateGoalParams{Name: req.Name, Scope: req.Scope, DueDate: pgDate(due), ValidationRequired: req.ValidationRequired,
		CreatedBy: pgUUIDOf(u.id), OwnerUserID: optionalUUID(req.OwnerID)}
	if req.EstimateBizDays > 0 {
		p.EstimateBizDays = pgtype.Int4{Int32: req.EstimateBizDays, Valid: true}
	}
	switch req.Scope {
	case "client":
		if req.ClientID == nil {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "elige el cliente")
			return
		}
		if !u.canManage() {
			problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "las metas las crean Gestión, las jefaturas y el admin")
			return
		}
		p.ClientID, p.AreaID = pgUUIDOf(*req.ClientID), optionalUUID(req.AreaID)
	case "area":
		if req.AreaID == nil {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "elige el área")
			return
		}
		if !u.canManage() {
			problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "las metas las crean Gestión, las jefaturas y el admin")
			return
		}
		p.AreaID = pgUUIDOf(*req.AreaID)
	case "person":
		if req.PersonID == nil && (req.PersonName != "" || req.PersonEmail != "") {
			if !h.externalPerson(w, r, u, &req, &p) {
				return
			}
			break
		}
		if req.PersonID == nil {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "elige la persona")
			return
		}
		leads, err := h.Queries.ListLeadUserIDsOfPerson(ctx, *req.PersonID)
		if err != nil {
			mgmtFail(w, r)
			return
		}
		lead := false
		for _, id := range leads {
			lead = lead || id == u.id
		}
		if !u.admin && !lead {
			problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "las metas de una persona las crea la jefatura de su área o el admin")
			return
		}
		p.PersonUserID, p.OwnerUserID = pgUUIDOf(*req.PersonID), pgUUIDOf(*req.PersonID)
		p.Kind, p.BonusRank = optText(req.Kind), optText(req.Bonus)
		p.ValidationRequired = req.ValidationRequired && req.Kind == "certification"
	default:
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "para quién: client, area o person")
		return
	}
	if !p.OwnerUserID.Valid {
		p.OwnerUserID = pgUUIDOf(u.id)
	}
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		mgmtFail(w, r)
		return
	}
	defer tx.Rollback(ctx)
	q := h.Queries.WithTx(tx)
	id, err := q.CreateGoal(ctx, p)
	if isFKViolation(err) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el cliente, el área o la persona no existe")
		return
	}
	if err != nil {
		mgmtFail(w, r)
		return
	}
	for _, s := range req.Steps {
		if _, err := q.CreateGoalMilestone(ctx, db.CreateGoalMilestoneParams{GoalID: id, Name: s}); err != nil {
			mgmtFail(w, r)
			return
		}
	}
	if err := q.AddGoalEvent(ctx, db.AddGoalEventParams{GoalID: id, Text: "Meta creada", UserID: pgUUIDOf(u.id)}); err != nil {
		mgmtFail(w, r)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		mgmtFail(w, r)
		return
	}
	h.AuditLog.Log(ctx, "goal.created", audit.LevelInfo, audit.Success(), map[string]any{"goalId": id.String(), "scope": req.Scope, "bonus": req.Bonus})
	publishSync(ctx, h.Hub, "management.changed", map[string]string{"goalId": id.String()})
	r.SetPathValue("id", id.String())
	h.writeGoal(w, r, http.StatusCreated)
}

// externalPerson arma una meta para alguien sin cuenta: solo como registro,
// la crean el admin o una jefatura, y no puede llevar el correo de un usuario.
func (h *ManagementHandler) externalPerson(w http.ResponseWriter, r *http.Request, u agendaUser, req *goalRequest, p *db.CreateGoalParams) bool {
	if !u.admin && len(u.leads) == 0 {
		problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "las metas de una persona las crea la jefatura de su área o el admin")
		return false
	}
	name, email := strings.TrimSpace(req.PersonName), strings.ToLower(strings.TrimSpace(req.PersonEmail))
	addr, err := mail.ParseAddress(email)
	switch {
	case name == "" || len([]rune(name)) > 120:
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el nombre va de 1 a 120 caracteres")
		return false
	case err != nil || addr.Address != email || len(email) > 254:
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el correo no es válido")
		return false
	}
	if other, err := h.Queries.GetUserNameByEmail(r.Context(), email); err == nil {
		problemdetails.Write(w, r, http.StatusConflict, "conflict", "ese correo ya es de "+other.Name+": elígelo en la lista")
		return false
	} else if !errors.Is(err, pgx.ErrNoRows) {
		mgmtFail(w, r)
		return false
	}
	p.PersonName, p.PersonEmail = pgtype.Text{String: name, Valid: true}, pgtype.Text{String: email, Valid: true}
	p.OwnerUserID = pgUUIDOf(u.id)
	p.Kind, p.BonusRank = optText(req.Kind), optText(req.Bonus)
	p.ValidationRequired = req.ValidationRequired && req.Kind == "certification"
	return true
}

// UpdateGoal es PUT /api/goals/{id}: nombre, área (de una de cliente),
// responsable, tipo, bono, plazo y si pide el certificado.
func (h *ManagementHandler) UpdateGoal(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, c, g, row, ok := h.goalFor(w, r)
	if !ok {
		return
	}
	if !g.CanEdit {
		problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "la edita quien la creó, la jefatura o el admin")
		return
	}
	var req goalRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "JSON inválido")
		return
	}
	req.Steps = nil
	if err := req.validate(); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", err.Error())
		return
	}
	due, err := req.due(c)
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", err.Error())
		return
	}
	p := db.UpdateGoalParams{ID: g.ID, Name: req.Name, AreaID: optionalUUID(req.AreaID), OwnerUserID: optionalUUID(req.OwnerID), DueDate: pgDate(due),
		ValidationRequired: req.ValidationRequired}
	if req.EstimateBizDays > 0 {
		p.EstimateBizDays = pgtype.Int4{Int32: req.EstimateBizDays, Valid: true}
	}
	if row.Scope == "person" {
		p.OwnerUserID, p.Kind, p.BonusRank = row.PersonUserID, optText(req.Kind), optText(req.Bonus)
		p.ValidationRequired = req.ValidationRequired && req.Kind == "certification"
	}
	if !p.OwnerUserID.Valid {
		p.OwnerUserID = row.OwnerUserID
	}
	if err := h.Queries.UpdateGoal(ctx, p); err != nil {
		mgmtFail(w, r)
		return
	}
	h.goalEvent(ctx, g.ID, "Meta editada", u.id)
	h.reconcileGoal(ctx, g.ID)
	h.AuditLog.Log(ctx, "goal.updated", audit.LevelInfo, audit.Success(), map[string]any{"goalId": g.ID.String()})
	h.writeGoal(w, r, http.StatusOK)
}

// DeleteGoal es DELETE /api/goals/{id}.
func (h *ManagementHandler) DeleteGoal(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_, _, g, row, ok := h.goalFor(w, r)
	if !ok {
		return
	}
	if !g.CanEdit {
		problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "la elimina quien la creó, la jefatura o el admin")
		return
	}
	if _, err := h.Queries.DeleteGoal(ctx, g.ID); err != nil {
		mgmtFail(w, r)
		return
	}
	h.applyPersonRule(ctx, row.PersonUserID)
	h.AuditLog.Log(ctx, "goal.deleted", audit.LevelWarn, audit.Success(), map[string]any{"goalId": g.ID.String(), "name": g.Name})
	writeNoContent(w)
}

func (h *ManagementHandler) goalEvent(ctx context.Context, goal uuid.UUID, text string, user uuid.UUID) {
	logged("AddGoalEvent", h.Queries.AddGoalEvent(ctx, db.AddGoalEventParams{GoalID: goal, Text: text, UserID: pgtype.UUID{Bytes: user, Valid: user != uuid.Nil}}))
}

// ===== Hitos =====

type milestoneRequest struct {
	Name     string     `json:"name"`
	TicketID *uuid.UUID `json:"ticketId"`
	TaskID   *uuid.UUID `json:"taskId"`
}

// AddMilestone es POST /api/goals/{id}/milestones.
func (h *ManagementHandler) AddMilestone(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, _, g, _, ok := h.goalFor(w, r)
	if !ok {
		return
	}
	if !g.CanEdit && !g.CanMark {
		problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "no puedes cambiar esta meta")
		return
	}
	var req milestoneRequest
	if err := decodeJSON(w, r, &req); err != nil || strings.TrimSpace(req.Name) == "" || len([]rune(req.Name)) > 200 || (req.TicketID != nil && req.TaskID != nil) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el hito necesita un nombre (hasta 200) y, si se enlaza, un ticket o una tarea")
		return
	}
	if _, err := h.Queries.CreateGoalMilestone(ctx, db.CreateGoalMilestoneParams{GoalID: g.ID, Name: strings.TrimSpace(req.Name),
		TicketID: optionalUUID(req.TicketID), AgendaTaskID: optionalUUID(req.TaskID)}); err != nil {
		if isFKViolation(err) {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el ticket o la tarea no existe")
			return
		}
		mgmtFail(w, r)
		return
	}
	h.goalEvent(ctx, g.ID, "Hito agregado: "+strings.TrimSpace(req.Name), u.id)
	h.syncLinked(ctx)
	h.reconcileGoal(ctx, g.ID)
	h.AuditLog.Log(ctx, "goal.milestone.added", audit.LevelInfo, audit.Success(), map[string]any{"goalId": g.ID.String()})
	h.writeGoal(w, r, http.StatusCreated)
}

// UpdateMilestone es PUT /api/goals/{id}/milestones/{mid}.
func (h *ManagementHandler) UpdateMilestone(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, _, g, _, ok := h.goalFor(w, r)
	if !ok {
		return
	}
	mid, err := uuid.Parse(r.PathValue("mid"))
	if err != nil || (!g.CanEdit && !g.CanMark) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "hito no encontrado")
		return
	}
	var req milestoneRequest
	if err := decodeJSON(w, r, &req); err != nil || strings.TrimSpace(req.Name) == "" || len([]rune(req.Name)) > 200 || (req.TicketID != nil && req.TaskID != nil) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el hito necesita un nombre (hasta 200) y, si se enlaza, un ticket o una tarea")
		return
	}
	n, err := h.Queries.UpdateGoalMilestone(ctx, db.UpdateGoalMilestoneParams{ID: mid, GoalID: g.ID, Name: strings.TrimSpace(req.Name),
		TicketID: optionalUUID(req.TicketID), AgendaTaskID: optionalUUID(req.TaskID)})
	if err != nil || n == 0 {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "hito no encontrado")
		return
	}
	h.goalEvent(ctx, g.ID, "Hito editado: "+strings.TrimSpace(req.Name), u.id)
	h.syncLinked(ctx)
	h.reconcileGoal(ctx, g.ID)
	h.AuditLog.Log(ctx, "goal.milestone.updated", audit.LevelInfo, audit.Success(), map[string]any{"goalId": g.ID.String(), "milestoneId": mid.String()})
	h.writeGoal(w, r, http.StatusOK)
}

// DeleteMilestone es DELETE /api/goals/{id}/milestones/{mid}.
func (h *ManagementHandler) DeleteMilestone(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, _, g, _, ok := h.goalFor(w, r)
	if !ok {
		return
	}
	mid, err := uuid.Parse(r.PathValue("mid"))
	if err != nil || !g.CanEdit {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "hito no encontrado")
		return
	}
	if n, err := h.Queries.DeleteGoalMilestone(ctx, db.DeleteGoalMilestoneParams{ID: mid, GoalID: g.ID}); err != nil || n == 0 {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "hito no encontrado")
		return
	}
	h.goalEvent(ctx, g.ID, "Hito quitado", u.id)
	h.reconcileGoal(ctx, g.ID)
	h.AuditLog.Log(ctx, "goal.milestone.deleted", audit.LevelInfo, audit.Success(), map[string]any{"goalId": g.ID.String(), "milestoneId": mid.String()})
	h.writeGoal(w, r, http.StatusOK)
}

// MarkMilestone es POST /api/goals/{id}/milestones/{mid}/done {done}: a mano
// (los enlazados se marcan solos).
func (h *ManagementHandler) MarkMilestone(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, _, g, _, ok := h.goalFor(w, r)
	if !ok {
		return
	}
	mid, err := uuid.Parse(r.PathValue("mid"))
	if err != nil || !g.CanMark {
		problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "los hitos los marca el responsable")
		return
	}
	var req struct {
		Done bool `json:"done"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "JSON inválido")
		return
	}
	p := db.SetGoalMilestoneDoneParams{ID: mid, GoalID: g.ID}
	if req.Done {
		name := ""
		if me, err := h.Queries.GetUserByID(ctx, u.id); err == nil {
			name = me.Username
			if me.FullName.Valid && me.FullName.String != "" {
				name = me.FullName.String
			}
		}
		p.DoneAt, p.DoneBy, p.DoneByName = pgtype.Timestamptz{Time: h.now(), Valid: true}, pgUUIDOf(u.id), pgtype.Text{String: name, Valid: true}
	}
	n, err := h.Queries.SetGoalMilestoneDone(ctx, p)
	if err != nil {
		mgmtFail(w, r)
		return
	}
	if n == 0 {
		problemdetails.Write(w, r, http.StatusConflict, "milestone-linked", "este hito se marca solo con su ticket o su tarea")
		return
	}
	text := "Hito desmarcado"
	if req.Done {
		text = "Hito cumplido"
	}
	h.goalEvent(ctx, g.ID, text, u.id)
	h.reconcileGoal(ctx, g.ID)
	h.AuditLog.Log(ctx, "goal.milestone.marked", audit.LevelInfo, audit.Success(), map[string]any{"goalId": g.ID.String(), "milestoneId": mid.String(), "done": req.Done})
	publishSync(ctx, h.Hub, "management.changed", map[string]string{"goalId": g.ID.String()})
	h.writeGoal(w, r, http.StatusOK)
}
