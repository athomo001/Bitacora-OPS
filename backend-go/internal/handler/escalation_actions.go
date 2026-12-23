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
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/escalation"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ===== Intentos de contacto (HU-1t) =====

type actionRequest struct {
	scope
	PolicyID    *uuid.UUID `json:"policyId"`
	StepOrder   int32      `json:"stepOrder"`
	MemberID    *uuid.UUID `json:"memberId"`
	ContactID   *uuid.UUID `json:"contactId"`
	ChannelType string     `json:"channelType"`
	Result      string     `json:"result"`
	Notes       *string    `json:"notes"`
	EntryID     *uuid.UUID `json:"entryId"`
	// Since es cuándo empezó el incidente en curso: los intentos anteriores a
	// esa hora no cuentan como "ya intentados" para el modo sequential.
	Since *time.Time `json:"since"`
	// IncidentID: el incidente (evento enlazado a GLPI o ticket interno) al
	// que pertenece el intento; manda sobre Since.
	IncidentID *uuid.UUID `json:"incidentId"`
}

type actionLogDTO struct {
	ID               uuid.UUID  `json:"id"`
	PolicyID         *uuid.UUID `json:"policyId,omitempty"`
	StepOrder        int32      `json:"stepOrder"`
	ContactID        *uuid.UUID `json:"contactId,omitempty"`
	ContactName      *string    `json:"contactName,omitempty"`
	ChannelType      string     `json:"channelType"`
	Result           string     `json:"result"`
	Notes            *string    `json:"notes,omitempty"`
	EntryID          *uuid.UUID `json:"entryId,omitempty"`
	OperatorID       uuid.UUID  `json:"operatorId"`
	OperatorUsername string     `json:"operatorUsername,omitempty"`
	IncidentID       *uuid.UUID `json:"incidentId,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
}

// RecordAction es POST /api/escalation/actions: registra el intento (fila
// inmutable, trigger de la migración 000004) y dice a quién llamar después.
// Se identifica la resolución por el mismo scope de /resolve (sirve también
// para las resoluciones por cobertura, que no tienen policyId).
func (h *EscalationHandler) RecordAction(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req actionRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	if req.scope.count() != 1 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-scope", "indica exactamente uno: serviceId, assetId o territorialUnitId (el mismo de /resolve)")
		return
	}
	if !escalation.ValidResult(req.Result) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "result debe ser answered, no_answer, busy, unreachable o escalated_next_tier")
		return
	}
	if !channelTypes[req.ChannelType] {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "channelType debe ser call, whatsapp, sms, email u other")
		return
	}
	if !h.checkModule(w, r, req.scope) {
		return
	}
	res, ok := h.resolveVisible(w, r, req.scope)
	if !ok {
		return
	}
	if req.PolicyID != nil && (res.PolicyID == nil || *res.PolicyID != *req.PolicyID) {
		problemdetails.Write(w, r, http.StatusConflict, "stale-resolution", "la política de escalamiento cambió desde que resolviste; vuelve a resolver")
		return
	}
	var step *escalation.Step
	for i := range res.steps {
		if res.steps[i].Order == req.StepOrder {
			step = &res.steps[i]
		}
	}
	if step == nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-step", "ese paso no existe en el escalamiento resuelto")
		return
	}

	// A quién se intentó: por memberId (lo que manda la UI) o por contactId (contrato original).
	var member *memberInfo
	for id, m := range res.members {
		if m.stepOr != req.StepOrder {
			continue
		}
		if (req.MemberID != nil && id == *req.MemberID) || (req.ContactID != nil && m.dto.ContactID != nil && *m.dto.ContactID == *req.ContactID) {
			mm := m
			member = &mm
		}
	}
	if member == nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-member", "esa persona no es miembro del paso indicado")
		return
	}

	var incident, incidentEntry pgtype.UUID
	since := h.now().Add(-12 * time.Hour)
	if req.Since != nil {
		since = *req.Since
	}
	if req.IncidentID != nil {
		inc, err := h.Queries.GetEscalationIncident(ctx, *req.IncidentID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el incidente")
			return
		}
		acc, ok := mustLoadAreaAccess(w, r, h.Queries)
		if !ok {
			return
		}
		// Uno de otro departamento es como si no existiera (000081).
		if err != nil || !acc.seesArea(inc.AreaID) {
			problemdetails.Write(w, r, http.StatusNotFound, "incident-not-found", "el incidente no existe")
			return
		}
		if inc.ClosedAt.Valid {
			problemdetails.Write(w, r, http.StatusConflict, "incident-closed", "el incidente está cerrado: reábrelo para registrar más intentos")
			return
		}
		incident = pgtype.UUID{Bytes: inc.ID, Valid: true}
		incidentEntry = inc.EntryID
		since = inc.OpenedAt.Time
	}

	operator, _ := middleware.UserFromContext(ctx)
	notes := strings.TrimSpace(deref(req.Notes))
	if member.dto.UserID != nil {
		// escalation_action_logs.contact_id solo referencia contacts: si el
		// miembro es un usuario interno, se deja constancia en las notas.
		notes = strings.TrimSpace("[usuario interno: " + member.dto.Name + "] " + notes)
	}
	var policy pgtype.UUID
	if res.PolicyID != nil {
		policy = pgtype.UUID{Bytes: *res.PolicyID, Valid: true}
	}
	log, err := h.Queries.InsertActionLog(ctx, db.InsertActionLogParams{
		EntryID: optionalUUID(req.EntryID), PolicyID: policy, StepOrder: req.StepOrder,
		ContactID: optionalUUID(member.dto.ContactID), ChannelType: db.ContactChannelType(req.ChannelType),
		Result: db.ContactAttemptResult(req.Result), Notes: nonEmptyText(&notes), OperatorID: operator.ID,
		IncidentID: incident,
	})
	if isForeignKeyViolation(err) {
		// Lo único que puede faltar a esta altura es la entrada de bitácora
		// (política, contacto y operador ya se validaron arriba).
		problemdetails.Write(w, r, http.StatusNotFound, "entry-not-found", "la entrada de bitácora indicada en entryId no existe")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo registrar el intento")
		return
	}

	// Quiénes ya se intentaron en este paso durante el incidente en curso.
	tried := []uuid.UUID{member.dto.ID}
	if res.PolicyID != nil {
		contacts, err := h.Queries.ListTriedContactsForStep(ctx, db.ListTriedContactsForStepParams{
			PolicyID: policy, StepOrder: req.StepOrder, Since: pgtype.Timestamptz{Time: since, Valid: true}, IncidentID: incident,
		})
		if err == nil {
			for _, c := range contacts {
				for id, m := range res.members {
					if m.stepOr == req.StepOrder && m.dto.ContactID != nil && c.Valid && *m.dto.ContactID == uuid.UUID(c.Bytes) {
						tried = append(tried, id)
					}
				}
			}
		}
	}
	next := escalation.Next(res.steps, req.StepOrder, tried, escalation.Result(req.Result))

	resp := map[string]any{
		"actionLog":           toActionLogDTO(log, member.dto.Name, operator.Username),
		"escalatedToNextStep": next.EscalatedToNextStep,
		"exhausted":           next.Exhausted,
	}
	if next.NextMember != nil {
		resp["nextMember"] = res.members[next.NextMember.ID].dto
	}
	if next.EscalatedToNextStep {
		resp["nextStepOrder"] = next.NextStepOrder
		for _, st := range res.Steps {
			if st.Order == next.NextStepOrder {
				resp["nextStepTeam"] = st.Team
				resp["waitBeforeEscalateMinutes"] = st.WaitBeforeEscalateMinutes
			}
		}
	}
	// HU-1t punto 2: la evidencia queda sola en la bitácora — en la entrada
	// del incidente o, sin incidente, en la entrada indicada.
	logEntry := incidentEntry
	if !logEntry.Valid {
		logEntry = optionalUUID(req.EntryID)
	}
	if logEntry.Valid {
		var nextStep int32
		if next.EscalatedToNextStep {
			nextStep = next.NextStepOrder
		}
		text := attemptText(req.StepOrder, member.dto.Name, req.Result, req.ChannelType, deref(req.Notes), nextStep)
		resp["loggedToEntry"] = h.logToEntry(ctx, logEntry, operator.ID, text)
		resp["entryId"] = uuid.UUID(logEntry.Bytes)
	}
	h.AuditLog.Log(ctx, "escalation.action", audit.LevelInfo, audit.Success(), map[string]any{
		"actionLogId": log.ID.String(), "stepOrder": req.StepOrder, "result": req.Result, "channelType": req.ChannelType,
		"escalatedToNextStep": next.EscalatedToNextStep,
	})
	writeData(w, http.StatusCreated, resp)
}

func toActionLogDTO(l db.EscalationActionLog, contactName, operator string) actionLogDTO {
	dto := actionLogDTO{ID: l.ID, PolicyID: uuidPtr(l.PolicyID), StepOrder: l.StepOrder, ContactID: uuidPtr(l.ContactID),
		ChannelType: string(l.ChannelType), Result: string(l.Result), Notes: textPtr(l.Notes), EntryID: uuidPtr(l.EntryID),
		OperatorID: l.OperatorID, OperatorUsername: operator, IncidentID: uuidPtr(l.IncidentID), CreatedAt: l.CreatedAt.Time}
	if contactName != "" {
		dto.ContactName = &contactName
	}
	return dto
}

// ListActions es GET /api/escalation/actions?policyId=&entryId=&since= —
// la línea de tiempo de intentos que muestra la pantalla de escalamiento.
func (h *EscalationHandler) ListActions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	policy, e1 := queryUUID(q.Get("policyId"))
	entry, e2 := queryUUID(q.Get("entryId"))
	incident, e3 := queryUUID(q.Get("incidentId"))
	if e1 != nil || e2 != nil || e3 != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-parameter", "policyId/entryId/incidentId inválido")
		return
	}
	var since pgtype.Timestamptz
	if raw := q.Get("since"); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-parameter", "since debe ser RFC3339")
			return
		}
		since = pgtype.Timestamptz{Time: t, Valid: true}
	}
	acc, ok := mustLoadAreaAccess(w, r, h.Queries)
	if !ok {
		return
	}
	// De políticas que ve y de incidentes de su departamento (000081).
	rows, err := h.Queries.ListActionLogs(r.Context(), db.ListActionLogsParams{PolicyID: policy, EntryID: entry, IncidentID: incident, Since: since, MaxRows: 200,
		PolicyAreas: acc.ownAreas(), VisibleAreas: acc.deptAreas()})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer los intentos")
		return
	}
	dtos := make([]actionLogDTO, 0, len(rows))
	for _, l := range rows {
		dto := toActionLogDTO(db.EscalationActionLog{ID: l.ID, EntryID: l.EntryID, PolicyID: l.PolicyID, StepOrder: l.StepOrder,
			ContactID: l.ContactID, ChannelType: l.ChannelType, Result: l.Result, Notes: l.Notes, OperatorID: l.OperatorID,
			CreatedAt: l.CreatedAt, IncidentID: l.IncidentID}, l.ContactName.String, l.OperatorUsername)
		dtos = append(dtos, dto)
	}
	writeData(w, http.StatusOK, dtos)
}

// ===== Notificación por correo (HU-3b) =====

type notifyRequest struct {
	scope
	Message  string `json:"message"`
	Severity string `json:"severity"`
	// StepOrder elige a qué paso va el aviso (el botón "Escalar (correo)" avisa
	// al paso siguiente); sin él, al primero, como siempre.
	StepOrder *int32 `json:"stepOrder,omitempty"`
}

// notifyStepIndex es la posición del paso al que va el aviso: el pedido, o el
// primero si no se indicó. false si el pedido no existe en la política.
func notifyStepIndex(steps []resolvedStepDTO, order *int32) (int, bool) {
	if order == nil {
		return 0, len(steps) > 0
	}
	for i, st := range steps {
		if st.Order == *order {
			return i, true
		}
	}
	return 0, false
}

// Notify es POST /api/escalation/notify: resuelve igual que /resolve, revisa
// ventanas de mantenimiento y despacha el correo real a los destinatarios
// del primer paso (todo el equipo si el paso es pool). Cada llamada —enviada,
// suprimida o fallida— queda en audit_log y se devuelve su id.
func (h *EscalationHandler) Notify(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req notifyRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	req.Message = strings.TrimSpace(req.Message)
	if req.scope.count() != 1 || req.Message == "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "indica exactamente un scope (serviceId, assetId o territorialUnitId) y el mensaje")
		return
	}
	if !h.checkModule(w, r, req.scope) {
		return
	}
	res, ok := h.resolveVisible(w, r, req.scope)
	if !ok {
		return
	}
	if len(res.Steps) == 0 {
		problemdetails.Write(w, r, http.StatusNotFound, "no-escalation-policy", "la política de escalamiento no tiene pasos configurados")
		return
	}

	window, err := h.activeWindow(ctx, req.scope, res)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron revisar las ventanas de mantenimiento")
		return
	}
	scopeMeta := map[string]any{"resolvedVia": res.ResolvedVia, "message": req.Message, "severity": req.Severity}
	if window != nil && window.Suppress {
		scopeMeta["maintenanceWindowId"] = window.ID.String()
		auditID := h.AuditLog.Log(ctx, "escalation.notify.suppressed", audit.LevelWarn, audit.Success(), scopeMeta)
		writeData(w, http.StatusOK, map[string]any{"sent": false, "reason": "maintenance_window", "maintenanceWindowId": window.ID, "maintenanceWindowTitle": window.Title, "auditLogId": auditID})
		return
	}

	idx, ok := notifyStepIndex(res.Steps, req.StepOrder)
	if !ok {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "ese paso no existe en la política de escalamiento")
		return
	}
	first := res.steps[idx]
	firstDTO := res.Steps[idx]
	scopeMeta["stepOrder"] = firstDTO.Order
	var to, cc []string
	var recipients []map[string]any
	for _, m := range escalation.Recipients(first.Mode, first.Members) {
		info := res.members[m.ID].dto
		email := ""
		for _, c := range info.Channels {
			if c.ChannelType == "email" {
				email = c.Value
				break
			}
		}
		if email == "" {
			recipients = append(recipients, map[string]any{"name": info.Name, "skipped": "sin correo configurado"})
			continue
		}
		if info.RecipientType == "cc" {
			cc = append(cc, email)
		} else {
			to = append(to, email)
		}
		recipients = append(recipients, map[string]any{"name": info.Name, "email": email, "recipientType": info.RecipientType})
	}
	if len(to) == 0 && len(cc) > 0 {
		to, cc = cc, nil // un correo necesita al menos un To
	}
	if len(to) == 0 {
		auditID := h.AuditLog.Log(ctx, "escalation.notify.failed", audit.LevelWarn, audit.Failure("sin destinatarios con correo"), scopeMeta)
		writeData(w, http.StatusOK, map[string]any{"sent": false, "reason": "no_email_recipients", "team": firstDTO.Team, "recipients": recipients, "auditLogId": auditID})
		return
	}

	sender, _, err := buildMailSender(ctx, h.Queries, h.Crypto)
	if err != nil {
		auditID := h.AuditLog.Log(ctx, "escalation.notify.failed", audit.LevelError, audit.Failure("SMTP no configurado"), scopeMeta)
		writeData(w, http.StatusBadGateway, map[string]any{"sent": false, "reason": "smtp_not_configured", "auditLogId": auditID})
		return
	}
	subject, body := h.buildNotifyMail(res, firstDTO, req, window)
	if err := sender.SendMany(to, cc, subject, body); err != nil {
		auditID := h.AuditLog.Log(ctx, "escalation.notify.failed", audit.LevelError, audit.Failure(err.Error()), scopeMeta)
		writeData(w, http.StatusBadGateway, map[string]any{"sent": false, "reason": "smtp_error", "error": err.Error(), "auditLogId": auditID})
		return
	}
	for _, rec := range recipients {
		if email, _ := rec["email"].(string); slices.Contains(sender.Rejected(), email) {
			rec["skipped"] = "el servidor de correo rechazó la dirección"
		}
	}
	scopeMeta["recipientsCount"] = len(to) + len(cc) - len(sender.Rejected())
	scopeMeta["teamId"] = firstDTO.Team.ID.String()
	auditID := h.AuditLog.Log(ctx, "escalation.notify.sent", audit.LevelInfo, audit.Success(), scopeMeta)
	resp := map[string]any{"sent": true, "team": firstDTO.Team, "recipients": recipients, "auditLogId": auditID}
	if window != nil {
		resp["maintenanceWindowId"] = window.ID // informativa: se envió igual, con la nota en el cuerpo
	}
	writeData(w, http.StatusOK, resp)
}

// activeWindow: la ventana que aplica ahora. Desde 000042 cuentan también
// las del cliente, del área de la política (o del activo) y de los equipos
// de los llamados (spec/16 §4.6).
func (h *EscalationHandler) activeWindow(ctx context.Context, s scope, res *resolutionDTO) (*escalation.Window, error) {
	params := db.ListWindowsForScopeParams{
		ServiceID: optionalUUID(s.ServiceID), AssetID: optionalUUID(s.AssetID), UnitIds: append([]uuid.UUID{}, res.unitPath...), TeamIds: []uuid.UUID{},
	}
	if res.PolicyID != nil {
		if p, err := h.Queries.GetPolicy(ctx, *res.PolicyID); err == nil {
			params.PolicyAreaID = pgUUIDOf(p.AreaID)
		}
	}
	for _, st := range res.steps {
		if st.TeamID != uuid.Nil {
			params.TeamIds = append(params.TeamIds, st.TeamID)
		}
	}
	rows, err := h.Queries.ListWindowsForScope(ctx, params)
	if err != nil {
		return nil, err
	}
	windows := make([]escalation.Window, 0, len(rows))
	for _, w := range rows {
		windows = append(windows, escalation.Window{ID: w.ID, Title: w.Title, StartsAt: w.StartsAt.Time, EndsAt: w.EndsAt.Time, Suppress: w.SuppressNotifications, Priority: w.Priority})
	}
	return escalation.ActiveWindow(windows, h.now()), nil
}

func (h *EscalationHandler) buildNotifyMail(res *resolutionDTO, step resolvedStepDTO, req notifyRequest, window *escalation.Window) (string, string) {
	severity := strings.ToUpper(strings.TrimSpace(req.Severity))
	subject := "Aviso de incidente - Bitácora Ops"
	if severity != "" {
		subject = "[" + severity + "] " + subject
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Equipo: %s\r\n", step.Team.Name)
	if step.Team.Organization != nil {
		fmt.Fprintf(&b, "Empresa: %s\r\n", step.Team.Organization.Name)
	}
	if res.ResolvedUnit != nil {
		fmt.Fprintf(&b, "Zona: %s (%s)\r\n", res.ResolvedUnit.Name, res.ResolvedUnit.Code)
	}
	if severity != "" {
		fmt.Fprintf(&b, "Severidad: %s\r\n", severity)
	}
	fmt.Fprintf(&b, "Fecha: %s\r\n\r\n%s\r\n", h.now().Format("02-01-2006 15:04 MST"), req.Message)
	if window != nil {
		fmt.Fprintf(&b, "\r\nNota: hay una ventana de mantenimiento activa (%s) para este caso.\r\n", window.Title)
	}
	b.WriteString("\r\n--\r\nEnviado por Bitácora Ops.\r\n")
	return subject, b.String()
}
