package handler

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/agenda"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// AgendaHandler cubre la Agenda (spec/16 §4.3, 9.3, 000041, diseño aprobado
// por el dueño 2026-10-14): tareas programadas (una vez o recurrentes en días
// hábiles) y sus ocurrencias, con Mis pendientes, Calendario y Gestión.
//
// Quién:
//   - Ve las tareas de sus áreas, las que creó y las que le asignaron; el
//     admin y el perfil Gestión ven todas.
//   - Asigna a sí mismo y a los niveles de abajo de su área (N2 → N1;
//     N3 → N2 y N1). La jefatura, a todo su área. Gestión (CSM) y las
//     jefaturas, también a otras áreas. Hacia arriba no: se pide con un ticket.
//   - Una ocurrencia de un nivel la toma cualquiera de ese nivel; la de una
//     guardia, quien esté de guardia. Omitir (con motivo): el responsable y
//     quien la asignó (decisión del dueño 2026-10-14), y el admin.
type AgendaHandler struct {
	Queries  *db.Queries
	AuditLog *audit.Logger
	Hub      eventPublisher
	Now      func() time.Time
	// Notify avisa asignaciones, traspasos, ausencias, vencimientos y atrasos (9.5).
	Notify *Notifier

	genMu   sync.Mutex
	lastGen time.Time
}

// agendaHorizon: hasta cuántos días adelante se generan las ocurrencias. Más
// allá, el calendario las proyecta sin guardarlas.
const agendaHorizon = 92

// absenceWindow: con cuántos días de anticipación una ausencia de Dotación
// devuelve la tarea al nivel (más lejos, la persona puede volver antes).
const absenceWindow = 7

func (h *AgendaHandler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// ===== Calendario hábil =====

type agendaCal struct {
	cal        agenda.Calendar
	loc        *time.Location
	start, end agenda.Clock
	settings   db.GetAgendaSettingsRow
}

func loadAgendaCal(ctx context.Context, q *db.Queries, from, to time.Time) (agendaCal, error) {
	s, err := q.GetAgendaSettings(ctx)
	if err != nil {
		return agendaCal{}, err
	}
	ac := agendaCal{cal: agenda.Calendar{Holidays: map[string]string{}}, settings: s}
	for _, d := range s.WorkDays {
		if d >= 0 && d <= 6 {
			ac.cal.WorkDays[d] = true
		}
	}
	if ac.loc, err = time.LoadLocation(s.Timezone); err != nil {
		ac.loc = time.UTC
	}
	ac.start, _ = agenda.ParseClock(s.DayStart)
	ac.end, _ = agenda.ParseClock(s.DayEnd)
	hs, err := q.ListHolidaysBetween(ctx, db.ListHolidaysBetweenParams{FromDay: pgDate(from.AddDate(0, 0, -40)), ToDay: pgDate(to.AddDate(0, 0, 40))})
	if err != nil {
		return ac, err
	}
	for _, x := range hs {
		ac.cal.Holidays[agenda.FormatDate(x.Day.Time)] = x.Name
	}
	return ac, nil
}

// dueAt: una ocurrencia vence al final del horario hábil de su día.
func (ac agendaCal) dueAt(day time.Time) time.Time { return ac.end.At(day, ac.loc) }

// ===== Quién es el usuario para la Agenda =====

type agendaUser struct {
	id    uuid.UUID
	admin bool
	// readOnly: auditor o invitado; no se le ofrece ninguna acción.
	readOnly bool
	viewAll  bool
	gestion  bool
	areas    map[uuid.UUID]bool
	rank     map[uuid.UUID]int
	levels   map[uuid.UUID]map[uuid.UUID]int // área → nivel → rango
	leads    map[uuid.UUID]bool
	// scope: las áreas que ve en Gestión una CSM con alcance (nil = todo).
	scope map[uuid.UUID]bool
}

func loadAgendaUser(ctx context.Context, q *db.Queries) (agendaUser, error) {
	user, _ := middleware.UserFromContext(ctx)
	u, err := agendaUserFor(ctx, q, user.ID, user.Role == "admin")
	u.readOnly = user.ReadOnly()
	return u, err
}

// agendaUserFor arma lo mismo para cualquier persona (el resumen diario).
func agendaUserFor(ctx context.Context, q *db.Queries, id uuid.UUID, admin bool) (agendaUser, error) {
	u := agendaUser{id: id, admin: admin, areas: map[uuid.UUID]bool{}, rank: map[uuid.UUID]int{},
		levels: map[uuid.UUID]map[uuid.UUID]int{}, leads: map[uuid.UUID]bool{}}
	rows, err := q.ListUserAgendaGroups(ctx, id)
	if err != nil {
		return u, err
	}
	for _, r := range rows {
		if r.Profile == "gestion" {
			u.gestion = true
		}
		if !r.AreaID.Valid {
			continue
		}
		area := uuid.UUID(r.AreaID.Bytes)
		u.areas[area] = true
		if r.IsLead {
			u.leads[area] = true
		}
		if int(r.LevelRank) > u.rank[area] {
			u.rank[area] = int(r.LevelRank)
		}
		if r.LevelID.Valid {
			if u.levels[area] == nil {
				u.levels[area] = map[uuid.UUID]int{}
			}
			u.levels[area][uuid.UUID(r.LevelID.Bytes)] = int(r.LevelRank)
		}
	}
	u.viewAll = u.admin
	if u.gestion && !u.admin {
		scope, err := loadManagementScope(ctx, q, id)
		if err != nil {
			return u, err
		}
		// Gestión ve la agenda de su alcance: «todo» o sus áreas (spec/16 §3.7.3).
		u.scope, u.viewAll = scope, scope == nil
	}
	return u, nil
}

// crossArea: puede asignar en áreas que no son suyas (Gestión y jefaturas).
func (u agendaUser) crossArea() bool { return u.admin || u.gestion || len(u.leads) > 0 }

// myLevelIn: mi nivel de más rango en el área (para devolver al nivel).
func (u agendaUser) myLevelIn(area uuid.UUID) (uuid.UUID, bool) {
	best, rank, ok := uuid.Nil, -1, false
	for id, r := range u.levels[area] {
		if r > rank {
			best, rank, ok = id, r, true
		}
	}
	return best, ok
}

func (u agendaUser) canSeeTask(t db.ListAgendaTasksRow) bool {
	return u.viewAll || u.areas[t.AreaID] || u.scope[t.AreaID] || uuidEq(t.CreatedBy, u.id) || uuidEq(t.AssigneeUserID, u.id)
}

func (u agendaUser) canEditTask(t db.ListAgendaTasksRow) bool {
	return !u.readOnly && (u.admin || uuidEq(t.CreatedBy, u.id) || u.leads[t.AreaID])
}

func uuidEq(a pgtype.UUID, b uuid.UUID) bool { return a.Valid && uuid.UUID(a.Bytes) == b }

func pgUUIDOf(id uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: id, Valid: true} }

// ===== A quién se puede asignar =====

type agendaAssignee struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Rank    int       `json:"rank,omitempty"`
	Allowed bool      `json:"allowed"`
}

type agendaAreaOptions struct {
	ID     uuid.UUID        `json:"id"`
	Code   string           `json:"code"`
	Name   string           `json:"name"`
	Mine   bool             `json:"mine"`
	Lead   bool             `json:"lead"`
	MyRank int              `json:"myRank"`
	Levels []agendaAssignee `json:"levels"`
	People []agendaAssignee `json:"people"`
	Guards []agendaAssignee `json:"guards"`
}

// assignOptions arma, por área, los niveles, personas y guardias a los que
// el usuario puede asignar (los demás vuelven con allowed=false para que la
// pantalla los muestre apagados).
func (h *AgendaHandler) assignOptions(ctx context.Context, u agendaUser) ([]agendaAreaOptions, error) {
	areas, err := h.Queries.ListTicketAreas(ctx)
	if err != nil {
		return nil, err
	}
	levels, err := h.Queries.ListLevels(ctx)
	if err != nil {
		return nil, err
	}
	people, err := h.Queries.ListAreaPeopleLevels(ctx)
	if err != nil {
		return nil, err
	}
	guards, err := h.Queries.ListAgendaGuards(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]agendaAreaOptions, 0, len(areas))
	for _, a := range areas {
		mine := u.areas[a.ID]
		full := u.admin || u.leads[a.ID] || (!mine && u.crossArea())
		if !mine && !full {
			continue
		}
		opt := agendaAreaOptions{ID: a.ID, Code: a.Code, Name: a.Name, Mine: mine, Lead: u.leads[a.ID], MyRank: u.rank[a.ID],
			Levels: []agendaAssignee{}, People: []agendaAssignee{}, Guards: []agendaAssignee{}}
		myRank := u.rank[a.ID]
		for _, l := range levels {
			if !l.Active {
				continue
			}
			opt.Levels = append(opt.Levels, agendaAssignee{ID: l.ID, Name: l.Name, Rank: int(l.Rank), Allowed: full || int(l.Rank) < myRank})
		}
		best := map[uuid.UUID]int{}
		names := map[uuid.UUID]string{}
		var order []uuid.UUID
		for _, p := range people {
			if p.AreaID != a.ID {
				continue
			}
			if _, seen := names[p.UserID]; !seen {
				order = append(order, p.UserID)
				names[p.UserID] = p.Name
			}
			if int(p.LevelRank) > best[p.UserID] {
				best[p.UserID] = int(p.LevelRank)
			}
		}
		for _, id := range order {
			allowed := full || id == u.id || best[id] < myRank
			opt.People = append(opt.People, agendaAssignee{ID: id, Name: names[id], Rank: best[id], Allowed: allowed})
		}
		for _, g := range guards {
			if uuidEq(g.AreaID, a.ID) {
				// Las guardias no tienen nivel: las asignan desde N2, la jefatura y Gestión.
				opt.Guards = append(opt.Guards, agendaAssignee{ID: g.ID, Name: g.Name, Allowed: full || myRank >= 2})
			}
		}
		out = append(out, opt)
	}
	return out, nil
}

// checkAssign valida el responsable pedido contra assignOptions.
func checkAssign(opts []agendaAreaOptions, me uuid.UUID, area uuid.UUID, kind string, target uuid.UUID) error {
	for _, a := range opts {
		if a.ID != area {
			continue
		}
		list := map[string][]agendaAssignee{"person": a.People, "level": a.Levels, "guard": a.Guards}[kind]
		if kind == "person" && target == me {
			return nil // a uno mismo siempre se puede
		}
		for _, x := range list {
			if x.ID == target {
				if !x.Allowed {
					return errors.New("no puedes asignar a ese responsable: hacia arriba se pide con un ticket")
				}
				return nil
			}
		}
		return errors.New("ese responsable no es del área elegida")
	}
	return errors.New("no puedes asignar tareas en esa área")
}

// ===== Generación de ocurrencias =====

// Generate crea las ocurrencias que faltan hasta agendaHorizon y devuelve al
// nivel las de personas ausentes en Dotación. Corre en el scheduler y antes
// de cada lectura (con un tope de una vez por minuto, salvo force).
func (h *AgendaHandler) Generate(ctx context.Context) error { return h.generate(ctx, true) }

func (h *AgendaHandler) generate(ctx context.Context, force bool) error {
	h.genMu.Lock()
	defer h.genMu.Unlock()
	now := h.now()
	if !force && now.Sub(h.lastGen) < time.Minute {
		return nil
	}
	ac, err := loadAgendaCal(ctx, h.Queries, now, now.AddDate(0, 0, agendaHorizon))
	if err != nil {
		return err
	}
	today := agenda.Day(now, ac.loc)
	to := today.AddDate(0, 0, agendaHorizon)
	tasks, err := h.Queries.ListAgendaTasks(ctx, false)
	if err != nil {
		return err
	}
	for _, t := range tasks {
		if t.Paused || t.FlowID.Valid {
			continue // los pasos de un flujo nacen con cada vuelta (generateFlows)
		}
		var rec agenda.Recurrence
		if json.Unmarshal(t.Recurrence, &rec) != nil {
			continue
		}
		for _, o := range ac.cal.Occurrences(rec, today, to) {
			p := db.InsertAgendaOccurrenceParams{TaskID: t.ID, DueDate: pgDate(o.Date)}
			if o.MovedFrom != nil {
				p.MovedFrom = pgDate(*o.MovedFrom)
			}
			switch t.AssigneeKind {
			case "person":
				p.UserID = t.AssigneeUserID
			case "level":
				p.OfferedLevelID = t.AssigneeLevelID
			}
			if _, err := h.Queries.InsertAgendaOccurrence(ctx, p); err != nil {
				return err
			}
		}
	}
	if err := h.generateFlows(ctx, ac, today, to, tasks); err != nil {
		return err
	}
	if err := h.applyAbsences(ctx, ac, today, tasks); err != nil {
		return err
	}
	h.lastGen = now
	return nil
}

// applyAbsences: si quien tiene una ocurrencia está de vacaciones o con
// licencia ese día (Dotación), vuelve a su nivel en el área de la tarea. El
// aviso a la jefatura llega con el centro de notificaciones (9.5); mientras,
// la jefatura lo ve en Gestión.
func (h *AgendaHandler) applyAbsences(ctx context.Context, ac agendaCal, today time.Time, tasks []db.ListAgendaTasksRow) error {
	until := ac.cal.AddBusinessDays(today, absenceWindow)
	abs, err := h.Queries.ListAbsences(ctx, db.ListAbsencesParams{FromDay: pgDate(today), ToDay: pgDate(until)})
	if err != nil || len(abs) == 0 {
		return err
	}
	absent := map[string]bool{}
	for _, a := range abs {
		absent[a.UserID.String()+agenda.FormatDate(a.AssignedDate.Time)] = true
	}
	occs, err := h.Queries.ListAgendaOccurrences(ctx, db.ListAgendaOccurrencesParams{FromDay: pgDate(today), ToDay: pgDate(until)})
	if err != nil {
		return err
	}
	areaOf := map[uuid.UUID]uuid.UUID{}
	for _, t := range tasks {
		areaOf[t.ID] = t.AreaID
	}
	people, err := h.Queries.ListAreaPeopleLevels(ctx)
	if err != nil {
		return err
	}
	for _, o := range occs {
		if o.Status != "pending" || !o.UserID.Valid {
			continue
		}
		uid := uuid.UUID(o.UserID.Bytes)
		if !absent[uid.String()+agenda.FormatDate(o.DueDate.Time)] {
			continue
		}
		var level pgtype.UUID
		rank := int32(-1)
		for _, p := range people {
			if p.UserID == uid && p.AreaID == areaOf[o.TaskID] && p.LevelID.Valid && p.LevelRank > rank {
				level, rank = p.LevelID, p.LevelRank
			}
		}
		if !level.Valid {
			continue // sin nivel en el área no hay a quién devolverla: queda donde está
		}
		if err := h.Queries.SetOccurrenceHolder(ctx, db.SetOccurrenceHolderParams{ID: o.ID, OfferedLevelID: level, AbsentUserID: o.UserID}); err != nil {
			return err
		}
		h.AuditLog.Log(ctx, "agenda.occurrence.absence", audit.LevelInfo, audit.Success(), map[string]any{
			"occurrenceId": o.ID.String(), "userId": uid.String(), "dueDate": agenda.FormatDate(o.DueDate.Time)})
		for _, t := range tasks {
			if t.ID == o.TaskID {
				h.notifyAbsence(ctx, t, o, uuid.UUID(level.Bytes))
			}
		}
	}
	return nil
}
