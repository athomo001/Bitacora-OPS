package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/agenda"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
)

// ===== DTOs =====

type agendaTaskDTO struct {
	ID            uuid.UUID         `json:"id"`
	Name          string            `json:"name"`
	Description   string            `json:"description"`
	AreaID        uuid.UUID         `json:"areaId"`
	AreaName      string            `json:"areaName"`
	ClientID      *uuid.UUID        `json:"clientId,omitempty"`
	ClientName    string            `json:"clientName,omitempty"`
	Paused        bool              `json:"paused"`
	AssigneeKind  string            `json:"assigneeKind"`
	AssigneeID    *uuid.UUID        `json:"assigneeId,omitempty"`
	AssigneeName  string            `json:"assigneeName"`
	Recurrence    agenda.Recurrence `json:"recurrence"`
	WarnDays      []int32           `json:"warnDays"`
	Steps         []string          `json:"steps"`
	DocURL        *string           `json:"docUrl,omitempty"`
	ReportKind    *string           `json:"reportKind,omitempty"`
	Active        bool              `json:"active"`
	CreatedBy     *uuid.UUID        `json:"createdBy,omitempty"`
	CreatedByName string            `json:"createdByName"`
	CanEdit       bool              `json:"canEdit"`
	// FlowID: es un paso de un flujo (9.7); se edita desde el flujo.
	FlowID *uuid.UUID `json:"flowId,omitempty"`
	// Acciones de la Gestión CSM (9.4): tipo, tarea clave y el ticket al que
	// le da seguimiento.
	ActionKind   *string    `json:"actionKind,omitempty"`
	IsKey        bool       `json:"isKey"`
	TicketID     *uuid.UUID `json:"ticketId,omitempty"`
	TicketNumber string     `json:"ticketNumber,omitempty"`
}

func toAgendaTaskDTO(t db.ListAgendaTasksRow, u agendaUser) agendaTaskDTO {
	var rec agenda.Recurrence
	_ = json.Unmarshal(t.Recurrence, &rec)
	d := agendaTaskDTO{ID: t.ID, Name: t.Name, Description: t.Description, AreaID: t.AreaID, AreaName: t.AreaName,
		ClientID: uuidPtr(t.OrganizationID), ClientName: t.OrganizationName, Paused: t.Paused, AssigneeKind: t.AssigneeKind,
		Recurrence: rec, WarnDays: nonNilInts(t.WarnDays), Steps: nonNilStrings(t.Steps), DocURL: textPtr(t.DocUrl),
		ReportKind: textPtr(t.ReportKind), Active: t.Active, CreatedBy: uuidPtr(t.CreatedBy), CreatedByName: t.CreatedByName,
		CanEdit: u.canEditTask(t) && !t.FlowID.Valid, FlowID: uuidPtr(t.FlowID),
		ActionKind: textPtr(t.ActionKind), IsKey: t.IsKey, TicketID: uuidPtr(t.TicketID), TicketNumber: t.TicketNumber}
	switch t.AssigneeKind {
	case "person":
		d.AssigneeID, d.AssigneeName = uuidPtr(t.AssigneeUserID), t.AssigneeUserName
	case "level":
		d.AssigneeID, d.AssigneeName = uuidPtr(t.AssigneeLevelID), t.AssigneeLevelName
	case "guard":
		d.AssigneeID, d.AssigneeName = uuidPtr(t.AssigneeTeamID), t.AssigneeTeamName
	}
	return d
}

func nonNilInts(v []int32) []int32 {
	if v == nil {
		return []int32{}
	}
	return v
}

type agendaOccDTO struct {
	ID           uuid.UUID     `json:"id"`
	Task         agendaTaskDTO `json:"task"`
	DueDate      string        `json:"dueDate"`
	DueAt        time.Time     `json:"dueAt"`
	MovedFrom    *string       `json:"movedFrom,omitempty"`
	Status       string        `json:"status"`
	Late         bool          `json:"late"`
	BizDays      int           `json:"bizDays"`
	HolderID     *uuid.UUID    `json:"holderId,omitempty"`
	HolderName   string        `json:"holderName,omitempty"`
	OfferedLevel string        `json:"offeredLevel,omitempty"`
	AbsentName   string        `json:"absentName,omitempty"`
	StepsDone    []int32       `json:"stepsDone"`
	Note         *string       `json:"note,omitempty"`
	Link         *string       `json:"link,omitempty"`
	SkipReason   *string       `json:"skipReason,omitempty"`
	ClosedByName string        `json:"closedByName,omitempty"`
	ClosedAt     *time.Time    `json:"closedAt,omitempty"`
	OnTime       bool          `json:"onTime"`
	ByReport     bool          `json:"byReport"`
	Projected    bool          `json:"projected,omitempty"`
	Mine         bool          `json:"mine"`
	CanTake      bool          `json:"canTake"`
	CanAct       bool          `json:"canAct"`
	CanSkip      bool          `json:"canSkip"`
	CanRelease   bool          `json:"canRelease"`
	CanReopen    bool          `json:"canReopen"`
	// Flow: el paso de un flujo (9.7) y, si espera, a qué paso espera.
	Flow *agendaOccFlowDTO `json:"flow,omitempty"`
}

type agendaOccFlowDTO struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Position    int32     `json:"position"`
	Total       int       `json:"total"`
	WaitingFor  string    `json:"waitingFor,omitempty"`
	WaitingArea string    `json:"waitingArea,omitempty"`
}

// agendaView reúne lo que hace falta para armar las ocurrencias de un usuario.
type agendaView struct {
	ac      agendaCal
	u       agendaUser
	now     time.Time
	today   time.Time
	tasks   map[uuid.UUID]db.ListAgendaTasksRow
	onGuard map[uuid.UUID]bool // guardias en las que el usuario está de guardia ahora
	flows   map[uuid.UUID]flowInfo
}

func (h *AgendaHandler) loadView(ctx context.Context, from, to time.Time) (agendaView, error) {
	logged("generate", h.generate(ctx, false))
	v := agendaView{now: h.now(), tasks: map[uuid.UUID]db.ListAgendaTasksRow{}, onGuard: map[uuid.UUID]bool{}}
	var err error
	if v.ac, err = loadAgendaCal(ctx, h.Queries, from, to); err != nil {
		return v, err
	}
	v.today = agenda.Day(v.now, v.ac.loc)
	if v.u, err = loadAgendaUser(ctx, h.Queries); err != nil {
		return v, err
	}
	tasks, err := h.Queries.ListAgendaTasks(ctx, true)
	if err != nil {
		return v, err
	}
	if v.flows, err = h.loadFlows(ctx, tasks); err != nil {
		return v, err
	}
	guardTeams := map[uuid.UUID]bool{}
	for _, t := range tasks {
		v.tasks[t.ID] = t
		if t.Active && t.AssigneeKind == "guard" && t.AssigneeTeamID.Valid && v.u.canSeeTask(t) {
			guardTeams[uuid.UUID(t.AssigneeTeamID.Bytes)] = true
		}
	}
	for team := range guardTeams {
		on, err := h.userOnGuard(ctx, team, v.u.id, v.now)
		if err != nil {
			return v, err
		}
		v.onGuard[team] = on
	}
	return v, nil
}

func (h *AgendaHandler) userOnGuard(ctx context.Context, team, user uuid.UUID, now time.Time) (bool, error) {
	current, err := resolveCurrentTeamMembers(ctx, h.Queries, team, now)
	if err != nil || len(current) == 0 {
		return false, err
	}
	members, err := h.Queries.ListTeamMembers(ctx, team)
	if err != nil {
		return false, err
	}
	for _, c := range current {
		for _, m := range members {
			if m.ID == c.TeamMemberID && uuidEq(m.UserID, user) {
				return true, nil
			}
		}
	}
	return false, nil
}

// eligible: la ocurrencia sin dueño se le ofrece al usuario (su nivel o su guardia).
func (v agendaView) eligible(o db.ListAgendaOccurrencesRow, t db.ListAgendaTasksRow) bool {
	if o.UserID.Valid {
		return false
	}
	if o.OfferedLevelID.Valid {
		_, ok := v.u.levels[t.AreaID][uuid.UUID(o.OfferedLevelID.Bytes)]
		return ok
	}
	return t.AssigneeKind == "guard" && t.AssigneeTeamID.Valid && v.onGuard[uuid.UUID(t.AssigneeTeamID.Bytes)]
}

func (v agendaView) occDTO(o db.ListAgendaOccurrencesRow, t db.ListAgendaTasksRow) agendaOccDTO {
	due := o.DueDate.Time
	d := agendaOccDTO{ID: o.ID, Task: toAgendaTaskDTO(t, v.u), DueDate: agenda.FormatDate(due), DueAt: v.ac.dueAt(due), Status: o.Status,
		HolderID: uuidPtr(o.UserID), HolderName: o.UserName, OfferedLevel: o.OfferedLevelName, AbsentName: o.AbsentUserName,
		StepsDone: nonNilInts(o.StepsDone), Note: textPtr(o.Note), Link: textPtr(o.Link), SkipReason: textPtr(o.SkipReason),
		ClosedByName: o.ClosedByName, ClosedAt: timestamptzPtr(o.ClosedAt), ByReport: o.ReportHistoryID.Valid}
	if o.MovedFrom.Valid {
		s := agenda.FormatDate(o.MovedFrom.Time)
		d.MovedFrom = &s
	}
	d.BizDays = v.ac.cal.BusinessDaysBetween(v.today, due)
	d.Late = o.Status == "pending" && v.now.After(d.DueAt)
	if t.FlowID.Valid && o.FlowRunID.Valid {
		f := v.flows[uuid.UUID(t.FlowID.Bytes)]
		d.Flow = &agendaOccFlowDTO{ID: f.flow.ID, Name: f.flow.Name, Position: t.FlowPosition.Int32, Total: len(f.steps)}
		if o.Status == "waiting" {
			if prev, ok := f.stepAt(t.FlowPosition.Int32 - 1); ok {
				d.Flow.WaitingFor, d.Flow.WaitingArea = prev.Name, prev.AreaName
			}
		}
	}
	if d.ClosedAt != nil {
		d.OnTime = o.Status == "done" && !d.ClosedAt.After(d.DueAt)
	}
	holder := uuidEq(o.UserID, v.u.id)
	elig := v.eligible(o, t)
	creator := uuidEq(t.CreatedBy, v.u.id)
	d.Mine = holder || elig
	if v.u.readOnly {
		return d
	}
	if o.Status == "pending" {
		d.CanTake = elig
		d.CanAct = holder || elig || v.u.admin
		d.CanSkip = d.CanAct || creator
		d.CanRelease = holder && (t.AssigneeKind != "person" || o.AbsentUserID.Valid || len(v.u.levels[t.AreaID]) > 0)
	} else if o.Status != "waiting" {
		d.CanReopen = uuidEq(o.ClosedBy, v.u.id) || holder || creator || v.u.admin
	}
	return d
}

// ===== Lecturas =====

// Meta: horario hábil, feriados cercanos y a quién puede asignar el usuario.
func (h *AgendaHandler) Meta(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := h.now()
	ac, err := loadAgendaCal(ctx, h.Queries, now.AddDate(0, -2, 0), now.AddDate(1, 2, 0))
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	u, err := loadAgendaUser(ctx, h.Queries)
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	opts, err := h.assignOptions(ctx, u)
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	holidays := map[string]string{}
	for k, v := range ac.cal.Holidays {
		holidays[k] = v
	}
	leads := []uuid.UUID{}
	for id := range u.leads {
		leads = append(leads, id)
	}
	writeData(w, http.StatusOK, map[string]any{
		"today": agenda.FormatDate(agenda.Day(now, ac.loc)), "workDays": ac.settings.WorkDays, "dayStart": ac.settings.DayStart,
		"dayEnd": ac.settings.DayEnd, "holidays": holidays, "areas": opts, "me": u.id, "admin": u.admin, "viewAll": u.viewAll,
		"leadAreas": leads, "crossArea": u.crossArea(),
	})
}

// Mine: lo que le toca al usuario y a sus niveles (y a su guardia si está de
// guardia), las atrasadas y lo que cerró hoy.
func (h *AgendaHandler) Mine(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := h.now()
	v, err := h.loadView(ctx, now, now.AddDate(0, 0, agendaHorizon))
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	occs, err := h.Queries.ListAgendaOccurrences(ctx, db.ListAgendaOccurrencesParams{
		FromDay: pgDate(v.today), ToDay: pgDate(v.today.AddDate(0, 0, agendaHorizon)), WithLate: true})
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	out := []agendaOccDTO{}
	for _, o := range occs {
		t, ok := v.tasks[o.TaskID]
		if !ok || !t.Active {
			continue
		}
		d := v.occDTO(o, t)
		closedToday := d.ClosedAt != nil && agenda.Day(*d.ClosedAt, v.ac.loc).Equal(v.today) && (uuidEq(o.ClosedBy, v.u.id) || uuidEq(o.UserID, v.u.id))
		// Lo que espera a un paso anterior se ve aparte, sin contar como atraso
		// (solo de las vueltas que ya empezaron).
		waiting := o.Status == "waiting" && (d.Mine || uuidEq(o.UserID, v.u.id)) && !o.DueDate.Time.After(v.today)
		if (o.Status == "pending" && d.Mine) || closedToday || waiting {
			out = append(out, d)
		}
	}
	writeData(w, http.StatusOK, out)
}

// Calendar: las ocurrencias de un rango que el usuario puede ver. Lo que
// queda más allá de lo generado se proyecta desde la recurrencia.
func (h *AgendaHandler) Calendar(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	from, err1 := agenda.ParseDate(q.Get("from"))
	to, err2 := agenda.ParseDate(q.Get("to"))
	if err1 != nil || err2 != nil || to.Before(from) || to.Sub(from) > 62*24*time.Hour {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-query", "from y to (YYYY-MM-DD), hasta 62 días")
		return
	}
	v, err := h.loadView(ctx, from, to)
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	match := agendaFilter(q, v)
	occs, err := h.Queries.ListAgendaOccurrences(ctx, db.ListAgendaOccurrencesParams{FromDay: pgDate(from), ToDay: pgDate(to)})
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	out := []agendaOccDTO{}
	have := map[string]bool{}
	for _, o := range occs {
		t, ok := v.tasks[o.TaskID]
		if !ok || !t.Active || !v.u.canSeeTask(t) || o.Status == "waiting" {
			continue
		}
		have[o.TaskID.String()+agenda.FormatDate(o.DueDate.Time)] = true
		d := v.occDTO(o, t)
		if match(t, d) {
			out = append(out, d)
		}
	}
	horizon := v.today.AddDate(0, 0, agendaHorizon)
	if to.After(horizon) {
		for _, t := range v.tasks {
			if !t.Active || t.Paused || t.FlowID.Valid || !v.u.canSeeTask(t) {
				continue
			}
			var rec agenda.Recurrence
			if json.Unmarshal(t.Recurrence, &rec) != nil {
				continue
			}
			start := from
			if horizon.After(start) {
				start = horizon.AddDate(0, 0, 1)
			}
			for _, oc := range v.ac.cal.Occurrences(rec, start, to) {
				if have[t.ID.String()+agenda.FormatDate(oc.Date)] {
					continue
				}
				d := agendaOccDTO{Task: toAgendaTaskDTO(t, v.u), DueDate: agenda.FormatDate(oc.Date), DueAt: v.ac.dueAt(oc.Date),
					Status: "pending", Projected: true, StepsDone: []int32{}, BizDays: v.ac.cal.BusinessDaysBetween(v.today, oc.Date)}
				if match(t, d) {
					out = append(out, d)
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].DueDate != out[j].DueDate {
			return out[i].DueDate < out[j].DueDate
		}
		return out[i].Task.Name < out[j].Task.Name
	})
	writeData(w, http.StatusOK, out)
}

// agendaFilter: filtros del calendario por área, cliente y persona.
func agendaFilter(q url.Values, v agendaView) func(db.ListAgendaTasksRow, agendaOccDTO) bool {
	area, _ := uuid.Parse(q.Get("area"))
	client, _ := uuid.Parse(q.Get("client"))
	person, _ := uuid.Parse(q.Get("user"))
	return func(t db.ListAgendaTasksRow, d agendaOccDTO) bool {
		if area != uuid.Nil && t.AreaID != area {
			return false
		}
		if client != uuid.Nil && !uuidEq(t.OrganizationID, client) {
			return false
		}
		if person != uuid.Nil {
			holder := d.HolderID != nil && *d.HolderID == person
			if !holder && !(d.HolderID == nil && uuidEq(t.AssigneeUserID, person)) {
				return false
			}
		}
		return true
	}
}

type agendaManagedDTO struct {
	Task     agendaTaskDTO `json:"task"`
	Next     *agendaOccDTO `json:"next,omitempty"`
	History  []string      `json:"history"`
	State    string        `json:"state"`
	OpenLate int           `json:"openLate"`
}

// Managed: Gestión. scope=mine (lo que asignó el usuario a otros) o
// scope=area (las áreas de su jefatura; el admin, todas). Indicadores de
// los últimos 90 días.
func (h *AgendaHandler) Managed(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := h.now()
	scope := r.URL.Query().Get("scope")
	v, err := h.loadView(ctx, now.AddDate(0, 0, -90), now.AddDate(0, 0, agendaHorizon))
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	areaFilter, _ := uuid.Parse(r.URL.Query().Get("area"))
	include := func(t db.ListAgendaTasksRow) bool {
		if !t.Active {
			return false
		}
		if scope == "area" {
			if areaFilter != uuid.Nil && t.AreaID != areaFilter {
				return false
			}
			return v.u.admin || v.u.leads[t.AreaID]
		}
		return uuidEq(t.CreatedBy, v.u.id) && !(t.AssigneeKind == "person" && uuidEq(t.AssigneeUserID, v.u.id))
	}
	occs, err := h.Queries.ListAgendaOccurrences(ctx, db.ListAgendaOccurrencesParams{
		FromDay: pgDate(v.today.AddDate(0, 0, -90)), ToDay: pgDate(v.today.AddDate(0, 0, agendaHorizon)), WithLate: true})
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	byTask := map[uuid.UUID][]agendaOccDTO{}
	for _, o := range occs {
		t, ok := v.tasks[o.TaskID]
		if ok && include(t) && o.Status != "waiting" {
			byTask[t.ID] = append(byTask[t.ID], v.occDTO(o, t))
		}
	}
	rows := []agendaManagedDTO{}
	kpi := struct {
		closed, onTime, openLate, atRisk, total int
	}{}
	for _, t := range v.tasks {
		if !include(t) {
			continue
		}
		row := agendaManagedDTO{Task: toAgendaTaskDTO(t, v.u), History: []string{}, State: "ok"}
		if t.Paused {
			row.State = "paused"
		}
		var past []string
		for i := range byTask[t.ID] {
			o := byTask[t.ID][i]
			due, _ := agenda.ParseDate(o.DueDate)
			if !due.After(v.today) {
				kpi.total++
			}
			switch {
			case o.Status == "done":
				kpi.closed++
				if o.OnTime {
					kpi.onTime++
					past = append(past, "ok")
				} else {
					past = append(past, "late")
				}
			case o.Status == "skipped":
				past = append(past, "skip")
			case o.Late:
				row.OpenLate++
				kpi.openLate++
				past = append(past, "open")
			default:
				if row.Next == nil {
					row.Next = &o
				}
			}
		}
		if len(past) > 6 {
			past = past[len(past)-6:]
		}
		row.History = append(row.History, past...)
		if row.OpenLate > 0 {
			row.State = "late"
		} else if n := row.Next; n != nil && row.State == "ok" && n.BizDays <= 1 && agendaAtRisk(*n) {
			row.State = "risk"
			kpi.atRisk++
		}
		if t.FlowID.Valid {
			continue // los pasos de un flujo se ven en Flujos; cuentan en los indicadores
		}
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		order := map[string]int{"late": 0, "risk": 1, "ok": 2, "paused": 3}
		if order[rows[i].State] != order[rows[j].State] {
			return order[rows[i].State] < order[rows[j].State]
		}
		return rows[i].Task.Name < rows[j].Task.Name
	})
	onTimePct := -1
	if den := kpi.closed + kpi.openLate; den > 0 {
		onTimePct = kpi.onTime * 100 / den
	}
	writeData(w, http.StatusOK, map[string]any{"tasks": rows, "onTimePct": onTimePct, "openLate": kpi.openLate, "atRisk": kpi.atRisk, "occurrences": kpi.total})
}

// agendaAtRisk: vence en 1 día hábil o menos y le faltan pasos, o nadie la tomó.
func agendaAtRisk(o agendaOccDTO) bool {
	if o.HolderID == nil {
		return true
	}
	return len(o.Task.Steps) > 0 && len(o.StepsDone) < len(o.Task.Steps)
}

// Preview: las próximas fechas de una recurrencia con el calendario hábil
// del servidor (la pantalla de Nueva tarea las muestra mientras se elige).
func (h *AgendaHandler) Preview(w http.ResponseWriter, r *http.Request) {
	var rec agenda.Recurrence
	if err := decodeJSON(w, r, &rec); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "recurrencia inválida")
		return
	}
	if err := rec.Validate(); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-recurrence", err.Error())
		return
	}
	now := h.now()
	ac, err := loadAgendaCal(r.Context(), h.Queries, now, now.AddDate(2, 0, 0))
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	today := agenda.Day(now, ac.loc)
	type item struct {
		Date      string  `json:"date"`
		MovedFrom *string `json:"movedFrom,omitempty"`
		Reason    string  `json:"reason,omitempty"`
	}
	out := []item{}
	for _, o := range ac.cal.Occurrences(rec, today, today.AddDate(2, 0, 0)) {
		it := item{Date: agenda.FormatDate(o.Date)}
		if o.MovedFrom != nil {
			s := agenda.FormatDate(*o.MovedFrom)
			it.MovedFrom, it.Reason = &s, ac.cal.Holidays[s]
		}
		out = append(out, it)
		if len(out) == 6 {
			break
		}
	}
	writeData(w, http.StatusOK, out)
}
