package handler

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ===== Servicios (módulo SOC) =====

type serviceDTO struct {
	ID               uuid.UUID `json:"id"`
	OrganizationID   uuid.UUID `json:"organizationId"`
	OrganizationName string    `json:"organizationName,omitempty"`
	Name             string    `json:"name"`
	Code             string    `json:"code"`
	Active           bool      `json:"active"`
}

func (h *EscalationHandler) ListServices(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	org, err := queryUUID(q.Get("organizationId"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-parameter", "organizationId inválido")
		return
	}
	acc, ok := mustLoadAreaAccess(w, r, h.Queries)
	if !ok {
		return
	}
	// Solo los clientes de sus departamentos (spec/16 §3.7.1).
	rows, err := h.Queries.ListServices(r.Context(), db.ListServicesParams{OrganizationID: org, Active: queryBool(q.Get("active")), DepartmentIds: acc.departmentIDs()})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron listar los servicios")
		return
	}
	dtos := make([]serviceDTO, 0, len(rows))
	for _, s := range rows {
		// Los de un cliente desactivado en Organizaciones no se ofrecen en
		// ninguna parte (se vuelven a ver al reactivarlo).
		if !s.OrganizationActive {
			continue
		}
		dtos = append(dtos, serviceDTO{ID: s.ID, OrganizationID: s.OrganizationID, OrganizationName: s.OrganizationName, Name: s.Name, Code: s.Code, Active: s.Active})
	}
	writeData(w, http.StatusOK, dtos)
}

type createServiceRequest struct {
	OrganizationID uuid.UUID `json:"organizationId"`
	Name           string    `json:"name"`
	Code           string    `json:"code"`
}

func (h *EscalationHandler) CreateService(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req createServiceRequest
	if err := decodeJSON(w, r, &req); err != nil || strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Code) == "" || req.OrganizationID == uuid.Nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "organizationId, name y code son obligatorios")
		return
	}
	s, err := h.Queries.CreateService(ctx, db.CreateServiceParams{OrganizationID: req.OrganizationID, Name: strings.TrimSpace(req.Name), Code: strings.TrimSpace(req.Code)})
	if isForeignKeyViolation(err) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "organizationId inexistente")
		return
	}
	if isUniqueViolation(err) {
		problemdetails.Write(w, r, http.StatusConflict, "duplicate-code", "ya existe un servicio con ese código o nombre en esa organización")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo crear el servicio")
		return
	}
	h.AuditLog.Log(ctx, "service.create", audit.LevelInfo, audit.Success(), map[string]any{"serviceId": s.ID.String(), "code": s.Code})
	writeData(w, http.StatusCreated, serviceDTO{ID: s.ID, OrganizationID: s.OrganizationID, Name: s.Name, Code: s.Code, Active: s.Active})
}

// PatchService es PATCH /api/services/{id} {name?, code?, active?}: corregir
// el nombre o el código, o desactivarlo (deja de ofrecerse; lo hecho queda).
func (h *EscalationHandler) PatchService(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-id", "id inválido")
		return
	}
	var req struct {
		Name   *string `json:"name"`
		Code   *string `json:"code"`
		Active *bool   `json:"active"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	p := db.UpdateServiceParams{ID: id}
	for _, f := range []struct {
		in  *string
		out *pgtype.Text
	}{{req.Name, &p.Name}, {req.Code, &p.Code}} {
		if f.in == nil {
			continue
		}
		v := strings.TrimSpace(*f.in)
		if v == "" {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el nombre y el código no pueden quedar vacíos")
			return
		}
		*f.out = pgtype.Text{String: v, Valid: true}
	}
	if req.Active != nil {
		p.Active = pgtype.Bool{Bool: *req.Active, Valid: true}
	}
	s, err := h.Queries.UpdateService(ctx, p)
	if errors.Is(err, pgx.ErrNoRows) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "servicio no encontrado")
		return
	}
	if isUniqueViolation(err) {
		problemdetails.Write(w, r, http.StatusConflict, "duplicate-code", "ya existe un servicio con ese código o nombre en esa organización")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar el servicio")
		return
	}
	h.AuditLog.Log(ctx, "service.update", audit.LevelInfo, audit.Success(), map[string]any{"serviceId": s.ID.String(), "code": s.Code, "active": s.Active})
	writeData(w, http.StatusOK, serviceDTO{ID: s.ID, OrganizationID: s.OrganizationID, Name: s.Name, Code: s.Code, Active: s.Active})
}

// DeleteService es DELETE /api/services/{id}: para corregir uno creado por
// error. Si ya tiene entradas, tickets, políticas u otros registros, se desactiva.
func (h *EscalationHandler) DeleteService(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-id", "id inválido")
		return
	}
	s, err := h.Queries.GetService(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "servicio no encontrado")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el servicio")
		return
	}
	n, err := h.Queries.DeleteUnusedService(ctx, id)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo borrar el servicio")
		return
	}
	if n == 0 {
		problemdetails.Write(w, r, http.StatusConflict, "service-in-use", "el servicio ya tiene registros (entradas, tickets, políticas…): desactívalo en vez de borrarlo")
		return
	}
	h.AuditLog.Log(ctx, "service.delete", audit.LevelWarn, audit.Success(), map[string]any{"serviceId": s.ID.String(), "code": s.Code, "name": s.Name})
	w.WriteHeader(http.StatusNoContent)
}

// ===== Políticas y pasos =====

type policyDTO struct {
	ID                uuid.UUID       `json:"id"`
	ServiceID         *uuid.UUID      `json:"serviceId,omitempty"`
	AssetID           *uuid.UUID      `json:"assetId,omitempty"`
	TerritorialUnitID *uuid.UUID      `json:"territorialUnitId,omitempty"`
	Active            bool            `json:"active"`
	Steps             []policyStepDTO `json:"steps"`
	Reminder          *string         `json:"reminder,omitempty"`
	// Area: el área dueña (9e); Editable: el usuario la puede cambiar
	// (jefatura de esa área o admin). Areas: las que la ven, la dueña primero
	// y las marcadas de su departamento (000081).
	Area     string   `json:"area"`
	Areas    []string `json:"areas"`
	Editable bool     `json:"editable"`
}

func (h *EscalationHandler) ListPolicies(w http.ResponseWriter, r *http.Request) {
	s, err := scopeFromQuery(r)
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-parameter", err.Error())
		return
	}
	all, err := h.Queries.ListPolicies(r.Context(), db.ListPoliciesParams{ServiceID: optionalUUID(s.ServiceID), AssetID: optionalUUID(s.AssetID), TerritorialUnitID: optionalUUID(s.TerritorialUnitID)})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron listar las políticas")
		return
	}
	acc, ok := mustLoadAreaAccess(w, r, h.Queries)
	if !ok {
		return
	}
	// Cada política la ven su área y las marcadas (9e, 000081); ?area= acota a una.
	areas, err := h.policyAreaCodes(r.Context(), acc, all)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer las áreas de las políticas")
		return
	}
	onlyArea := r.URL.Query().Get("area")
	rows := all[:0]
	for _, p := range all {
		codes := areas[p.ID]
		if acc.seesAny(codes) && (onlyArea == "" || slices.Contains(codes, onlyArea)) {
			rows = append(rows, p)
		}
	}
	dtos, err := h.policiesWithSteps(r.Context(), rows)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer los pasos")
		return
	}
	writeData(w, http.StatusOK, dtos)
}

func (h *EscalationHandler) CreatePolicy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		scope
		// Area: el área dueña (9e); sin ella, SOC.
		Area string `json:"area"`
		// Areas: las otras áreas de su departamento que la ven (000081); sin
		// ellas, las de siempre (una de SOC o de NOC, las dos).
		Areas *[]string `json:"areas"`
	}
	if err := decodeJSON(w, r, &body); err != nil || body.count() != 1 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-scope", "indica exactamente uno: serviceId, assetId o territorialUnitId")
		return
	}
	req := body.scope
	if !h.checkModule(w, r, req) {
		return
	}
	acc, ok := mustLoadAreaAccess(w, r, h.Queries)
	if !ok {
		return
	}
	if body.Area == "" {
		body.Area = "soc"
	}
	areaID, found := acc.idOf(body.Area)
	if !found {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "área inválida")
		return
	}
	if !requireEscalationEdit(w, r, acc, body.Area) {
		return
	}
	var marks []uuid.UUID
	if body.Areas != nil {
		var msg string
		if marks, msg = acc.policyMarks(areaID, *body.Areas); msg != "" {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", msg)
			return
		}
	}
	p, err := h.Queries.CreatePolicy(ctx, db.CreatePolicyParams{ServiceID: optionalUUID(req.ServiceID), AssetID: optionalUUID(req.AssetID), TerritorialUnitID: optionalUUID(req.TerritorialUnitID), AreaID: areaID})
	if isUniqueViolation(err) {
		problemdetails.Write(w, r, http.StatusConflict, "policy-exists", "ya existe una política para ese servicio/activo/unidad")
		return
	}
	if isForeignKeyViolation(err) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "el servicio, activo o unidad indicado no existe")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo crear la política")
		return
	}
	if marks != nil {
		if err := h.Queries.SetPolicyAreas(ctx, db.SetPolicyAreasParams{PolicyID: p.ID, AreaIds: marks}); err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron guardar las áreas de la política")
			return
		}
	}
	h.AuditLog.Log(ctx, "escalation.policy.create", audit.LevelInfo, audit.Success(), map[string]any{"policyId": p.ID.String()})
	dtos, _ := h.policiesWithSteps(ctx, []db.EscalationPolicy{p})
	writeData(w, http.StatusCreated, dtos[0])
}

func (h *EscalationHandler) DeletePolicy(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "id inválido")
		return
	}
	if !h.managePolicy(w, r, id) {
		return
	}
	n, err := h.Queries.DeletePolicy(r.Context(), id)
	if isForeignKeyViolation(err) {
		problemdetails.Write(w, r, http.StatusConflict, "policy-in-use", "la política tiene intentos registrados; desactívala en vez de borrarla")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo borrar la política")
		return
	}
	if n == 0 {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "política no encontrada")
		return
	}
	h.AuditLog.Log(r.Context(), "escalation.policy.delete", audit.LevelWarn, audit.Success(), map[string]any{"policyId": id.String()})
	writeNoContent(w)
}

// ===== Ventanas de mantenimiento =====

type windowDTO struct {
	ID                    uuid.UUID  `json:"id"`
	ServiceID             *uuid.UUID `json:"serviceId,omitempty"`
	AssetID               *uuid.UUID `json:"assetId,omitempty"`
	TerritorialUnitID     *uuid.UUID `json:"territorialUnitId,omitempty"`
	OrganizationID        *uuid.UUID `json:"organizationId,omitempty"`
	AreaID                *uuid.UUID `json:"areaId,omitempty"`
	TeamID                *uuid.UUID `json:"teamId,omitempty"`
	AgendaTaskID          *uuid.UUID `json:"agendaTaskId,omitempty"`
	ClosedAt              *time.Time `json:"closedAt,omitempty"`
	Title                 string     `json:"title"`
	Notes                 *string    `json:"notes,omitempty"`
	StartsAt              time.Time  `json:"startsAt"`
	EndsAt                time.Time  `json:"endsAt"`
	SuppressNotifications bool       `json:"suppressNotifications"`
	Active                bool       `json:"active"`
	// Ventanas que se repiten (9.7): la serie y, si cae en feriado, cuál.
	SeriesID    *uuid.UUID `json:"seriesId,omitempty"`
	HolidayName *string    `json:"holidayName,omitempty"`
}

func toWindowDTO(m db.MaintenanceWindow) windowDTO {
	return windowDTO{ID: m.ID, ServiceID: uuidPtr(m.ServiceID), AssetID: uuidPtr(m.AssetID), TerritorialUnitID: uuidPtr(m.TerritorialUnitID),
		OrganizationID: uuidPtr(m.OrganizationID), AreaID: uuidPtr(m.AreaID), TeamID: uuidPtr(m.TeamID), AgendaTaskID: uuidPtr(m.AgendaTaskID), ClosedAt: timestamptzPtr(m.ClosedAt),
		Title: m.Title, Notes: textPtr(m.Notes), StartsAt: m.StartsAt.Time, EndsAt: m.EndsAt.Time, SuppressNotifications: m.SuppressNotifications, Active: m.Active,
		SeriesID: uuidPtr(m.SeriesID), HolidayName: textPtr(m.HolidayName)}
}

func (h *EscalationHandler) ListWindows(w http.ResponseWriter, r *http.Request) {
	s, err := scopeFromQuery(r)
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-parameter", err.Error())
		return
	}
	rows, err := h.Queries.ListMaintenanceWindows(r.Context(), db.ListMaintenanceWindowsParams{
		ServiceID: optionalUUID(s.ServiceID), AssetID: optionalUUID(s.AssetID), TerritorialUnitID: optionalUUID(s.TerritorialUnitID),
		OrganizationID: queryUUIDOrNull(r.URL.Query().Get("organizationId")), AreaID: queryUUIDOrNull(r.URL.Query().Get("areaId")),
		TeamID:      queryUUIDOrNull(r.URL.Query().Get("teamId")),
		OnlyCurrent: pgtype.Bool{Bool: r.URL.Query().Get("active") == "true", Valid: true},
	})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron listar las ventanas")
		return
	}
	dtos := make([]windowDTO, 0, len(rows))
	for _, m := range rows {
		dtos = append(dtos, toWindowDTO(m))
	}
	writeData(w, http.StatusOK, dtos)
}

type createWindowRequest struct {
	scope
	// Desde 000042: un cliente, un área o un equipo de la app (spec/16 §4.6).
	OrganizationID        *uuid.UUID `json:"organizationId"`
	AreaID                *uuid.UUID `json:"areaId"`
	TeamID                *uuid.UUID `json:"teamId"`
	Title                 string     `json:"title"`
	Notes                 *string    `json:"notes"`
	StartsAt              time.Time  `json:"startsAt"`
	EndsAt                time.Time  `json:"endsAt"`
	SuppressNotifications bool       `json:"suppressNotifications"`
	Priority              *int32     `json:"priority"`
}

func (h *EscalationHandler) CreateWindow(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req createWindowRequest
	if err := decodeJSON(w, r, &req); err != nil || strings.TrimSpace(req.Title) == "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "indica a qué aplica, title, startsAt y endsAt (RFC3339)")
		return
	}
	targets := req.scope.count()
	for _, p := range []*uuid.UUID{req.OrganizationID, req.AreaID, req.TeamID} {
		if p != nil {
			targets++
		}
	}
	if targets != 1 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "la ventana aplica a exactamente uno: servicio, activo, zona, cliente, área o equipo")
		return
	}
	if !req.EndsAt.After(req.StartsAt) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-dates", "endsAt debe ser posterior a startsAt")
		return
	}
	priority := int32(100)
	if req.Priority != nil {
		priority = *req.Priority
	}
	actor, _ := middleware.UserFromContext(ctx)
	m, err := h.Queries.CreateMaintenanceWindow(ctx, db.CreateMaintenanceWindowParams{
		ServiceID: optionalUUID(req.ServiceID), AssetID: optionalUUID(req.AssetID), TerritorialUnitID: optionalUUID(req.TerritorialUnitID),
		OrganizationID: optionalUUID(req.OrganizationID), AreaID: optionalUUID(req.AreaID), TeamID: optionalUUID(req.TeamID),
		Title: strings.TrimSpace(req.Title), Notes: nonEmptyText(req.Notes), StartsAt: pgtype.Timestamptz{Time: req.StartsAt, Valid: true},
		EndsAt: pgtype.Timestamptz{Time: req.EndsAt, Valid: true}, SuppressNotifications: req.SuppressNotifications, Priority: priority, CreatedBy: actor.ID,
	})
	if isForeignKeyViolation(err) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "el servicio, activo o unidad indicado no existe")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo crear la ventana")
		return
	}
	h.AuditLog.Log(ctx, "maintenance_window.create", audit.LevelInfo, audit.Success(), map[string]any{"windowId": m.ID.String(), "suppress": m.SuppressNotifications})
	if req.OrganizationID != nil && h.ClientNotice != nil {
		h.ClientNotice(ctx, *req.OrganizationID, m.Title, req.StartsAt, actor.ID)
	}
	writeData(w, http.StatusCreated, toWindowDTO(m))
}

func (h *EscalationHandler) DeleteWindow(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "id inválido")
		return
	}
	n, err := h.Queries.DeactivateMaintenanceWindow(r.Context(), id)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo cerrar la ventana")
		return
	}
	if n == 0 {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "ventana no encontrada o ya cerrada")
		return
	}
	h.AuditLog.Log(r.Context(), "maintenance_window.delete", audit.LevelInfo, audit.Success(), map[string]any{"windowId": id.String()})
	writeNoContent(w)
}

// CloseWindow cierra una ventana en curso antes de tiempo: termina ahora y
// queda quién la cerró (spec/16 §4.6). Cualquiera puede.
func (h *EscalationHandler) CloseWindow(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "id inválido")
		return
	}
	ctx := r.Context()
	actor, _ := middleware.UserFromContext(ctx)
	m, err := h.Queries.CloseMaintenanceWindow(ctx, db.CloseMaintenanceWindowParams{ID: id, ClosedBy: pgUUIDOf(actor.ID)})
	if err != nil {
		problemdetails.Write(w, r, http.StatusConflict, "not-running", "la ventana no está en curso")
		return
	}
	h.AuditLog.Log(ctx, "maintenance_window.close", audit.LevelInfo, audit.Success(), map[string]any{"windowId": id.String(), "title": m.Title})
	writeData(w, http.StatusOK, toWindowDTO(m))
}

// windowOverviewDTO: una ventana con el nombre de a qué aplica (pantalla de
// ventanas y calendario de la Agenda).
type windowOverviewDTO struct {
	ID           uuid.UUID  `json:"id"`
	Title        string     `json:"title"`
	StartsAt     time.Time  `json:"startsAt"`
	EndsAt       time.Time  `json:"endsAt"`
	Suppress     bool       `json:"suppressNotifications"`
	TargetName   string     `json:"targetName"`
	AgendaTaskID *uuid.UUID `json:"agendaTaskId,omitempty"`
	AreaID       *uuid.UUID `json:"areaId,omitempty"`
}

// Overview: las ventanas activas que tocan [from, to] (RFC3339; por defecto
// desde ayer hasta 60 días adelante).
func (h *EscalationHandler) Overview(w http.ResponseWriter, r *http.Request) {
	from, to := time.Now().Add(-24*time.Hour), time.Now().AddDate(0, 0, 60)
	if v, err := time.Parse(time.RFC3339, r.URL.Query().Get("from")); err == nil {
		from = v
	}
	if v, err := time.Parse(time.RFC3339, r.URL.Query().Get("to")); err == nil {
		to = v
	}
	rows, err := h.Queries.ListWindowsBetween(r.Context(), db.ListWindowsBetweenParams{FromAt: pgTime(from), ToAt: pgTime(to)})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron listar las ventanas")
		return
	}
	out := make([]windowOverviewDTO, 0, len(rows))
	for _, m := range rows {
		d := windowOverviewDTO{ID: m.ID, Title: m.Title, StartsAt: m.StartsAt.Time, EndsAt: m.EndsAt.Time, Suppress: m.SuppressNotifications,
			TargetName: m.TargetName, AgendaTaskID: uuidPtr(m.AgendaTaskID)}
		if m.AreaID != uuid.Nil {
			a := m.AreaID
			d.AreaID = &a
		}
		out = append(out, d)
	}
	writeData(w, http.StatusOK, out)
}
