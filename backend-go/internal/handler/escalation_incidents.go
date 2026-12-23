package handler

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/modules"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Rediseño de escalamiento (#17, canvas v26 aprobado 2026-10-05): cada
// escalamiento pertenece a un incidente — un evento ("Virus en RRHH 15:02" no
// es lo mismo que "Phishing 16:31") enlazado a un ticket GLPI o a un ticket
// interno —, con su propio avance e historial forense con comentarios. Los
// pools (TI-Nexo, Redes-Nexo…) se configuran aparte y se agregan a un nivel
// como un solo integrante. El Recordatorio del cliente va en la política.

type incidentDTO struct {
	ID                uuid.UUID  `json:"id"`
	ServiceID         *uuid.UUID `json:"serviceId,omitempty"`
	AssetID           *uuid.UUID `json:"assetId,omitempty"`
	TerritorialUnitID *uuid.UUID `json:"territorialUnitId,omitempty"`
	Title             string     `json:"title"`
	GlpiTicket        *string    `json:"glpiTicket,omitempty"`
	TicketID          *uuid.UUID `json:"ticketId,omitempty"`
	TicketNumber      *string    `json:"ticketNumber,omitempty"`
	// EntryID: la entrada de bitácora donde queda la evidencia del incidente.
	EntryID  *uuid.UUID `json:"entryId,omitempty"`
	OpenedBy string     `json:"openedBy"`
	OpenedAt time.Time  `json:"openedAt"`
	ClosedAt *time.Time `json:"closedAt,omitempty"`
}

func toIncidentDTO(r db.ListEscalationIncidentsRow) incidentDTO {
	dto := incidentDTO{
		ID: r.ID, ServiceID: uuidPtr(r.ServiceID), AssetID: uuidPtr(r.AssetID), TerritorialUnitID: uuidPtr(r.TerritorialUnitID),
		Title: r.Title, GlpiTicket: textPtr(r.GlpiTicket), TicketID: uuidPtr(r.TicketID), TicketNumber: textPtr(r.TicketNumber),
		EntryID: uuidPtr(r.EntryID), OpenedBy: r.OpenedByUsername, OpenedAt: r.OpenedAt.Time,
	}
	if r.ClosedAt.Valid {
		dto.ClosedAt = &r.ClosedAt.Time
	}
	return dto
}

func scopeParams(s scope) (pgtype.UUID, pgtype.UUID, pgtype.UUID) {
	return optionalUUID(s.ServiceID), optionalUUID(s.AssetID), optionalUUID(s.TerritorialUnitID)
}

// ListIncidents es GET /api/escalation/incidents?serviceId=|assetId=|territorialUnitId=.
func (h *EscalationHandler) ListIncidents(w http.ResponseWriter, r *http.Request) {
	s, err := scopeFromQuery(r)
	if err != nil || s.count() != 1 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-scope", "indica exactamente uno: serviceId, assetId o territorialUnitId")
		return
	}
	if !h.checkModule(w, r, s) {
		return
	}
	acc, ok := mustLoadAreaAccess(w, r, h.Queries)
	if !ok {
		return
	}
	svc, asset, unit := scopeParams(s)
	rows, err := h.Queries.ListEscalationIncidents(r.Context(), db.ListEscalationIncidentsParams{ServiceID: svc, AssetID: asset, TerritorialUnitID: unit, VisibleAreas: acc.deptAreas()})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer los incidentes")
		return
	}
	out := make([]incidentDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, toIncidentDTO(row))
	}
	writeData(w, http.StatusOK, out)
}

type createIncidentRequest struct {
	scope
	Title      string     `json:"title"`
	GlpiTicket *string    `json:"glpiTicket"`
	TicketID   *uuid.UUID `json:"ticketId"`
}

// CreateIncident es POST /api/escalation/incidents.
func (h *EscalationHandler) CreateIncident(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req createIncidentRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	if req.scope.count() != 1 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-scope", "indica exactamente uno: serviceId, assetId o territorialUnitId")
		return
	}
	title := strings.TrimSpace(req.Title)
	glpi := strings.TrimPrefix(strings.TrimSpace(deref(req.GlpiTicket)), "#")
	if title == "" || len([]rune(title)) > 160 || len(glpi) > 40 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "indica qué pasó (hasta 160 caracteres); el número GLPI va sin espacios")
		return
	}
	if glpi != "" && req.TicketID != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "enlaza un ticket GLPI o un ticket interno, no los dos")
		return
	}
	if !h.checkModule(w, r, req.scope) {
		return
	}
	acc, ok := mustLoadAreaAccess(w, r, h.Queries)
	if !ok {
		return
	}
	user, _ := middleware.UserFromContext(ctx)
	svc, asset, unit := scopeParams(req.scope)
	area := h.incidentArea(ctx, acc, req.scope)
	// Incidente y su entrada de bitácora (HU-1t punto 2) van juntos o no van.
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo abrir el incidente")
		return
	}
	defer tx.Rollback(ctx)
	q := h.Queries.WithTx(tx)
	inc, err := q.CreateEscalationIncident(ctx, db.CreateEscalationIncidentParams{
		ServiceID: svc, AssetID: asset, TerritorialUnitID: unit, Title: title,
		GlpiTicket: pgtype.Text{String: glpi, Valid: glpi != ""}, TicketID: optionalUUID(req.TicketID), OpenedBy: user.ID, AreaID: area,
	})
	if isForeignKeyViolation(err) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "el servicio, activo, unidad o ticket indicado no existe")
		return
	}
	if err == nil {
		err = h.openIncidentEntry(ctx, q, inc, req.scope, user.ID, glpi)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo abrir el incidente")
		return
	}
	row, err := h.Queries.GetEscalationIncident(ctx, inc.ID)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el incidente")
		return
	}
	h.AuditLog.Log(ctx, "escalation.incident.opened", audit.LevelInfo, audit.Success(), map[string]any{
		"incidentId": inc.ID.String(), "title": title, "glpiTicket": glpi, "ticketId": uuidString(req.TicketID),
	})
	writeData(w, http.StatusCreated, toIncidentDTO(db.ListEscalationIncidentsRow(row)))
}

// incidentArea: el área dueña de un incidente nuevo (000081), que lo ve con
// su departamento: la de la política que resuelve el caso; sin política, SOC
// (servicio) o NOC (activo o zona), salvo que quien lo abre no esté en esa
// área: entonces una de las suyas.
func (h *EscalationHandler) incidentArea(ctx context.Context, acc areaAccess, s scope) uuid.UUID {
	if res, err := h.resolve(ctx, s); err == nil && res.PolicyID != nil {
		if p, err := h.Queries.GetPolicy(ctx, *res.PolicyID); err == nil {
			return p.AreaID
		}
	}
	def := uuid.MustParse(areaSOCID)
	if s.module() == modules.NOC {
		def = uuid.MustParse(areaNOCID)
	}
	own := acc.ownAreas()
	if len(own) > 0 && !slices.Contains(own, def) {
		slices.SortFunc(own, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
		return own[0]
	}
	return def
}

// visibleIncident: el incidente existe y es del departamento de quien mira
// (000081). Si no, ya respondió el 404.
func (h *EscalationHandler) visibleIncident(w http.ResponseWriter, r *http.Request) (db.GetEscalationIncidentRow, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "incidente no encontrado")
		return db.GetEscalationIncidentRow{}, false
	}
	row, err := h.Queries.GetEscalationIncident(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "incidente no encontrado")
		return row, false
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el incidente")
		return row, false
	}
	acc, ok := mustLoadAreaAccess(w, r, h.Queries)
	if !ok {
		return row, false
	}
	if !acc.seesArea(row.AreaID) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "incidente no encontrado")
		return row, false
	}
	return row, true
}

func uuidString(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

type patchIncidentRequest struct {
	Closed *bool `json:"closed"`
}

// PatchIncident es PATCH /api/escalation/incidents/{id}: cerrar o reabrir.
func (h *EscalationHandler) PatchIncident(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req patchIncidentRequest
	if err := decodeJSON(w, r, &req); err != nil || req.Closed == nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "indica closed: true o false")
		return
	}
	inc, ok := h.visibleIncident(w, r)
	if !ok {
		return
	}
	id := inc.ID
	user, _ := middleware.UserFromContext(ctx)
	var n int64
	var err error
	if *req.Closed {
		n, err = h.Queries.CloseEscalationIncident(ctx, db.CloseEscalationIncidentParams{ID: id, ClosedBy: pgtype.UUID{Bytes: user.ID, Valid: true}})
	} else {
		n, err = h.Queries.ReopenEscalationIncident(ctx, id)
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo actualizar el incidente")
		return
	}
	row, getErr := h.Queries.GetEscalationIncident(ctx, id)
	if errors.Is(getErr, pgx.ErrNoRows) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "incidente no encontrado")
		return
	}
	if getErr != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el incidente")
		return
	}
	if n > 0 {
		event, text := "escalation.incident.reopened", "Incidente reabierto"
		if *req.Closed {
			event, text = "escalation.incident.closed", "Incidente cerrado"
		}
		h.logToEntry(ctx, row.EntryID, user.ID, text)
		h.AuditLog.Log(ctx, event, audit.LevelInfo, audit.Success(), map[string]any{"incidentId": id.String()})
	}
	writeData(w, http.StatusOK, toIncidentDTO(db.ListEscalationIncidentsRow(row)))
}

type incidentNoteDTO struct {
	ID        uuid.UUID `json:"id"`
	Note      string    `json:"note"`
	Username  string    `json:"username"`
	CreatedAt time.Time `json:"createdAt"`
}

// ListIncidentNotes es GET /api/escalation/incidents/{id}/notes.
func (h *EscalationHandler) ListIncidentNotes(w http.ResponseWriter, r *http.Request) {
	inc, ok := h.visibleIncident(w, r)
	if !ok {
		return
	}
	rows, err := h.Queries.ListEscalationIncidentNotes(r.Context(), inc.ID)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer los comentarios")
		return
	}
	out := make([]incidentNoteDTO, 0, len(rows))
	for _, n := range rows {
		out = append(out, incidentNoteDTO{ID: n.ID, Note: n.Note, Username: n.Username, CreatedAt: n.CreatedAt.Time})
	}
	writeData(w, http.StatusOK, out)
}

type addNoteRequest struct {
	Note string `json:"note"`
}

// AddIncidentNote es POST /api/escalation/incidents/{id}/notes: un
// comentario en el historial forense del incidente.
func (h *EscalationHandler) AddIncidentNote(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	inc, ok := h.visibleIncident(w, r)
	if !ok {
		return
	}
	id := inc.ID
	var req addNoteRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	note := strings.TrimSpace(req.Note)
	if note == "" || len([]rune(note)) > 4000 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el comentario no puede quedar vacío (máximo 4000 caracteres)")
		return
	}
	user, _ := middleware.UserFromContext(ctx)
	n, err := h.Queries.AddEscalationIncidentNote(ctx, db.AddEscalationIncidentNoteParams{IncidentID: id, UserID: user.ID, Note: note})
	if isForeignKeyViolation(err) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "incidente no encontrado")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar el comentario")
		return
	}
	h.logToEntry(ctx, inc.EntryID, user.ID, "Comentario: "+note)
	h.AuditLog.Log(ctx, "escalation.incident.note", audit.LevelInfo, audit.Success(), map[string]any{"incidentId": id.String(), "noteId": n.ID.String()})
	writeData(w, http.StatusCreated, incidentNoteDTO{ID: n.ID, Note: n.Note, Username: user.Username, CreatedAt: n.CreatedAt.Time})
}

type patchPolicyRequest struct {
	Reminder *string `json:"reminder"`
	// Area: cambia el área dueña (9e). La jefatura solo la pasa entre sus áreas.
	Area *string `json:"area"`
	// Areas: las otras áreas de su departamento que la ven (000081).
	Areas *[]string `json:"areas"`
}

// PatchPolicy es PATCH /api/escalation/policies/{id}: el Recordatorio del
// cliente que se muestra bajo el flujo de llamados.
func (h *EscalationHandler) PatchPolicy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "política no encontrada")
		return
	}
	var req patchPolicyRequest
	if err := decodeJSON(w, r, &req); err != nil || (req.Reminder == nil && req.Area == nil && req.Areas == nil) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "indica reminder (vacío lo quita), area o areas")
		return
	}
	if !h.managePolicy(w, r, id) {
		return
	}
	if req.Area != nil || req.Areas != nil {
		if !h.setPolicyAreas(w, r, id, req) {
			return
		}
		if req.Reminder == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	reminder := strings.TrimSpace(*req.Reminder)
	if len([]rune(reminder)) > 500 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el recordatorio admite hasta 500 caracteres")
		return
	}
	p, err := h.Queries.UpdatePolicyReminder(ctx, db.UpdatePolicyReminderParams{Reminder: pgtype.Text{String: reminder, Valid: reminder != ""}, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "política no encontrada")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar el recordatorio")
		return
	}
	h.AuditLog.Log(ctx, "escalation.policy.updated", audit.LevelInfo, audit.Success(), map[string]any{"policyId": p.ID.String(), "reminder": reminder != ""})
	w.WriteHeader(http.StatusNoContent)
}

// setPolicyAreas cambia el área dueña y las áreas marcadas (9e, 000081). Al
// pasarla a otra área sin indicar las marcadas, quedan las que siguen siendo
// de su departamento. Si devuelve false ya respondió.
func (h *EscalationHandler) setPolicyAreas(w http.ResponseWriter, r *http.Request, id uuid.UUID, req patchPolicyRequest) bool {
	ctx := r.Context()
	acc, ok := mustLoadAreaAccess(w, r, h.Queries)
	if !ok {
		return false
	}
	p, err := h.Queries.GetPolicy(ctx, id)
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "política no encontrada")
		return false
	}
	owner := p.AreaID
	if req.Area != nil {
		areaID, found := acc.idOf(*req.Area)
		if !found {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "área inválida")
			return false
		}
		if !requireEscalationEdit(w, r, acc, *req.Area) {
			return false
		}
		owner = areaID
	}
	var marks []uuid.UUID
	if req.Areas != nil {
		var msg string
		if marks, msg = acc.policyMarks(owner, *req.Areas); msg != "" {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", msg)
			return false
		}
	} else {
		current, err := h.policyAreaCodes(ctx, acc, []db.EscalationPolicy{p})
		if err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer las áreas de la política")
			return false
		}
		marks = []uuid.UUID{}
		for _, code := range current[id] {
			if ids, msg := acc.policyMarks(owner, []string{code}); msg == "" {
				marks = append(marks, ids...)
			}
		}
	}
	err = pgx.BeginFunc(ctx, h.DB, func(tx pgx.Tx) error {
		q := h.Queries.WithTx(tx)
		if _, err := q.SetPolicyArea(ctx, db.SetPolicyAreaParams{AreaID: owner, ID: id}); err != nil {
			return err
		}
		return q.SetPolicyAreas(ctx, db.SetPolicyAreasParams{PolicyID: id, AreaIds: marks})
	})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo cambiar el área")
		return false
	}
	codes := []string{}
	for _, m := range marks {
		codes = append(codes, acc.codeOf[m])
	}
	h.AuditLog.Log(ctx, "escalation.policy.area", audit.LevelInfo, audit.Success(), map[string]any{"policyId": id.String(), "area": acc.codeOf[owner], "areas": codes})
	return true
}
