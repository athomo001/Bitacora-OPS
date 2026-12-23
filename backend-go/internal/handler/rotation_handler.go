package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/directory"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/rotation"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// RotationHandler es el motor de rotación de guardia de la Fase 8
// (spec/01-arquitectura.md "Unificación de los dos sistemas de turnos",
// spec/04-contratos-api.md sección "Turnos", HU-4/HU-5): ciclos, el rol
// semanal (rotation_slots) y los reemplazos puntuales (rotation_overrides).
// Núcleo siempre activo (spec/01-arquitectura.md sección 5) — sin gate
// SOC/NOC, a diferencia de EscalationHandler.
type RotationHandler struct {
	Queries  *db.Queries
	AuditLog *audit.Logger
	Now      func() time.Time
}

func (h *RotationHandler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// ===== DTOs =====

type rotationCycleDTO struct {
	ID             uuid.UUID `json:"id"`
	TeamID         uuid.UUID `json:"teamId"`
	StartDayOfWeek int32     `json:"startDayOfWeek"`
	StartTimeUtc   string    `json:"startTimeUtc"`
	DurationDays   int32     `json:"durationDays"`
	Timezone       string    `json:"timezone"`
	Active         bool      `json:"active"`
}

func toRotationCycleDTO(c db.RotationCycle) rotationCycleDTO {
	return rotationCycleDTO{
		ID: c.ID, TeamID: c.TeamID, StartDayOfWeek: c.StartDayOfWeek,
		StartTimeUtc: timeOfDayToString(c.StartTimeUtc), DurationDays: c.DurationDays,
		Timezone: c.Timezone, Active: c.Active,
	}
}

type rotationSlotDTO struct {
	ID            uuid.UUID `json:"id"`
	CycleID       uuid.UUID `json:"cycleId"`
	TeamMemberID  uuid.UUID `json:"teamMemberId"`
	DisplayName   string    `json:"displayName"`
	WeekStartDate string    `json:"weekStartDate"`
	WeekEndDate   string    `json:"weekEndDate"`
	IsPaused      bool      `json:"isPaused"`
	PausedReason  *string   `json:"pausedReason,omitempty"`
}

func toRotationSlotDTO(s db.RotationSlot, displayName string) rotationSlotDTO {
	return rotationSlotDTO{
		ID: s.ID, CycleID: s.CycleID, TeamMemberID: s.TeamMemberID, DisplayName: displayName,
		WeekStartDate: dateToString(s.WeekStartDate), WeekEndDate: dateToString(s.WeekEndDate),
		IsPaused: s.IsPaused, PausedReason: textPtr(s.PausedReason),
	}
}

type rotationOverrideDTO struct {
	ID                      uuid.UUID  `json:"id"`
	CycleID                 uuid.UUID  `json:"cycleId"`
	OriginalTeamMemberID    *uuid.UUID `json:"originalTeamMemberId,omitempty"`
	ReplacementTeamMemberID uuid.UUID  `json:"replacementTeamMemberId"`
	StartDate               time.Time  `json:"startDate"`
	EndDate                 time.Time  `json:"endDate"`
	Reason                  string     `json:"reason"`
	CreatedBy               uuid.UUID  `json:"createdBy"`
}

func toRotationOverrideDTO(o db.RotationOverride) rotationOverrideDTO {
	return rotationOverrideDTO{
		ID: o.ID, CycleID: o.CycleID, OriginalTeamMemberID: uuidPtr(o.OriginalTeamMemberID),
		ReplacementTeamMemberID: o.ReplacementTeamMemberID,
		StartDate:               o.StartDate.Time, EndDate: o.EndDate.Time,
		Reason: o.Reason, CreatedBy: o.CreatedBy,
	}
}

type workShiftDTO struct {
	ID                       uuid.UUID  `json:"id"`
	RotationCycleID          *uuid.UUID `json:"rotationCycleId,omitempty"`
	Name                     string     `json:"name"`
	StartTime                string     `json:"startTime"`
	EndTime                  string     `json:"endTime"`
	Timezone                 string     `json:"timezone"`
	ShiftType                string     `json:"shiftType"`
	ChecklistTemplateStartID *uuid.UUID `json:"checklistTemplateStartId,omitempty"`
	ChecklistTemplateEndID   *uuid.UUID `json:"checklistTemplateEndId,omitempty"`
	EmailRecipients          []string   `json:"emailRecipients"`
	EmailIncludeChecklist    bool       `json:"emailIncludeChecklist"`
	EmailIncludeEntries      bool       `json:"emailIncludeEntries"`
	EmailSubjectTemplate     string     `json:"emailSubjectTemplate"`
	Active                   bool       `json:"active"`
	// Area: código del área dueña (000082); el turno se ve en su departamento.
	Area string `json:"area,omitempty"`
}

func toWorkShiftDTO(s db.WorkShift) workShiftDTO {
	return workShiftDTO{
		ID: s.ID, RotationCycleID: uuidPtr(s.RotationCycleID), Name: s.Name,
		StartTime: timeOfDayToString(s.StartTime), EndTime: timeOfDayToString(s.EndTime),
		Timezone: s.Timezone, ShiftType: s.ShiftType,
		ChecklistTemplateStartID: uuidPtr(s.ChecklistTemplateStartID),
		ChecklistTemplateEndID:   uuidPtr(s.ChecklistTemplateEndID),
		EmailRecipients:          s.EmailRecipients, Active: s.Active,
		EmailIncludeChecklist: s.EmailIncludeChecklist, EmailIncludeEntries: s.EmailIncludeEntries,
		EmailSubjectTemplate: s.EmailSubjectTemplate,
	}
}

// ===== Ciclos =====

func (h *RotationHandler) ListCycles(w http.ResponseWriter, r *http.Request) {
	teamID, err := queryUUID(r.URL.Query().Get("teamId"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-query", "teamId inválido")
		return
	}
	cycles, err := h.Queries.ListRotationCyclesByTeam(r.Context(), teamID)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron listar los ciclos de rotación")
		return
	}
	out := make([]rotationCycleDTO, 0, len(cycles))
	for _, c := range cycles {
		out = append(out, toRotationCycleDTO(c))
	}
	writeData(w, http.StatusOK, out)
}

type createRotationCycleRequest struct {
	TeamID         uuid.UUID `json:"teamId"`
	StartDayOfWeek int32     `json:"startDayOfWeek"`
	StartTimeUtc   string    `json:"startTimeUtc"`
	DurationDays   int32     `json:"durationDays"`
	Timezone       string    `json:"timezone"`
}

func (h *RotationHandler) CreateCycle(w http.ResponseWriter, r *http.Request) {
	var req createRotationCycleRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	if req.TeamID == uuid.Nil || req.StartDayOfWeek < 0 || req.StartDayOfWeek > 6 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "teamId y startDayOfWeek (0-6) son obligatorios")
		return
	}
	startTime, err := parseTimeOfDay(req.StartTimeUtc)
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "startTimeUtc debe tener formato HH:MM")
		return
	}
	durationDays := req.DurationDays
	if durationDays <= 0 {
		durationDays = 7
	}
	timezone := strings.TrimSpace(req.Timezone)
	if timezone == "" {
		timezone = "America/Santiago"
	}
	cycle, err := h.Queries.CreateRotationCycle(r.Context(), db.CreateRotationCycleParams{
		TeamID: req.TeamID, StartDayOfWeek: req.StartDayOfWeek, StartTimeUtc: startTime,
		DurationDays: durationDays, Timezone: timezone,
	})
	if err != nil {
		if isForeignKeyViolation(err) {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el equipo indicado no existe")
			return
		}
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo crear el ciclo de rotación")
		return
	}
	h.AuditLog.Log(r.Context(), "rotation.cycle.created", audit.LevelInfo, audit.Success(), map[string]any{"cycleId": cycle.ID.String(), "teamId": cycle.TeamID.String()})
	writeData(w, http.StatusCreated, toRotationCycleDTO(cycle))
}

// ===== Slots (rol semanal) — GET/POST/PATCH agregados en la Fase 8, no
// estaban en el contrato original (spec/04-contratos-api.md): sin ellos no
// hay forma de armar ni pausar el rol de guardia, ver plan de la fase =====

func (h *RotationHandler) ListSlots(w http.ResponseWriter, r *http.Request) {
	cycleID, err := uuid.Parse(r.URL.Query().Get("cycleId"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-query", "cycleId inválido")
		return
	}
	rows, err := h.Queries.ListRotationSlotsByCycle(r.Context(), cycleID)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo listar el rol de guardia")
		return
	}
	out := make([]rotationSlotDTO, 0, len(rows))
	for _, s := range rows {
		out = append(out, rotationSlotDTO{
			ID: s.ID, CycleID: s.CycleID, TeamMemberID: s.TeamMemberID, DisplayName: s.DisplayName,
			WeekStartDate: dateToString(s.WeekStartDate), WeekEndDate: dateToString(s.WeekEndDate),
			IsPaused: s.IsPaused, PausedReason: textPtr(s.PausedReason),
		})
	}
	writeData(w, http.StatusOK, out)
}

type createRotationSlotRequest struct {
	CycleID       uuid.UUID `json:"cycleId"`
	TeamMemberID  uuid.UUID `json:"teamMemberId"`
	WeekStartDate string    `json:"weekStartDate"`
	WeekEndDate   string    `json:"weekEndDate"`
}

func (h *RotationHandler) CreateSlot(w http.ResponseWriter, r *http.Request) {
	var req createRotationSlotRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	start, errStart := parseDate(req.WeekStartDate)
	end, errEnd := parseDate(req.WeekEndDate)
	if req.CycleID == uuid.Nil || req.TeamMemberID == uuid.Nil || errStart != nil || errEnd != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cycleId, teamMemberId, weekStartDate y weekEndDate (YYYY-MM-DD) son obligatorios")
		return
	}
	if !end.Time.After(start.Time) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "weekEndDate debe ser posterior a weekStartDate")
		return
	}
	slot, err := h.Queries.CreateRotationSlot(r.Context(), db.CreateRotationSlotParams{
		CycleID: req.CycleID, TeamMemberID: req.TeamMemberID, WeekStartDate: start, WeekEndDate: end,
	})
	if err != nil {
		if isForeignKeyViolation(err) {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el ciclo o el miembro de equipo indicado no existe")
			return
		}
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo crear el slot de rotación")
		return
	}
	h.AuditLog.Log(r.Context(), "rotation.slot.created", audit.LevelInfo, audit.Success(), map[string]any{"slotId": slot.ID.String(), "cycleId": slot.CycleID.String()})
	member, err := h.Queries.GetTeamMemberDisplay(r.Context(), slot.TeamMemberID)
	displayName := ""
	if err == nil {
		displayName = member.DisplayName
	}
	writeData(w, http.StatusCreated, toRotationSlotDTO(slot, displayName))
}

type patchRotationSlotRequest struct {
	IsPaused     bool    `json:"isPaused"`
	PausedReason *string `json:"pausedReason,omitempty"`
}

func (h *RotationHandler) PatchSlot(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-path", "id inválido")
		return
	}
	var req patchRotationSlotRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	if req.IsPaused && (req.PausedReason == nil || strings.TrimSpace(*req.PausedReason) == "") {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "pausedReason es obligatorio al pausar (HU-5)")
		return
	}
	slot, err := h.Queries.PatchRotationSlotPause(r.Context(), db.PatchRotationSlotPauseParams{
		ID: id, IsPaused: req.IsPaused, PausedReason: nonEmptyText(req.PausedReason),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			problemdetails.Write(w, r, http.StatusNotFound, "not-found", "slot de rotación no encontrado")
			return
		}
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo actualizar el slot")
		return
	}
	h.AuditLog.Log(r.Context(), "rotation.slot.paused", audit.LevelInfo, audit.Success(), map[string]any{"slotId": slot.ID.String(), "isPaused": slot.IsPaused})
	member, err := h.Queries.GetTeamMemberDisplay(r.Context(), slot.TeamMemberID)
	displayName := ""
	if err == nil {
		displayName = member.DisplayName
	}
	writeData(w, http.StatusOK, toRotationSlotDTO(slot, displayName))
}

// ===== Overrides =====

type createRotationOverrideRequest struct {
	CycleID                 uuid.UUID  `json:"cycleId"`
	OriginalTeamMemberID    *uuid.UUID `json:"originalTeamMemberId,omitempty"`
	ReplacementTeamMemberID uuid.UUID  `json:"replacementTeamMemberId"`
	StartDate               time.Time  `json:"startDate"`
	EndDate                 time.Time  `json:"endDate"`
	Reason                  string     `json:"reason"`
}

func (h *RotationHandler) CreateOverride(w http.ResponseWriter, r *http.Request) {
	var req createRotationOverrideRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	req.Reason = strings.TrimSpace(req.Reason)
	if req.CycleID == uuid.Nil || req.ReplacementTeamMemberID == uuid.Nil || req.Reason == "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "reason vacío")
		return
	}
	if !req.EndDate.After(req.StartDate) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "endDate debe ser posterior a startDate")
		return
	}
	// 9e: solo la jefatura del área de la guardia (o el admin) pone reemplazos.
	if cycle, err := h.Queries.GetGuardCycle(r.Context(), req.CycleID); err == nil {
		acc, ok := mustLoadAreaAccess(w, r, h.Queries)
		if !ok || !requireManage(w, r, acc, acc.code(cycle.AreaID)) {
			return
		}
	}
	user, _ := middleware.UserFromContext(r.Context())
	override, err := h.Queries.CreateRotationOverride(r.Context(), db.CreateRotationOverrideParams{
		CycleID: req.CycleID, OriginalTeamMemberID: optionalUUID(req.OriginalTeamMemberID),
		ReplacementTeamMemberID: req.ReplacementTeamMemberID,
		StartDate:               pgtype.Timestamptz{Time: req.StartDate, Valid: true},
		EndDate:                 pgtype.Timestamptz{Time: req.EndDate, Valid: true},
		Reason:                  req.Reason, CreatedBy: user.ID,
	})
	if err != nil {
		if isForeignKeyViolation(err) {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el ciclo o el miembro indicado no existe")
			return
		}
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo crear el reemplazo")
		return
	}
	h.AuditLog.Log(r.Context(), "rotation.override.created", audit.LevelInfo, audit.Success(), map[string]any{"overrideId": override.ID.String(), "cycleId": override.CycleID.String()})
	writeData(w, http.StatusCreated, toRotationOverrideDTO(override))
}

// ===== Quién está de guardia ahora (HU-4) =====

// resolveCurrentTeamMembers consulta los ciclos activos del equipo y resuelve
// quiénes están de guardia ahora (internal/rotation.Resolve) — compartida
// entre RotationHandler.CurrentSlot y EscalationHandler.resolve (onCallNow).
// Pueden ser varios: en el legacy un rol (N2, OL) tenía a veces 2-3 personas
// a la vez y todas estaban de guardia (antes se mostraba solo una). El orden
// es el de los slots (semana más reciente primero, luego por nombre) y no se
// repite a nadie.
func resolveCurrentTeamMembers(ctx context.Context, queries *db.Queries, teamID uuid.UUID, now time.Time) ([]rotation.Current, error) {
	cycles, err := queries.ListRotationCyclesByTeam(ctx, pgtype.UUID{Bytes: teamID, Valid: true})
	if err != nil {
		return nil, err
	}
	var out []rotation.Current
	seen := map[uuid.UUID]bool{}
	add := func(c *rotation.Current) {
		if c != nil && !seen[c.TeamMemberID] {
			seen[c.TeamMemberID] = true
			out = append(out, *c)
		}
	}
	for _, cycle := range cycles {
		if !cycle.Active {
			continue
		}
		overrideRows, err := queries.ListActiveOverridesForCycle(ctx, db.ListActiveOverridesForCycleParams{
			CycleID: cycle.ID, Now: pgtype.Timestamptz{Time: now, Valid: true},
		})
		if err != nil {
			return nil, err
		}
		overrides := make([]rotation.Override, 0, len(overrideRows))
		for _, o := range overrideRows {
			overrides = append(overrides, rotation.Override{
				OriginalTeamMemberID:    uuidPtr(o.OriginalTeamMemberID),
				ReplacementTeamMemberID: o.ReplacementTeamMemberID,
				Start:                   o.StartDate.Time,
				End:                     o.EndDate.Time,
			})
		}
		slots, err := queries.ListCurrentRotationSlots(ctx, db.ListCurrentRotationSlotsParams{
			CycleID: cycle.ID, Now: pgtype.Timestamptz{Time: now, Valid: true},
		})
		if err != nil {
			return nil, err
		}
		if len(slots) == 0 {
			// sin slot regular vigente esta semana — un override ad-hoc igual puede aplicar
			add(rotation.Resolve(overrides, nil, now))
			continue
		}
		for _, row := range slots {
			// Hora exacta (000029): el cambio de guardia es a la hora del turno
			// enlazado (09:00), no a medianoche.
			add(rotation.Resolve(overrides, &rotation.Slot{
				TeamMemberID: row.TeamMemberID,
				WeekStart:    row.StartsAt.Time,
				WeekEnd:      row.EndsAt.Time,
				IsPaused:     row.IsPaused,
			}, now))
		}
	}
	return withoutBlocked(ctx, queries, out)
}

// withoutBlocked saca a los usuarios bloqueados: no están de guardia aunque
// tengan el turno (queda pendiente hasta poner un reemplazo).
func withoutBlocked(ctx context.Context, queries *db.Queries, current []rotation.Current) ([]rotation.Current, error) {
	if len(current) == 0 {
		return current, nil
	}
	ids := make([]uuid.UUID, 0, len(current))
	for _, c := range current {
		ids = append(ids, c.TeamMemberID)
	}
	blocked, err := queries.ListBlockedTeamMembers(ctx, ids)
	if err != nil {
		return nil, err
	}
	if len(blocked) == 0 {
		return current, nil
	}
	skip := map[uuid.UUID]bool{}
	for _, id := range blocked {
		skip[id] = true
	}
	out := current[:0]
	for _, c := range current {
		if !skip[c.TeamMemberID] {
			out = append(out, c)
		}
	}
	return out, nil
}

func (h *RotationHandler) CurrentSlot(w http.ResponseWriter, r *http.Request) {
	teamID, err := uuid.Parse(r.URL.Query().Get("teamId"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-query", "teamId inválido")
		return
	}
	ctx := r.Context()
	current, err := resolveCurrentTeamMembers(ctx, h.Queries, teamID, h.now())
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo resolver la guardia vigente")
		return
	}
	if len(current) == 0 {
		writeData(w, http.StatusOK, map[string]any{"currentMember": nil, "currentMembers": []any{}})
		return
	}
	members := make([]map[string]any, 0, len(current))
	for _, c := range current {
		member, err := h.Queries.GetTeamMemberDisplay(ctx, c.TeamMemberID)
		if err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo resolver el nombre del miembro de guardia")
			return
		}
		members = append(members, map[string]any{"teamMemberId": member.ID, "name": member.DisplayName, "since": c.Since, "until": c.Until})
	}
	// currentMember/since/until: el primero, como antes (compatibilidad).
	writeData(w, http.StatusOK, map[string]any{
		"currentMember":  members[0],
		"currentMembers": members,
		"since":          current[0].Since,
		"until":          current[0].Until,
	})
}

// ===== Turnos (work_shifts) =====

// ListWorkShifts es GET /api/work-shifts: los turnos del departamento de
// quien mira (000082); el admin y el auditor, todos.
func (h *RotationHandler) ListWorkShifts(w http.ResponseWriter, r *http.Request) {
	acc, ok := mustLoadAreaAccess(w, r, h.Queries)
	if !ok {
		return
	}
	active := queryBool(r.URL.Query().Get("active"))
	shifts, err := h.Queries.ListWorkShifts(r.Context(), active)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron listar los turnos")
		return
	}
	writeData(w, http.StatusOK, workShiftDTOs(acc, shifts))
}

// workShiftDTOs: los turnos que se ven, con el código de su área.
func workShiftDTOs(acc areaAccess, shifts []db.WorkShift) []workShiftDTO {
	out := make([]workShiftDTO, 0, len(shifts))
	for _, s := range shifts {
		if !acc.seesArea(s.AreaID) {
			continue
		}
		dto := toWorkShiftDTO(s)
		dto.Area = acc.codeOf[s.AreaID]
		out = append(out, dto)
	}
	return out
}

type createWorkShiftRequest struct {
	RotationCycleID          *uuid.UUID `json:"rotationCycleId,omitempty"`
	Name                     string     `json:"name"`
	StartTime                string     `json:"startTime"`
	EndTime                  string     `json:"endTime"`
	Timezone                 string     `json:"timezone"`
	ShiftType                string     `json:"shiftType"`
	ChecklistTemplateStartID *uuid.UUID `json:"checklistTemplateStartId,omitempty"`
	ChecklistTemplateEndID   *uuid.UUID `json:"checklistTemplateEndId,omitempty"`
	EmailRecipients          []string   `json:"emailRecipients"`
	// Area: código del área dueña; por defecto SOC.
	Area string `json:"area"`
}

func (h *RotationHandler) CreateWorkShift(w http.ResponseWriter, r *http.Request) {
	var req createWorkShiftRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	startTime, errStart := parseTimeOfDay(req.StartTime)
	endTime, errEnd := parseTimeOfDay(req.EndTime)
	if req.Name == "" || errStart != nil || errEnd != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "name, startTime y endTime (HH:MM) son obligatorios")
		return
	}
	timezone := strings.TrimSpace(req.Timezone)
	if timezone == "" {
		timezone = "America/Santiago"
	}
	shiftType := strings.TrimSpace(req.ShiftType)
	if shiftType == "" {
		shiftType = "regular"
	}
	recipients, bad := cleanRecipients(req.EmailRecipients)
	if bad != "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "correo inválido: "+bad)
		return
	}
	req.EmailRecipients = recipients
	acc, ok := mustLoadAreaAccess(w, r, h.Queries)
	if !ok {
		return
	}
	if req.Area == "" {
		req.Area = "soc"
	}
	area, ok := areaByCode(w, r, acc, req.Area)
	if !ok {
		return
	}
	shift, err := h.Queries.CreateWorkShift(r.Context(), db.CreateWorkShiftParams{
		AreaID:          area,
		RotationCycleID: optionalUUID(req.RotationCycleID), Name: req.Name,
		StartTime: startTime, EndTime: endTime, Timezone: timezone, ShiftType: shiftType,
		ChecklistTemplateStartID: optionalUUID(req.ChecklistTemplateStartID),
		ChecklistTemplateEndID:   optionalUUID(req.ChecklistTemplateEndID),
		EmailRecipients:          req.EmailRecipients,
	})
	if err != nil {
		if isForeignKeyViolation(err) {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el ciclo de rotación o la plantilla de checklist indicada no existe")
			return
		}
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo crear el turno")
		return
	}
	h.AuditLog.Log(r.Context(), "work_shift.created", audit.LevelInfo, audit.Success(), map[string]any{"workShiftId": shift.ID.String(), "name": shift.Name, "area": req.Area})
	writeData(w, http.StatusCreated, workShiftDTOs(acc, []db.WorkShift{shift})[0])
}

// cleanRecipients deja los destinatarios sin vacíos ni duplicados y devuelve
// el primero que no sea un correo válido (antes se guardaba cualquier texto y
// el reporte de cierre fallaba recién al enviarse).
func cleanRecipients(in []string) ([]string, string) {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, raw := range in {
		addr := strings.TrimSpace(raw)
		if addr == "" || seen[strings.ToLower(addr)] {
			continue
		}
		if !directory.ValidEmail(addr) {
			return nil, addr
		}
		seen[strings.ToLower(addr)] = true
		out = append(out, addr)
	}
	return out, ""
}

type patchWorkShiftRequest struct {
	Name            *string   `json:"name"`
	StartTime       *string   `json:"startTime"`
	EndTime         *string   `json:"endTime"`
	Timezone        *string   `json:"timezone"`
	EmailRecipients *[]string `json:"emailRecipients"`
	Active          *bool     `json:"active"`
	// Reporte de Turno por correo (emailReportConfig del legacy).
	EmailIncludeChecklist *bool   `json:"emailIncludeChecklist"`
	EmailIncludeEntries   *bool   `json:"emailIncludeEntries"`
	EmailSubjectTemplate  *string `json:"emailSubjectTemplate"`
	// Area: cambia el área dueña (código).
	Area *string `json:"area"`
}

// PatchWorkShift es PATCH /api/work-shifts/{id}: sin esto un turno creado sin
// destinatarios dejaba sus reportes de cierre fallando para siempre.
func (h *RotationHandler) PatchWorkShift(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "turno no encontrado")
		return
	}
	var req patchWorkShiftRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	params := db.UpdateWorkShiftParams{ID: id}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el nombre no puede quedar vacío")
			return
		}
		params.Name = pgtype.Text{String: name, Valid: true}
	}
	for _, t := range []struct {
		raw *string
		dst *pgtype.Time
	}{{req.StartTime, &params.StartTime}, {req.EndTime, &params.EndTime}} {
		if t.raw == nil {
			continue
		}
		parsed, err := parseTimeOfDay(*t.raw)
		if err != nil {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "startTime y endTime van en formato HH:MM")
			return
		}
		*t.dst = parsed
	}
	if req.Timezone != nil {
		tz := strings.TrimSpace(*req.Timezone)
		if _, err := time.LoadLocation(tz); tz == "" || err != nil {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "zona horaria desconocida (ej. America/Santiago)")
			return
		}
		params.Timezone = pgtype.Text{String: tz, Valid: true}
	}
	if req.EmailRecipients != nil {
		recipients, bad := cleanRecipients(*req.EmailRecipients)
		if bad != "" {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "correo inválido: "+bad)
			return
		}
		params.EmailRecipients = recipients
	}
	params.Active = optionalBool(req.Active)
	params.EmailIncludeChecklist = optionalBool(req.EmailIncludeChecklist)
	params.EmailIncludeEntries = optionalBool(req.EmailIncludeEntries)
	if req.EmailSubjectTemplate != nil {
		subject := strings.TrimSpace(*req.EmailSubjectTemplate)
		if subject == "" {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el asunto del reporte no puede quedar vacío")
			return
		}
		params.EmailSubjectTemplate = pgtype.Text{String: subject, Valid: true}
	}
	acc, ok := mustLoadAreaAccess(w, r, h.Queries)
	if !ok {
		return
	}
	if req.Area != nil {
		area, ok := areaByCode(w, r, acc, *req.Area)
		if !ok {
			return
		}
		params.AreaID = pgtype.UUID{Bytes: area, Valid: true}
	}
	shift, err := h.Queries.UpdateWorkShift(r.Context(), params)
	if errors.Is(err, pgx.ErrNoRows) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "turno no encontrado")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar el turno")
		return
	}
	h.AuditLog.Log(r.Context(), "work_shift.updated", audit.LevelInfo, audit.Success(), map[string]any{
		"workShiftId": shift.ID.String(), "name": shift.Name, "recipients": len(shift.EmailRecipients), "active": shift.Active, "area": acc.codeOf[shift.AreaID],
	})
	writeData(w, http.StatusOK, workShiftDTOs(acc, []db.WorkShift{shift})[0])
}

// ReorderWorkShifts: PUT /api/work-shifts/reorder {ids: [...]} — el orden en
// que se ven los turnos en todas las pantallas (paridad con el legacy).
func (h *RotationHandler) ReorderWorkShifts(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []uuid.UUID `json:"ids"`
	}
	if err := decodeJSON(w, r, &req); err != nil || len(req.IDs) == 0 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "manda los turnos en el orden nuevo")
		return
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range req.IDs {
		if seen[id] {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "un turno viene repetido")
			return
		}
		seen[id] = true
	}
	ctx := r.Context()
	n, err := h.Queries.ReorderWorkShifts(ctx, req.IDs)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar el orden")
		return
	}
	h.AuditLog.Log(ctx, "work_shift.reordered", audit.LevelInfo, audit.Success(), map[string]any{"count": n})
	shifts, err := h.Queries.ListWorkShifts(ctx, pgtype.Bool{})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer los turnos")
		return
	}
	acc, ok := mustLoadAreaAccess(w, r, h.Queries)
	if !ok {
		return
	}
	writeData(w, http.StatusOK, workShiftDTOs(acc, shifts))
}
