package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/agenda"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// ===== Tareas =====

type agendaTaskRequest struct {
	Name         string            `json:"name"`
	Description  string            `json:"description"`
	AreaID       uuid.UUID         `json:"areaId"`
	ClientID     *uuid.UUID        `json:"clientId"`
	AssigneeKind string            `json:"assigneeKind"`
	AssigneeID   uuid.UUID         `json:"assigneeId"`
	Recurrence   agenda.Recurrence `json:"recurrence"`
	WarnDays     []int32           `json:"warnDays"`
	Steps        []string          `json:"steps"`
	DocURL       string            `json:"docUrl"`
	ReportKind   string            `json:"reportKind"`
	// Window: crear una ventana de mantenimiento con la misma fecha (solo
	// tareas de una vez; decisión del dueño 2026-10-15).
	Window *agendaWindowRequest `json:"window"`
	// Acciones de la Gestión CSM (9.4). Sin enviar, al editar se conservan
	// (la pantalla de la Agenda no los manda).
	ActionKind *string    `json:"actionKind"`
	IsKey      *bool      `json:"isKey"`
	TicketID   *uuid.UUID `json:"ticketId"`
}

// actionFields: lo que se guarda de la acción, con lo que ya tenía la tarea
// para lo que no vino en el pedido.
func (req agendaTaskRequest) actionFields(kind pgtype.Text, key bool, ticket pgtype.UUID) (pgtype.Text, bool, pgtype.UUID) {
	if req.ActionKind != nil {
		kind = optText(*req.ActionKind)
	}
	if req.IsKey != nil {
		key = *req.IsKey
	}
	if req.TicketID != nil {
		ticket = pgUUIDOf(*req.TicketID)
	}
	return kind, key, ticket
}

// agendaActionKinds: Reunión, Comité y Contacto cuentan como contacto con el cliente.
var agendaActionKinds = map[string]bool{"meeting": true, "committee": true, "contact": true, "report": true, "other": true}

func (req *agendaTaskRequest) validate(today time.Time) error {
	req.Name = strings.TrimSpace(req.Name)
	req.Description = strings.TrimSpace(req.Description)
	req.DocURL = strings.TrimSpace(req.DocURL)
	switch {
	case req.Name == "" || len([]rune(req.Name)) > 200:
		return errors.New("el nombre va de 1 a 200 caracteres")
	case len([]rune(req.Description)) > 5000:
		return errors.New("la descripción es muy larga")
	case req.AreaID == uuid.Nil || req.AssigneeID == uuid.Nil:
		return errors.New("elige el área y quién la hace")
	case req.AssigneeKind != "person" && req.AssigneeKind != "level" && req.AssigneeKind != "guard":
		return errors.New("responsable: persona, nivel o guardia")
	case req.ReportKind != "" && req.ReportKind != "incident" && req.ReportKind != "bulletin":
		return errors.New("informe: incident o bulletin")
	case req.ReportKind != "" && req.ClientID == nil:
		return errors.New("para cerrarla con un informe elige el cliente")
	case req.ActionKind != nil && *req.ActionKind != "" && !agendaActionKinds[*req.ActionKind]:
		return errors.New("tipo de acción: meeting, committee, contact, report u other")
	}
	if req.DocURL != "" {
		u, err := url.Parse(req.DocURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(req.DocURL) > 500 {
			return errors.New("el enlace a documentación debe ser una URL http(s)")
		}
	}
	if err := req.Recurrence.Validate(); err != nil {
		return err
	}
	if req.Recurrence.Kind == agenda.KindOnce {
		if d, _ := agenda.ParseDate(req.Recurrence.Date); d.Before(today) {
			return errors.New("la fecha ya pasó")
		}
	}
	steps := make([]string, 0, len(req.Steps))
	for _, s := range req.Steps {
		if s = strings.TrimSpace(s); s != "" {
			if len([]rune(s)) > 300 {
				return errors.New("cada paso va hasta 300 caracteres")
			}
			steps = append(steps, s)
		}
	}
	if len(steps) > 50 {
		return errors.New("hasta 50 pasos")
	}
	req.Steps = steps
	warn := map[int32]bool{}
	clean := []int32{}
	for _, d := range req.WarnDays {
		if d < 0 || d > 30 {
			return errors.New("los avisos van de 0 a 30 días hábiles antes")
		}
		if !warn[d] {
			warn[d] = true
			clean = append(clean, d)
		}
	}
	sort.Slice(clean, func(i, j int) bool { return clean[i] > clean[j] })
	req.WarnDays = clean
	return nil
}

func (req agendaTaskRequest) assignee() (user, level, team pgtype.UUID) {
	id := pgUUIDOf(req.AssigneeID)
	switch req.AssigneeKind {
	case "person":
		return id, pgtype.UUID{}, pgtype.UUID{}
	case "level":
		return pgtype.UUID{}, id, pgtype.UUID{}
	default:
		return pgtype.UUID{}, pgtype.UUID{}, id
	}
}

func (h *AgendaHandler) readTask(w http.ResponseWriter, r *http.Request, u agendaUser) (agendaTaskRequest, []byte, bool) {
	var req agendaTaskRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "JSON inválido")
		return req, nil, false
	}
	ac, err := loadAgendaCal(r.Context(), h.Queries, h.now(), h.now())
	if err != nil {
		agendaFail(w, r, err)
		return req, nil, false
	}
	if err := req.validate(agenda.Day(h.now(), ac.loc)); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", err.Error())
		return req, nil, false
	}
	opts, err := h.assignOptions(r.Context(), u)
	if err != nil {
		agendaFail(w, r, err)
		return req, nil, false
	}
	if err := checkAssign(opts, u.id, req.AreaID, req.AssigneeKind, req.AssigneeID); err != nil {
		problemdetails.Write(w, r, http.StatusForbidden, "agenda-assign-forbidden", err.Error())
		return req, nil, false
	}
	rec, _ := json.Marshal(req.Recurrence)
	return req, rec, true
}

func (h *AgendaHandler) CreateTask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, err := loadAgendaUser(ctx, h.Queries)
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	req, rec, ok := h.readTask(w, r, u)
	if !ok {
		return
	}
	user, level, team := req.assignee()
	kind, key, ticket := req.actionFields(pgtype.Text{}, false, pgtype.UUID{})
	id, err := h.Queries.CreateAgendaTask(ctx, db.CreateAgendaTaskParams{
		Name: req.Name, Description: req.Description, AreaID: req.AreaID, OrganizationID: optionalUUID(req.ClientID),
		AssigneeKind: req.AssigneeKind, AssigneeUserID: user, AssigneeLevelID: level, AssigneeTeamID: team, Recurrence: rec,
		WarnDays: req.WarnDays, Steps: req.Steps, DocUrl: optText(req.DocURL), ReportKind: optText(req.ReportKind), CreatedBy: pgUUIDOf(u.id),
		ActionKind: kind, IsKey: key, TicketID: ticket,
	})
	if err != nil {
		if isForeignKeyViolation(err) {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el área, el cliente o el responsable no existe")
			return
		}
		agendaFail(w, r, err)
		return
	}
	logged("generate", h.generate(ctx, true))
	h.AuditLog.Log(ctx, "agenda.task.created", audit.LevelInfo, audit.Success(), map[string]any{"taskId": id.String(), "name": req.Name})
	if t, ok, _ := h.findTask(ctx, id); ok {
		if req.Window != nil {
			if err := h.createTaskWindow(ctx, t, req, u.id); err != nil {
				problemdetails.Write(w, r, http.StatusBadRequest, "invalid-window", err.Error())
				return
			}
		}
		h.notifyAssigned(ctx, t, u.id)
	}
	publishSync(ctx, h.Hub, "agenda.changed", map[string]string{"taskId": id.String()})
	h.writeTask(w, r, u, id, http.StatusCreated)
}

func (h *AgendaHandler) findTask(ctx context.Context, id uuid.UUID) (db.ListAgendaTasksRow, bool, error) {
	tasks, err := h.Queries.ListAgendaTasks(ctx, true)
	if err != nil {
		return db.ListAgendaTasksRow{}, false, err
	}
	for _, t := range tasks {
		if t.ID == id {
			return t, true, nil
		}
	}
	return db.ListAgendaTasksRow{}, false, nil
}

func (h *AgendaHandler) writeTask(w http.ResponseWriter, r *http.Request, u agendaUser, id uuid.UUID, status int) {
	t, ok, err := h.findTask(r.Context(), id)
	if err != nil || !ok {
		agendaFail(w, r, err)
		return
	}
	writeData(w, status, toAgendaTaskDTO(t, u))
}

// taskFor lee la tarea del path y revisa que el usuario la vea (y la edite si edit).
func (h *AgendaHandler) taskFor(w http.ResponseWriter, r *http.Request, u agendaUser, edit bool) (db.ListAgendaTasksRow, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-id", "id inválido")
		return db.ListAgendaTasksRow{}, false
	}
	t, ok, err := h.findTask(r.Context(), id)
	if err != nil {
		agendaFail(w, r, err)
		return t, false
	}
	if !ok || !u.canSeeTask(t) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "tarea no encontrada")
		return t, false
	}
	if edit && t.FlowID.Valid {
		problemdetails.Write(w, r, http.StatusConflict, "flow-step", "es un paso de un flujo: se edita desde el flujo")
		return t, false
	}
	if edit && !u.canEditTask(t) {
		problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "la edita quien la creó, la jefatura del área o el admin")
		return t, false
	}
	return t, true
}

func (h *AgendaHandler) GetTask(w http.ResponseWriter, r *http.Request) {
	u, err := loadAgendaUser(r.Context(), h.Queries)
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	if t, ok := h.taskFor(w, r, u, false); ok {
		writeData(w, http.StatusOK, toAgendaTaskDTO(t, u))
	}
}

func (h *AgendaHandler) UpdateTask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, err := loadAgendaUser(ctx, h.Queries)
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	t, ok := h.taskFor(w, r, u, true)
	if !ok {
		return
	}
	req, rec, ok := h.readTask(w, r, u)
	if !ok {
		return
	}
	user, level, team := req.assignee()
	kind, key, ticket := req.actionFields(t.ActionKind, t.IsKey, t.TicketID)
	ac, err := loadAgendaCal(ctx, h.Queries, h.now(), h.now())
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	if err := h.Queries.UpdateAgendaTask(ctx, db.UpdateAgendaTaskParams{
		ID: t.ID, Name: req.Name, Description: req.Description, AreaID: req.AreaID, OrganizationID: optionalUUID(req.ClientID),
		AssigneeKind: req.AssigneeKind, AssigneeUserID: user, AssigneeLevelID: level, AssigneeTeamID: team, Recurrence: rec,
		WarnDays: req.WarnDays, Steps: req.Steps, DocUrl: optText(req.DocURL), ReportKind: optText(req.ReportKind),
		ActionKind: kind, IsKey: key, TicketID: ticket,
	}); err != nil {
		agendaFail(w, r, err)
		return
	}
	// Las pendientes que nadie empezó se rehacen con la regla nueva.
	if _, err := h.Queries.DeleteFutureUntouchedOccurrences(ctx, db.DeleteFutureUntouchedOccurrencesParams{
		TaskID: t.ID, FromDay: pgDate(agenda.Day(h.now(), ac.loc))}); err != nil {
		agendaFail(w, r, err)
		return
	}
	logged("generate", h.generate(ctx, true))
	h.AuditLog.Log(ctx, "agenda.task.updated", audit.LevelInfo, audit.Success(), map[string]any{"taskId": t.ID.String(), "name": req.Name})
	if after, ok, _ := h.findTask(ctx, t.ID); ok {
		// La ventana creada desde la tarea se mueve con ella.
		var oldRec agenda.Recurrence
		_ = json.Unmarshal(t.Recurrence, &oldRec)
		if oldRec.Kind == agenda.KindOnce && req.Recurrence.Kind == agenda.KindOnce && oldRec.Date != req.Recurrence.Date {
			from, _ := agenda.ParseDate(oldRec.Date)
			to, _ := agenda.ParseDate(req.Recurrence.Date)
			if _, err := h.Queries.ShiftTaskWindows(ctx, db.ShiftTaskWindowsParams{AgendaTaskID: pgUUIDOf(t.ID), Days: int32(to.Sub(from).Hours() / 24)}); err != nil {
				agendaFail(w, r, err)
				return
			}
		}
		if after.AssigneeKind != t.AssigneeKind || after.AssigneeUserID != t.AssigneeUserID || after.AssigneeLevelID != t.AssigneeLevelID || after.AssigneeTeamID != t.AssigneeTeamID {
			h.notifyAssigned(ctx, after, u.id)
		}
	}
	publishSync(ctx, h.Hub, "agenda.changed", map[string]string{"taskId": t.ID.String()})
	h.writeTask(w, r, u, t.ID, http.StatusOK)
}

// DeleteTask desactiva la tarea (queda su historial) y borra sus pendientes
// futuras que nadie empezó.
func (h *AgendaHandler) DeleteTask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, err := loadAgendaUser(ctx, h.Queries)
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	t, ok := h.taskFor(w, r, u, true)
	if !ok {
		return
	}
	ac, err := loadAgendaCal(ctx, h.Queries, h.now(), h.now())
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	if _, err := h.Queries.SetAgendaTaskActive(ctx, db.SetAgendaTaskActiveParams{ID: t.ID, Active: false}); err != nil {
		agendaFail(w, r, err)
		return
	}
	if _, err := h.Queries.DeleteFutureUntouchedOccurrences(ctx, db.DeleteFutureUntouchedOccurrencesParams{
		TaskID: t.ID, FromDay: pgDate(agenda.Day(h.now(), ac.loc))}); err != nil {
		agendaFail(w, r, err)
		return
	}
	h.AuditLog.Log(ctx, "agenda.task.deactivated", audit.LevelInfo, audit.Success(), map[string]any{"taskId": t.ID.String(), "name": t.Name})
	publishSync(ctx, h.Hub, "agenda.changed", map[string]string{"taskId": t.ID.String()})
	writeNoContent(w)
}
