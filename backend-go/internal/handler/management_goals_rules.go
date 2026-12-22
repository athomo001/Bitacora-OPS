package handler

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/agenda"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// GoalAction es POST /api/goals/{id}/{action}: risk (marcar o quitar «en
// riesgo»), complete (marcarla cumplida), confirm (la jefatura confirma una
// que cuenta para el bono), validate (la CSM valida la certificación) y
// reopen (con fecha nueva).
func (h *ManagementHandler) GoalAction(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, c, g, row, ok := h.goalFor(w, r)
	if !ok {
		return
	}
	var req struct {
		Risk    bool   `json:"risk"`
		DueDate string `json:"dueDate"`
		Reason  string `json:"reason"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(w, r, &req); err != nil {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "JSON inválido")
			return
		}
	}
	now := pgtype.Timestamptz{Time: h.now(), Valid: true}
	action := r.PathValue("action")
	var event string
	switch action {
	case "risk":
		if !g.CanMark || g.State == "done" || g.State == "failed" || g.State == "not_needed" {
			problemdetails.Write(w, r, http.StatusConflict, "goal-closed", "la meta ya está cerrada")
			return
		}
		if err := h.Queries.SetGoalRisk(ctx, db.SetGoalRiskParams{ID: g.ID, ManualRisk: req.Risk}); err != nil {
			mgmtFail(w, r)
			return
		}
		event = map[bool]string{true: "Marcada en riesgo", false: "Se quitó «en riesgo»"}[req.Risk]
	case "complete":
		if !g.CanMark || g.State == "done" || g.State == "confirm" || row.Outcome.Valid {
			problemdetails.Write(w, r, http.StatusConflict, "goal-closed", "la meta ya está cerrada")
			return
		}
		if g.ValidationRequired && g.ValidatedAt == nil {
			problemdetails.Write(w, r, http.StatusConflict, "validation-missing", "falta que la CSM valide la certificación")
			return
		}
		p := db.SetGoalCompletedParams{ID: g.ID, CompletedAt: now, CompletedBy: pgUUIDOf(u.id)}
		event = "Marcada lograda"
		// Quien puede confirmar no necesita pedírselo a nadie.
		if row.BonusRank.Valid && (g.CanEdit && (u.admin || !uuidEq(row.PersonUserID, u.id))) {
			p.ConfirmedAt, p.ConfirmedBy = now, pgUUIDOf(u.id)
		} else if row.BonusRank.Valid {
			event = "Marcada lograda: espera la confirmación de la jefatura"
		}
		if err := h.Queries.SetGoalCompleted(ctx, p); err != nil {
			mgmtFail(w, r)
			return
		}
	case "confirm":
		if !g.CanConfirm {
			problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "la confirma la jefatura de la persona o el admin")
			return
		}
		if err := h.Queries.SetGoalCompleted(ctx, db.SetGoalCompletedParams{ID: g.ID, CompletedAt: row.CompletedAt, CompletedBy: row.CompletedBy,
			ConfirmedAt: now, ConfirmedBy: pgUUIDOf(u.id)}); err != nil {
			mgmtFail(w, r)
			return
		}
		event = "Confirmada por la jefatura: lograda"
		h.AuditLog.Log(ctx, "goal.bonus.confirmed", audit.LevelWarn, audit.Success(), map[string]any{"goalId": g.ID.String(), "personId": uuidString(uuidPtr(row.PersonUserID)), "bonus": row.BonusRank.String})
	case "validate":
		if !g.CanValidate {
			problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "la valida la CSM o el admin, con los hitos hechos")
			return
		}
		if err := h.Queries.SetGoalValidated(ctx, db.SetGoalValidatedParams{ID: g.ID, ValidatedBy: pgUUIDOf(u.id)}); err != nil {
			mgmtFail(w, r)
			return
		}
		// El historial antes de que se cumpla sola.
		h.goalEvent(ctx, g.ID, "Certificación validada por la CSM", u.id)
		h.reconcileGoal(ctx, g.ID)
	case "reopen":
		if !g.CanEdit || (g.State != "failed" && g.State != "done") {
			problemdetails.Write(w, r, http.StatusConflict, "goal-open", "se reabre una meta cumplida o no cumplida")
			return
		}
		due, err := agenda.ParseDate(req.DueDate)
		if err != nil || due.Before(c.today) {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "elige una fecha nueva desde hoy")
			return
		}
		if err := h.Queries.ReopenGoal(ctx, db.ReopenGoalParams{ID: g.ID, DueDate: pgDate(due)}); err != nil {
			mgmtFail(w, r)
			return
		}
		event = "Reabierta con fecha " + due.Format("02-01-2006")
	case "not-achieved":
		// Rindió y no pasó: queda el dato y sigue la regla de la persona.
		if !g.CanOutcome {
			problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "la marca no lograda la jefatura de la persona o el admin")
			return
		}
		reason := strings.TrimSpace(req.Reason)
		if reason == "" || len([]rune(reason)) > 300 {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "escribe el motivo (hasta 300 caracteres)")
			return
		}
		if row.CompletedAt.Valid {
			if err := h.Queries.SetGoalCompleted(ctx, db.SetGoalCompletedParams{ID: g.ID}); err != nil {
				mgmtFail(w, r)
				return
			}
		}
		if err := h.Queries.SetGoalOutcome(ctx, db.SetGoalOutcomeParams{ID: g.ID, Outcome: optText("not_achieved"), OutcomeReason: optText(reason),
			OutcomeBy: pgUUIDOf(u.id)}); err != nil {
			mgmtFail(w, r)
			return
		}
		event = "No lograda: " + reason
	default:
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "acción desconocida")
		return
	}
	if event != "" {
		h.goalEvent(ctx, g.ID, event, u.id)
	}
	h.applyPersonRule(ctx, row.PersonUserID)
	h.AuditLog.Log(ctx, "goal."+action, audit.LevelInfo, audit.Success(), map[string]any{"goalId": g.ID.String()})
	publishSync(ctx, h.Hub, "management.changed", map[string]string{"goalId": g.ID.String()})
	h.writeGoal(w, r, http.StatusOK)
}

// rankName: «la meta primaria» en los textos del historial.
var rankName = map[string]string{"primary": "la meta primaria", "secondary": "la meta secundaria", "tertiary": "la meta terciaria"}

// achieved: lograda de verdad (las de escalón, ya confirmadas).
func achieved(g db.ListGoalsRow) bool {
	return g.CompletedAt.Valid && (!g.BonusRank.Valid || g.ConfirmedAt.Valid) && !g.Outcome.Valid
}

// applyPersonRule aplica la regla de la persona a sus metas con escalón: si
// logró la que la regla pide (cualquiera, la primaria o la secundaria), las
// demás abiertas quedan «No hace falta»; si deja de estar lograda, vuelven a
// abrirse. Con «Todas cuentan» no cierra ninguna.
func (h *ManagementHandler) applyPersonRule(ctx context.Context, person pgtype.UUID) {
	if !person.Valid {
		return
	}
	rows, err := h.Queries.ListGoals(ctx, db.ListGoalsParams{PersonID: person})
	if err != nil || len(rows) == 0 {
		return
	}
	rule := rows[0].PersonRule
	var winner *db.ListGoalsRow
	for i, g := range rows {
		if g.BonusRank.Valid && achieved(g) && (rule == "any" || rule == g.BonusRank.String) {
			winner = &rows[i]
			break
		}
	}
	for _, g := range rows {
		if !g.BonusRank.Valid || g.CompletedAt.Valid {
			continue
		}
		switch {
		case winner != nil && g.ID != winner.ID && !g.Outcome.Valid:
			reason := "Logró " + rankName[winner.BonusRank.String] + " «" + winner.Name + "»"
			if err := h.Queries.SetGoalOutcome(ctx, db.SetGoalOutcomeParams{ID: g.ID, Outcome: optText("not_needed"), OutcomeReason: optText(reason)}); err == nil {
				h.goalEvent(ctx, g.ID, "No hace falta: "+reason, uuid.Nil)
			}
		case winner == nil && g.Outcome.String == "not_needed":
			if err := h.Queries.SetGoalOutcome(ctx, db.SetGoalOutcomeParams{ID: g.ID}); err == nil {
				h.goalEvent(ctx, g.ID, "Vuelve a estar en curso: ya no hay una meta lograda que la reemplace", uuid.Nil)
			}
		}
	}
}

// PersonRule es PUT /api/goal-rules/{userId} {rule}: la regla de las metas
// de una persona (all | any | primary | secondary); la cambian su jefatura o
// el admin.
func (h *ManagementHandler) PersonRule(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	person, err := uuid.Parse(r.PathValue("userId"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "persona no encontrada")
		return
	}
	u, err := loadAgendaUser(ctx, h.Queries)
	if err != nil {
		mgmtFail(w, r)
		return
	}
	leads, err := h.Queries.ListLeadUserIDsOfPerson(ctx, person)
	if err != nil {
		mgmtFail(w, r)
		return
	}
	lead := false
	for _, id := range leads {
		lead = lead || id == u.id
	}
	if (!u.admin && !lead) || u.id == person {
		problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "la regla la pone la jefatura de la persona o el admin")
		return
	}
	var req struct {
		Rule string `json:"rule"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "JSON inválido")
		return
	}
	switch req.Rule {
	case "all":
		err = h.Queries.DeleteGoalPersonRule(ctx, person)
	case "any", "primary", "secondary":
		err = h.Queries.SetGoalPersonRule(ctx, db.SetGoalPersonRuleParams{UserID: person, Rule: req.Rule, UpdatedBy: pgUUIDOf(u.id)})
	default:
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "regla: all, any, primary o secondary")
		return
	}
	if isForeignKeyViolation(err) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "persona no encontrada")
		return
	}
	if err != nil {
		mgmtFail(w, r)
		return
	}
	h.applyPersonRule(ctx, pgUUIDOf(person))
	h.AuditLog.Log(ctx, "goal.person_rule", audit.LevelInfo, audit.Success(), map[string]any{"personId": person.String(), "rule": req.Rule})
	publishSync(ctx, h.Hub, "management.changed", map[string]string{})
	writeData(w, http.StatusOK, map[string]string{"rule": req.Rule})
}

// ===== Hitos que se marcan solos =====

// syncLinked marca o desmarca los hitos enlazados según su ticket o su tarea
// y deja la constancia en el historial de la meta. Corre al leer metas y en
// el scheduler (así no hace falta engancharse en cada lugar que resuelve un
// ticket: la Ticketera, la Bitácora, un padre, GLPI…).
func (h *ManagementHandler) syncLinked(ctx context.Context) {
	touched := map[uuid.UUID]bool{}
	if rows, err := h.Queries.SyncMilestonesFromTickets(ctx); err == nil {
		for _, x := range rows {
			who := ""
			if x.DoneByName.String != "" {
				who = " (" + x.DoneByName.String + ")"
			}
			h.goalEvent(ctx, x.GoalID, fmt.Sprintf("Hito «%s» cumplido por %s%s", x.Name, x.TicketNumber, who), uuid.Nil)
			touched[x.GoalID] = true
		}
	}
	if rows, err := h.Queries.UnsyncMilestonesFromTickets(ctx); err == nil {
		for _, x := range rows {
			h.goalEvent(ctx, x.GoalID, fmt.Sprintf("Hito «%s» desmarcado: %s se reabrió", x.Name, x.TicketNumber), uuid.Nil)
			touched[x.GoalID] = true
		}
	}
	if rows, err := h.Queries.SyncMilestonesFromTasks(ctx); err == nil {
		for _, x := range rows {
			who := ""
			if x.DoneByName.String != "" {
				who = " (" + x.DoneByName.String + ")"
			}
			h.goalEvent(ctx, x.GoalID, fmt.Sprintf("Hito «%s» cumplido por la tarea «%s»%s", x.Name, x.TaskName, who), uuid.Nil)
			touched[x.GoalID] = true
		}
	}
	if rows, err := h.Queries.UnsyncMilestonesFromTasks(ctx); err == nil {
		for _, x := range rows {
			h.goalEvent(ctx, x.GoalID, fmt.Sprintf("Hito «%s» desmarcado: su tarea se reabrió", x.Name), uuid.Nil)
			touched[x.GoalID] = true
		}
	}
	for id := range touched {
		h.reconcileGoal(ctx, id)
	}
	if len(touched) > 0 {
		publishSync(ctx, h.Hub, "management.changed", map[string]string{})
	}
}

// reconcileGoal: con todos los hitos hechos (y la validación de la CSM si se
// pide) la meta se cumple sola; si después se desmarca un hito, vuelve a
// estar en curso (salvo que alguien la haya marcado o confirmado a mano). Si
// solo falta la validación, avisa una vez a las CSM que la validan.
func (h *ManagementHandler) reconcileGoal(ctx context.Context, id uuid.UUID) {
	rows, err := h.Queries.ListGoals(ctx, db.ListGoalsParams{GoalID: pgUUIDOf(id)})
	if err != nil || len(rows) == 0 {
		return
	}
	g := rows[0]
	defer h.applyPersonRule(ctx, g.PersonUserID)
	if g.Outcome.Valid {
		return // no lograda o no hace falta: los hitos no la cumplen
	}
	validated := !g.ValidationRequired || g.ValidatedAt.Valid
	// Sin hitos, la validación de la CSM es lo único que la cumple.
	allDone := g.MilestonesDone == g.Milestones && (g.Milestones > 0 || (g.ValidationRequired && g.ValidatedAt.Valid))
	ready := allDone && validated
	switch {
	case ready && !g.CompletedAt.Valid:
		if err := h.Queries.SetGoalCompleted(ctx, db.SetGoalCompletedParams{ID: id, CompletedAt: pgtype.Timestamptz{Time: h.now(), Valid: true}}); err != nil {
			logged("SetGoalCompleted", err)
			return
		}
		text := "Lograda: todos los hitos están hechos"
		if g.BonusRank.Valid {
			text = "Hitos completos: espera la confirmación de la jefatura"
		}
		h.goalEvent(ctx, id, text, uuid.Nil)
	case !ready && g.CompletedAt.Valid && !g.CompletedBy.Valid && !g.ConfirmedAt.Valid && g.Milestones > 0:
		if err := h.Queries.SetGoalCompleted(ctx, db.SetGoalCompletedParams{ID: id}); err != nil {
			logged("SetGoalCompleted", err)
			return
		}
		h.goalEvent(ctx, id, "Vuelve a estar en curso: falta un hito o la validación de la CSM", uuid.Nil)
	case !validated && g.MilestonesDone == g.Milestones && g.Milestones > 0 && !g.CompletedAt.Valid:
		h.askValidation(ctx, g)
	}
}

// askValidation: los hitos están hechos y falta que la CSM valide la
// certificación. Queda en el historial y avisa en la campana, una sola vez.
func (h *ManagementHandler) askValidation(ctx context.Context, g db.ListGoalsRow) {
	fresh, err := h.Queries.InsertGoalAlert(ctx, db.InsertGoalAlertParams{GoalID: g.ID, Alert: "validate"})
	if err != nil || fresh == 0 {
		return
	}
	h.goalEvent(ctx, g.ID, "Hitos completos: falta la validación de la CSM", uuid.Nil)
	ids, err := h.Queries.ListGoalValidators(ctx, g.PersonUserID)
	if err != nil {
		return
	}
	h.Notify.Send(ctx, ids, NotifMsg{Kind: NotifAgendaAssigned, Title: "Valida la certificación «" + g.Name + "»",
		Body: g.PersonDisplay + " completó los hitos", Link: "/management?tab=goals"})
}

// SyncTick corre en el scheduler: los hitos enlazados se marcan aunque nadie
// abra la Gestión.
func (h *ManagementHandler) SyncTick(ctx context.Context) error {
	h.syncLinked(ctx)
	return nil
}
