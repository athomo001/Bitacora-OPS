package handler

import (
	"context"
	"errors"
	"net/http"
	"sort"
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

// ===== Acciones sobre una ocurrencia =====

// occFor carga la ocurrencia del path con su vista (permisos ya calculados).
func (h *AgendaHandler) occFor(w http.ResponseWriter, r *http.Request) (agendaView, db.ListAgendaOccurrencesRow, db.ListAgendaTasksRow, agendaOccDTO, bool) {
	ctx := r.Context()
	var zero agendaOccDTO
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-id", "id inválido")
		return agendaView{}, db.ListAgendaOccurrencesRow{}, db.ListAgendaTasksRow{}, zero, false
	}
	base, err := h.Queries.GetAgendaOccurrence(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "ocurrencia no encontrada")
		return agendaView{}, db.ListAgendaOccurrencesRow{}, db.ListAgendaTasksRow{}, zero, false
	}
	if err != nil {
		agendaFail(w, r, err)
		return agendaView{}, db.ListAgendaOccurrencesRow{}, db.ListAgendaTasksRow{}, zero, false
	}
	day := base.DueDate.Time
	v, err := h.loadView(ctx, day, day)
	if err != nil {
		agendaFail(w, r, err)
		return v, db.ListAgendaOccurrencesRow{}, db.ListAgendaTasksRow{}, zero, false
	}
	occs, err := h.Queries.ListAgendaOccurrences(ctx, db.ListAgendaOccurrencesParams{FromDay: base.DueDate, ToDay: base.DueDate})
	if err != nil {
		agendaFail(w, r, err)
		return v, db.ListAgendaOccurrencesRow{}, db.ListAgendaTasksRow{}, zero, false
	}
	for _, o := range occs {
		if o.ID != id {
			continue
		}
		t := v.tasks[o.TaskID]
		if !v.u.canSeeTask(t) && !uuidEq(o.UserID, v.u.id) {
			break
		}
		return v, o, t, v.occDTO(o, t), true
	}
	problemdetails.Write(w, r, http.StatusNotFound, "not-found", "ocurrencia no encontrada")
	return v, db.ListAgendaOccurrencesRow{}, db.ListAgendaTasksRow{}, zero, false
}

func (h *AgendaHandler) afterOcc(w http.ResponseWriter, r *http.Request, event string, id uuid.UUID, meta map[string]any) {
	ctx := r.Context()
	if meta == nil {
		meta = map[string]any{}
	}
	meta["occurrenceId"] = id.String()
	h.AuditLog.Log(ctx, event, audit.LevelInfo, audit.Success(), meta)
	publishSync(ctx, h.Hub, "agenda.changed", map[string]string{"occurrenceId": id.String()})
	_, o, _, d, ok := h.occFor(w, r)
	if ok && o.ID == id {
		writeData(w, http.StatusOK, d)
	}
}

func agendaDenied(w http.ResponseWriter, r *http.Request, msg string) {
	problemdetails.Write(w, r, http.StatusForbidden, "forbidden", msg)
}

// Take: la toma quien es del nivel ofrecido o está de guardia.
func (h *AgendaHandler) Take(w http.ResponseWriter, r *http.Request) {
	v, o, _, d, ok := h.occFor(w, r)
	if !ok {
		return
	}
	if !d.CanTake {
		agendaDenied(w, r, "esta tarea no se te ofrece o ya la tomó alguien")
		return
	}
	if err := h.Queries.SetOccurrenceHolder(r.Context(), db.SetOccurrenceHolderParams{ID: o.ID, UserID: pgUUIDOf(v.u.id), OfferedLevelID: o.OfferedLevelID, AbsentUserID: o.AbsentUserID}); err != nil {
		agendaFail(w, r, err)
		return
	}
	h.afterOcc(w, r, "agenda.occurrence.taken", o.ID, nil)
}

// Release: la devuelve al nivel (o a la guardia).
func (h *AgendaHandler) Release(w http.ResponseWriter, r *http.Request) {
	v, o, t, d, ok := h.occFor(w, r)
	if !ok {
		return
	}
	if !d.CanRelease {
		agendaDenied(w, r, "solo quien la tiene puede devolverla")
		return
	}
	level := o.OfferedLevelID
	if !level.Valid {
		switch t.AssigneeKind {
		case "level":
			level = t.AssigneeLevelID
		case "person":
			if id, ok := v.u.myLevelIn(t.AreaID); ok {
				level = pgUUIDOf(id)
			}
		}
	}
	if err := h.Queries.SetOccurrenceHolder(r.Context(), db.SetOccurrenceHolderParams{ID: o.ID, OfferedLevelID: level, AbsentUserID: o.AbsentUserID}); err != nil {
		agendaFail(w, r, err)
		return
	}
	h.afterOcc(w, r, "agenda.occurrence.released", o.ID, nil)
}

// Handover: quien la tiene se la pasa a otra persona del área (al cerrar el
// turno, a quien entra).
func (h *AgendaHandler) Handover(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req struct {
		UserID uuid.UUID `json:"userId"`
	}
	if err := decodeJSON(w, r, &req); err != nil || req.UserID == uuid.Nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "elige a quién se la pasas")
		return
	}
	v, o, t, d, ok := h.occFor(w, r)
	if !ok {
		return
	}
	if !d.CanAct || !(uuidEq(o.UserID, v.u.id) || d.CanTake) {
		agendaDenied(w, r, "solo quien la tiene puede traspasarla")
		return
	}
	people, err := h.Queries.ListAreaPeopleLevels(ctx)
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	inArea := false
	for _, p := range people {
		if p.UserID == req.UserID && p.AreaID == t.AreaID {
			inArea = true
		}
	}
	if !inArea {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "esa persona no es del área de la tarea")
		return
	}
	if err := h.Queries.SetOccurrenceHolder(ctx, db.SetOccurrenceHolderParams{ID: o.ID, UserID: pgUUIDOf(req.UserID), OfferedLevelID: o.OfferedLevelID, AbsentUserID: o.AbsentUserID}); err != nil {
		agendaFail(w, r, err)
		return
	}
	h.notifyHandover(ctx, t, o, v.u.id, req.UserID)
	h.afterOcc(w, r, "agenda.occurrence.handover", o.ID, map[string]any{"from": v.u.id.String(), "to": req.UserID.String()})
}

// Steps marca los pasos hechos (como el checklist de turno).
func (h *AgendaHandler) Steps(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Steps []int32 `json:"steps"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "JSON inválido")
		return
	}
	v, o, t, d, ok := h.occFor(w, r)
	if !ok {
		return
	}
	if !d.CanAct {
		agendaDenied(w, r, "tómala primero")
		return
	}
	seen := map[int32]bool{}
	clean := []int32{}
	for _, s := range req.Steps {
		if s >= 0 && int(s) < len(t.Steps) && !seen[s] {
			seen[s] = true
			clean = append(clean, s)
		}
	}
	sort.Slice(clean, func(i, j int) bool { return clean[i] < clean[j] })
	ctx := r.Context()
	if !o.UserID.Valid {
		// marcar un paso la toma
		if err := h.Queries.SetOccurrenceHolder(ctx, db.SetOccurrenceHolderParams{ID: o.ID, UserID: pgUUIDOf(v.u.id), OfferedLevelID: o.OfferedLevelID, AbsentUserID: o.AbsentUserID}); err != nil {
			agendaFail(w, r, err)
			return
		}
	}
	if err := h.Queries.SetOccurrenceSteps(ctx, db.SetOccurrenceStepsParams{ID: o.ID, StepsDone: clean}); err != nil {
		agendaFail(w, r, err)
		return
	}
	h.afterOcc(w, r, "agenda.occurrence.steps", o.ID, map[string]any{"steps": clean})
}

// Done la marca hecha, con nota y enlace opcionales.
func (h *AgendaHandler) Done(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Note string `json:"note"`
		Link string `json:"link"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "JSON inválido")
		return
	}
	req.Note, req.Link = strings.TrimSpace(req.Note), strings.TrimSpace(req.Link)
	if len([]rune(req.Note)) > 5000 || len(req.Link) > 500 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "la nota o el enlace son muy largos")
		return
	}
	v, o, _, d, ok := h.occFor(w, r)
	if !ok {
		return
	}
	if !d.CanAct {
		agendaDenied(w, r, "esta tarea no es tuya")
		return
	}
	n, err := h.Queries.CloseOccurrence(r.Context(), db.CloseOccurrenceParams{ID: o.ID, Status: "done", Note: optText(req.Note), Link: optText(req.Link), ClosedBy: pgUUIDOf(v.u.id), ClosedAt: pgtype.Timestamptz{Time: h.now(), Valid: true}})
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	if n == 0 {
		problemdetails.Write(w, r, http.StatusConflict, "already-closed", "ya estaba cerrada")
		return
	}
	h.advanceFlow(r.Context(), o.ID, v.u.id)
	h.afterOcc(w, r, "agenda.occurrence.done", o.ID, map[string]any{"late": d.Late})
}

// Skip la omite esta vez, con motivo obligatorio.
func (h *AgendaHandler) Skip(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reason string `json:"reason"`
	}
	if err := decodeJSON(w, r, &req); err != nil || strings.TrimSpace(req.Reason) == "" || len([]rune(req.Reason)) > 500 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el motivo es obligatorio (hasta 500 caracteres)")
		return
	}
	v, o, _, d, ok := h.occFor(w, r)
	if !ok {
		return
	}
	if !d.CanSkip {
		agendaDenied(w, r, "la omite el responsable o quien la asignó")
		return
	}
	n, err := h.Queries.CloseOccurrence(r.Context(), db.CloseOccurrenceParams{ID: o.ID, Status: "skipped", SkipReason: optText(strings.TrimSpace(req.Reason)), ClosedBy: pgUUIDOf(v.u.id), ClosedAt: pgtype.Timestamptz{Time: h.now(), Valid: true}})
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	if n == 0 {
		problemdetails.Write(w, r, http.StatusConflict, "already-closed", "ya estaba cerrada")
		return
	}
	// Omitido con motivo, el paso siguiente arranca igual (decisión del dueño).
	h.advanceFlow(r.Context(), o.ID, v.u.id)
	h.afterOcc(w, r, "agenda.occurrence.skipped", o.ID, map[string]any{"reason": req.Reason})
}

// Reopen deshace hecha u omitida.
func (h *AgendaHandler) Reopen(w http.ResponseWriter, r *http.Request) {
	_, o, _, d, ok := h.occFor(w, r)
	if !ok {
		return
	}
	if !d.CanReopen {
		agendaDenied(w, r, "la reabre quien la cerró, quien la tiene o quien la asignó")
		return
	}
	if _, err := h.Queries.ReopenOccurrence(r.Context(), o.ID); err != nil {
		agendaFail(w, r, err)
		return
	}
	h.afterOcc(w, r, "agenda.occurrence.reopened", o.ID, nil)
}

// ===== Cierre de turno =====

// Handover (GET): las tareas propias que siguen abiertas y vencen a más
// tardar el siguiente día hábil, y quienes entran en el próximo turno.
func (h *AgendaHandler) HandoverInfo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := h.now()
	v, err := h.loadView(ctx, now, now.AddDate(0, 0, 7))
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	until := v.ac.cal.AddBusinessDays(v.today, 1)
	occs, err := h.Queries.ListAgendaOccurrences(ctx, db.ListAgendaOccurrencesParams{FromDay: pgDate(v.today), ToDay: pgDate(until), WithLate: true})
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	items := []agendaOccDTO{}
	for _, o := range occs {
		t, ok := v.tasks[o.TaskID]
		if ok && t.Active && o.Status == "pending" && uuidEq(o.UserID, v.u.id) {
			items = append(items, v.occDTO(o, t))
		}
	}
	entering, err := h.enteringShift(ctx, v.u.id, now)
	if err != nil {
		agendaFail(w, r, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"items": items, "entering": entering})
}

type agendaPerson struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Shift string    `json:"shift,omitempty"`
}

// enteringShift: las personas del próximo turno que empieza (hoy más tarde
// o, si no queda ninguno, el primero de mañana), sin contar al usuario.
func (h *AgendaHandler) enteringShift(ctx context.Context, me uuid.UUID, now time.Time) ([]agendaPerson, error) {
	rows, err := h.Queries.ListWorkShiftMembersForHandover(ctx)
	if err != nil {
		return nil, err
	}
	type cand struct {
		start time.Time
		p     agendaPerson
	}
	var cands []cand
	for _, row := range rows {
		loc, err := time.LoadLocation(row.Timezone)
		if err != nil {
			loc = time.UTC
		}
		clock, err := agenda.ParseClock(row.StartTime)
		if err != nil {
			continue
		}
		for add := 0; add <= 1; add++ {
			day := agenda.Day(now, loc).AddDate(0, 0, add)
			start := clock.At(day, loc)
			if !start.After(now) || row.UserID == me {
				continue
			}
			okDay := false
			for _, wd := range row.Weekdays {
				if int(wd) == int(day.Weekday()) {
					okDay = true
				}
			}
			if !okDay || (row.ValidFrom.Valid && day.Before(row.ValidFrom.Time)) || (row.ValidTo.Valid && day.After(row.ValidTo.Time)) {
				continue
			}
			cands = append(cands, cand{start, agendaPerson{ID: row.UserID, Name: row.UserName, Shift: row.ShiftName}})
			break
		}
	}
	if len(cands) == 0 {
		return []agendaPerson{}, nil
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].start.Before(cands[j].start) })
	first := cands[0].start
	out := []agendaPerson{}
	seen := map[uuid.UUID]bool{}
	for _, c := range cands {
		if c.start.Equal(first) && !seen[c.p.ID] {
			seen[c.p.ID] = true
			out = append(out, c.p)
		}
	}
	return out, nil
}

// ===== Informes de Reportes =====

// agendaCloseByReport: enviar un informe a un cliente cierra la ocurrencia
// pendiente de las tareas ligadas a ese informe y cliente (spec/16 §4.3,
// "Si está ligada a un informe de Reportes, enviarlo la cierra sola").
// Mejor esfuerzo: el informe ya salió; un error acá solo se registra.
func agendaCloseByReport(ctx context.Context, q *db.Queries, hub eventPublisher, log *audit.Logger, kind string, org uuid.UUID, history pgtype.UUID, user uuid.UUID, title string, now time.Time) {
	s, err := q.GetAgendaSettings(ctx)
	if err != nil {
		return
	}
	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		loc = time.UTC
	}
	rows, err := q.CloseOccurrenceByReport(ctx, db.CloseOccurrenceByReportParams{
		UserID: user, ReportHistoryID: history, Note: "Informe enviado: " + title, ReportKind: kind, OrganizationID: org,
		UntilDay: pgDate(agenda.Day(now, loc).AddDate(0, 0, 7)), ClosedAt: pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		log.Log(ctx, "agenda.occurrence.report_close_failed", audit.LevelWarn, audit.Failure(err.Error()), map[string]any{"kind": kind})
		return
	}
	for _, row := range rows {
		log.Log(ctx, "agenda.occurrence.done", audit.LevelInfo, audit.Success(), map[string]any{"occurrenceId": row.ID.String(), "byReport": kind})
	}
	if len(rows) > 0 {
		publishSync(ctx, hub, "agenda.changed", map[string]string{})
	}
}

func agendaFail(w http.ResponseWriter, r *http.Request, err error) {
	_ = err
	problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer o guardar la Agenda")
}
