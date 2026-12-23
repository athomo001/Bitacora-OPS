package handler

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/rotation"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/service/mail"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// DotacionHandler es la matriz semanal de dotación/teletrabajo, el enlace
// público de solo lectura para TV de sala y la notificación periódica a
// RRHH — Fase 8 del roadmap, spec/04-contratos-api.md sección "Dotación,
// Teletrabajo y Pantallas de Sala (TV)", HU-4b/HU-5b. Núcleo siempre activo,
// sin gate SOC/NOC.
type DotacionHandler struct {
	Queries       *db.Queries
	AuditLog      *audit.Logger
	PublicBaseURL string
	Sender        func(context.Context) (*mail.Sender, error)
	Now           func() time.Time
}

func (h *DotacionHandler) now() time.Time {
	if h.Now != nil {
		return h.Now().In(birthdayZone())
	}
	return time.Now().In(birthdayZone())
}

func (h *DotacionHandler) DispatchDueSchedules(ctx context.Context, sender *mail.Sender) error {
	schedules, err := h.Queries.ListNotificationSchedules(ctx)
	if err != nil {
		return err
	}
	now := h.now()
	for _, schedule := range schedules {
		lastSentToday := schedule.LastSentAt.Valid && schedule.LastSentAt.Time.In(now.Location()).YearDay() == now.YearDay() && schedule.LastSentAt.Time.In(now.Location()).Year() == now.Year()
		currentMinute := int64((now.Hour()*60 + now.Minute()) * 60 * 1_000_000)
		dueDay := schedule.DayOfWeek == int32(now.Weekday())
		if schedule.Frequency == db.NotificationScheduleFrequencyMonthly {
			dueDay = schedule.DayOfWeek == int32(now.Weekday()) && now.Day() <= 7
		}
		if !schedule.Enabled || !dueDay || lastSentToday || schedule.SendTime.Microseconds > currentMinute || len(schedule.Recipients) == 0 {
			continue
		}
		m, buildErr := h.buildDotacionMail(ctx, schedule)
		if buildErr != nil {
			return buildErr
		}
		if err := sender.SendRich(schedule.Recipients, schedule.CcRecipients, m.subject, htmlToText(m.html), m.html, m.inline); err != nil {
			h.AuditLog.Log(ctx, "dotacion.notification.sent", audit.LevelWarn, audit.Failure(err.Error()), map[string]any{"scheduleId": schedule.ID.String()})
			continue
		}
		if err := mail.MarkSent(ctx, func(ctx context.Context) error { return h.Queries.MarkNotificationScheduleSent(ctx, schedule.ID) }); err != nil {
			return err
		}
	}
	return nil
}

func (h *DotacionHandler) TestNotificationSchedule(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || h.Sender == nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "notificación inválida")
		return
	}
	schedule, err := h.Queries.GetNotificationSchedule(r.Context(), id)
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "notificación no encontrada")
		return
	}
	m, err := h.buildDotacionMail(r.Context(), schedule)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo construir el reporte")
		return
	}
	sender, err := h.Sender(r.Context())
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "smtp-not-configured", "configurá SMTP antes de probar la notificación")
		return
	}
	if err := sender.SendRich(schedule.Recipients, schedule.CcRecipients, "[Prueba] "+m.subject, htmlToText(m.html), m.html, m.inline); err != nil {
		problemdetails.Write(w, r, http.StatusBadGateway, "mail-failed", "el envío de prueba falló")
		return
	}
	h.AuditLog.Log(r.Context(), "dotacion.notification.test", audit.LevelInfo, audit.Success(), map[string]any{"scheduleId": id.String()})
	w.WriteHeader(http.StatusNoContent)
}

// mondayOf devuelve la medianoche del lunes de la semana que contiene t
// (mismo criterio que resolveWeekStart del legacy telework-matrix.js).
func mondayOf(t time.Time) time.Time {
	y, m, d := t.Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, t.Location())
	weekday := int(day.Weekday())
	if weekday == 0 {
		weekday = 7 // domingo al final de la semana ISO
	}
	return day.AddDate(0, 0, -(weekday - 1))
}

func parseWeekRange(fromRaw, toRaw string, now time.Time) (time.Time, time.Time, error) {
	if fromRaw == "" && toRaw == "" {
		monday := mondayOf(now)
		return monday, monday.AddDate(0, 0, 4), nil
	}
	from, err := time.Parse("2006-01-02", fromRaw)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	to, err := time.Parse("2006-01-02", toRaw)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return from, to, nil
}

var weekdayShortEs = map[time.Weekday]string{
	time.Sunday:    "Dom",
	time.Monday:    "Lun",
	time.Tuesday:   "Mar",
	time.Wednesday: "Mié",
	time.Thursday:  "Jue",
	time.Friday:    "Vie",
	time.Saturday:  "Sáb",
}

// ===== Matriz semanal (HU-4b) =====

type matrixColumnDTO struct {
	Date     string `json:"date"`
	DayShort string `json:"dayShort"`
	IsToday  bool   `json:"isToday"`
}

type matrixCellDTO struct {
	Date      string `json:"date"`
	Condition string `json:"condition"`
	Label     string `json:"label"`
	Marker    string `json:"marker"`
}

type matrixRowDTO struct {
	UserID string          `json:"userId"`
	Name   string          `json:"name"`
	Role   string          `json:"role"`
	Days   []matrixCellDTO `json:"days"`
}

type matrixDTO struct {
	Columns []matrixColumnDTO `json:"columns"`
	Rows    []matrixRowDTO    `json:"rows"`
}

// buildMatrix arma la grilla [from,to] (inclusive) resolviendo por
// usuario/día la condición cargada en work_shift_assignments, o "office" por
// defecto si no hay fila — el esquema garantiza a lo más una condición por
// usuario/día (UNIQUE(user_id, assigned_date)), así que no hay conflicto que
// desempatar acá, solo orden de filas (internal/rotation.SortRows, HU-4b:
// "listando primero a quienes tienen novedades en la semana"). Excluye
// guest/auditor del roster, mismo criterio que computeRows del legacy
// telework-matrix.js.
func (h *DotacionHandler) buildMatrix(ctx context.Context, from, to time.Time) (matrixDTO, error) {
	now := h.now()
	today := now.Format("2006-01-02")

	var dates []time.Time
	columns := make([]matrixColumnDTO, 0)
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		dates = append(dates, d)
		columns = append(columns, matrixColumnDTO{
			Date:     d.Format("2006-01-02"),
			DayShort: weekdayShortEs[d.Weekday()],
			IsToday:  d.Format("2006-01-02") == today,
		})
	}

	users, err := h.Queries.ListUsers(ctx, db.ListUsersParams{Active: pgtype.Bool{Bool: true, Valid: true}})
	if err != nil {
		return matrixDTO{}, err
	}
	assignments, err := h.Queries.ListAssignmentsForRange(ctx, db.ListAssignmentsForRangeParams{
		FromDate: pgtype.Date{Time: from, Valid: true},
		ToDate:   pgtype.Date{Time: to, Valid: true},
	})
	if err != nil {
		return matrixDTO{}, err
	}

	byUserDate := map[string]map[string]db.WorkShiftAssignment{}
	for _, a := range assignments {
		key := a.UserID.String()
		if byUserDate[key] == nil {
			byUserDate[key] = map[string]db.WorkShiftAssignment{}
		}
		byUserDate[key][a.AssignedDate.Time.Format("2006-01-02")] = a
	}

	rowInputs := make([]rotation.RowInput, 0, len(users))
	rowByKey := map[string]matrixRowDTO{}
	for _, u := range users {
		if u.Role == db.UserRoleGuest || u.Role == db.UserRoleAuditor {
			continue
		}
		key := u.ID.String()
		conditions := make([]rotation.Condition, 0, len(dates))
		days := make([]matrixCellDTO, 0, len(dates))
		for _, d := range dates {
			dateStr := d.Format("2006-01-02")
			condition := rotation.ConditionOffice
			if a, ok := byUserDate[key][dateStr]; ok {
				condition = rotation.Condition(a.Condition)
			}
			conditions = append(conditions, condition)
			meta := rotation.Meta(condition)
			days = append(days, matrixCellDTO{Date: dateStr, Condition: string(condition), Label: meta.Label, Marker: meta.Marker})
		}
		role := "Analista"
		if u.CargoLabel.Valid && strings.TrimSpace(u.CargoLabel.String) != "" {
			role = u.CargoLabel.String
		}
		name := u.Username
		if n := strings.TrimSpace(u.FullName.String); n != "" {
			name = n
		}
		rowInputs = append(rowInputs, rotation.RowInput{Key: key, Name: name, Conditions: conditions})
		rowByKey[key] = matrixRowDTO{UserID: key, Name: name, Role: role, Days: days}
	}

	sortedRows := rotation.SortRows(rowInputs)
	rows := make([]matrixRowDTO, 0, len(sortedRows))
	for _, ri := range sortedRows {
		rows = append(rows, rowByKey[ri.Key])
	}

	return matrixDTO{Columns: columns, Rows: rows}, nil
}

func (h *DotacionHandler) Matrix(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseWeekRange(r.URL.Query().Get("from"), r.URL.Query().Get("to"), h.now())
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-query", "from/to deben tener formato YYYY-MM-DD")
		return
	}
	matrix, err := h.buildMatrix(r.Context(), from, to)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo construir la matriz de dotación")
		return
	}
	// Solo la gente del departamento de quien mira (000082); el admin y el
	// auditor, todos.
	acc, ok := mustLoadAreaAccess(w, r, h.Queries)
	if !ok {
		return
	}
	if visible := acc.deptAreas(); visible != nil {
		if err := h.keepAreaRows(r.Context(), &matrix, visible); err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer tus áreas")
			return
		}
	}
	// ?area=: solo la gente de esa área (Turnos de TI o Infra, 9e).
	if code := r.URL.Query().Get("area"); code != "" {
		id, _ := acc.idOf(code)
		if err := h.keepAreaRows(r.Context(), &matrix, []uuid.UUID{id}); err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el área")
			return
		}
	}
	writeData(w, http.StatusOK, matrix)
}

// keepAreaRows deja en la grilla solo a la gente de esas áreas.
func (h *DotacionHandler) keepAreaRows(ctx context.Context, matrix *matrixDTO, areas []uuid.UUID) error {
	ids, err := h.Queries.ListUserIDsInAreas(ctx, areas)
	if err != nil {
		return err
	}
	in := map[string]bool{}
	for _, id := range ids {
		in[id.String()] = true
	}
	rows := matrix.Rows[:0]
	for _, row := range matrix.Rows {
		if in[row.UserID] {
			rows = append(rows, row)
		}
	}
	matrix.Rows = rows
	return nil
}

// ===== Asignaciones (upsert) =====

type assignmentDTO struct {
	ID           uuid.UUID `json:"id"`
	UserID       uuid.UUID `json:"userId"`
	AssignedDate string    `json:"assignedDate"`
	Condition    string    `json:"condition"`
	Notes        *string   `json:"notes,omitempty"`
}

func toAssignmentDTO(a db.WorkShiftAssignment) assignmentDTO {
	return assignmentDTO{ID: a.ID, UserID: a.UserID, AssignedDate: dateToString(a.AssignedDate), Condition: string(a.Condition), Notes: textPtr(a.Notes)}
}

func validTeleworkCondition(c string) bool {
	switch db.TeleworkCondition(c) {
	case db.TeleworkConditionTelework, db.TeleworkConditionOffice, db.TeleworkConditionGuardia,
		db.TeleworkConditionVacation, db.TeleworkConditionMedicalLeave, db.TeleworkConditionMedicalAppointment,
		db.TeleworkConditionTraining:
		return true
	}
	return false
}

type createAssignmentRequest struct {
	UserID       uuid.UUID `json:"userId"`
	AssignedDate string    `json:"assignedDate"`
	Condition    string    `json:"condition"`
	Notes        *string   `json:"notes,omitempty"`
	// UntilDate (opcional, inclusive): la misma condición hasta ese día, como
	// la asignación por rango del legacy (licencia o vacaciones de varios días).
	UntilDate *string `json:"untilDate,omitempty"`
}

// maxAssignmentDays acota un rango: más de un año es casi seguro un error de tipeo.
const maxAssignmentDays = 366

func (h *DotacionHandler) CreateAssignment(w http.ResponseWriter, r *http.Request) {
	var req createAssignmentRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	date, dateErr := parseDate(req.AssignedDate)
	if req.UserID == uuid.Nil || dateErr != nil || !validTeleworkCondition(req.Condition) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "userId, assignedDate (YYYY-MM-DD) y condition válidos son obligatorios")
		return
	}
	until := date
	if req.UntilDate != nil && strings.TrimSpace(*req.UntilDate) != "" {
		parsed, err := parseDate(*req.UntilDate)
		if err != nil || parsed.Time.Before(date.Time) {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "untilDate debe ser YYYY-MM-DD y no anterior a assignedDate")
			return
		}
		if parsed.Time.Sub(date.Time) >= maxAssignmentDays*24*time.Hour {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el rango no puede superar un año")
			return
		}
		until = parsed
	}
	var first db.WorkShiftAssignment
	for d := date.Time; !d.After(until.Time); d = d.AddDate(0, 0, 1) {
		assignment, err := h.Queries.UpsertAssignment(r.Context(), db.UpsertAssignmentParams{
			UserID: req.UserID, AssignedDate: pgtype.Date{Time: d, Valid: true}, Condition: db.TeleworkCondition(req.Condition), Notes: nonEmptyText(req.Notes),
		})
		if err != nil {
			if isForeignKeyViolation(err) {
				problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el usuario indicado no existe")
				return
			}
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar la asignación")
			return
		}
		if d.Equal(date.Time) {
			first = assignment
		}
	}
	h.AuditLog.Log(r.Context(), "work_shift_assignment.upserted", audit.LevelInfo, audit.Success(), map[string]any{
		"userId": first.UserID.String(), "date": req.AssignedDate, "until": until.Time.Format("2006-01-02"), "condition": string(first.Condition),
	})
	writeData(w, http.StatusCreated, toAssignmentDTO(first))
}

// ===== Enlace público TV (HU-4b) =====

const teleworkShareSlug = "telework"

var teleworkTokenRe = regexp.MustCompile(`^[a-f0-9]{64}$`)

func newShareToken() (token, hash string, err error) {
	buf := make([]byte, 32) // 256 bits, mismo tamaño que el legacy publicShareController.js
	if _, err = rand.Read(buf); err != nil {
		return "", "", err
	}
	token = hex.EncodeToString(buf)
	sum := sha256.Sum256([]byte(token))
	return token, hex.EncodeToString(sum[:]), nil
}

// PublicTeleworkPage es GET /p/telework/{token} — sin autenticación, primer
// endpoint HTML del backend (spec/04-contratos-api.md, HU-4b). Valida el
// formato del token antes de tocar la base y responde siempre la misma
// página "no disponible" ante token mal formado, inexistente o desactivado
// (no revela cuál de los tres pasó) — mismo criterio que
// publicShareController.js del legacy.
func (h *DotacionHandler) PublicTeleworkPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	token := r.PathValue("token")
	if !teleworkTokenRe.MatchString(token) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(renderUnavailablePage()))
		return
	}
	sum := sha256.Sum256([]byte(token))
	hash := hex.EncodeToString(sum[:])
	ctx := r.Context()
	link, err := h.Queries.GetActivePublicShareByTokenHash(ctx, hash)
	if err != nil || link.Slug != teleworkShareSlug { // un enlace de otro tipo no abre la dotación
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(renderUnavailablePage()))
		return
	}
	now := h.now()
	monday := mondayOf(now)
	matrix, err := h.buildMatrix(ctx, monday, monday.AddDate(0, 0, 4))
	// La TV de un departamento muestra solo a su gente (enlaces con áreas,
	// 000082); los enlaces anteriores, sin áreas, siguen mostrando a todos.
	if err == nil && len(link.AreaIds) > 0 {
		err = h.keepAreaRows(ctx, &matrix, link.AreaIds)
	}
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(renderUnavailablePage()))
		return
	}
	logged("TouchPublicShareAccess", h.Queries.TouchPublicShareAccess(ctx, link.ID))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(renderTeleworkPage(matrix, now)))
}

// ===== Notificación periódica de dotación (HU-5b) =====

type notificationScheduleDTO struct {
	ID           uuid.UUID  `json:"id"`
	Name         string     `json:"name"`
	Enabled      bool       `json:"enabled"`
	Frequency    string     `json:"frequency"`
	DayOfWeek    int32      `json:"dayOfWeek"`
	SendTime     string     `json:"sendTime"`
	RoleFilter   []string   `json:"roleFilter"`
	Recipients   []string   `json:"recipients"`
	CcRecipients []string   `json:"ccRecipients"`
	LastSentAt   *time.Time `json:"lastSentAt,omitempty"`
	TargetPeriod string     `json:"targetPeriod"`
	EmailFormat  string     `json:"emailFormat"`
}

func toNotificationScheduleDTO(s db.WorkShiftNotificationSchedule) notificationScheduleDTO {
	dto := notificationScheduleDTO{
		ID: s.ID, Name: s.Name, Enabled: s.Enabled, Frequency: string(s.Frequency),
		DayOfWeek: s.DayOfWeek, SendTime: timeOfDayToString(s.SendTime),
		RoleFilter: s.RoleFilter, Recipients: s.Recipients, CcRecipients: s.CcRecipients,
		TargetPeriod: s.TargetPeriod, EmailFormat: s.EmailFormat,
	}
	if s.LastSentAt.Valid {
		dto.LastSentAt = &s.LastSentAt.Time
	}
	return dto
}

func (h *DotacionHandler) ListNotificationSchedules(w http.ResponseWriter, r *http.Request) {
	schedules, err := h.Queries.ListNotificationSchedules(r.Context())
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron listar las notificaciones de dotación")
		return
	}
	out := make([]notificationScheduleDTO, 0, len(schedules))
	for _, s := range schedules {
		out = append(out, toNotificationScheduleDTO(s))
	}
	writeData(w, http.StatusOK, out)
}

type createNotificationScheduleRequest struct {
	Name         string   `json:"name"`
	Frequency    string   `json:"frequency"`
	DayOfWeek    int32    `json:"dayOfWeek"`
	SendTime     string   `json:"sendTime"`
	RoleFilter   []string `json:"roleFilter,omitempty"`
	Recipients   []string `json:"recipients"`
	CcRecipients []string `json:"ccRecipients,omitempty"`
	TargetPeriod string   `json:"targetPeriod,omitempty"`
	EmailFormat  string   `json:"emailFormat,omitempty"`
}

// validEmailFormat: lista (tabla de turnos) o calendario (grilla Lun–Vie), como el legacy.
func validEmailFormat(v string) bool { return v == "list" || v == "calendar" }

// validTargetPeriod: semana que informa el aviso (targetPeriod del legacy).
func validTargetPeriod(v string) bool { return v == "current_week" || v == "next_week" }

func (h *DotacionHandler) CreateNotificationSchedule(w http.ResponseWriter, r *http.Request) {
	var req createNotificationScheduleRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	sendTime, timeErr := parseTimeOfDay(req.SendTime)
	if req.Name == "" || len(req.Recipients) == 0 || timeErr != nil ||
		(req.Frequency != "weekly" && req.Frequency != "monthly") || req.DayOfWeek < 0 || req.DayOfWeek > 6 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "name, recipients, frequency (weekly|monthly), dayOfWeek (0-6) y sendTime (HH:MM) son obligatorios")
		return
	}
	if req.TargetPeriod == "" {
		req.TargetPeriod = "current_week"
	}
	if !validTargetPeriod(req.TargetPeriod) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "targetPeriod debe ser current_week o next_week")
		return
	}
	if req.EmailFormat == "" {
		req.EmailFormat = "calendar"
	}
	if !validEmailFormat(req.EmailFormat) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "emailFormat debe ser list o calendar")
		return
	}
	if req.RoleFilter == nil {
		req.RoleFilter = []string{}
	}
	if req.CcRecipients == nil {
		req.CcRecipients = []string{}
	}
	user, _ := middleware.UserFromContext(r.Context())
	schedule, err := h.Queries.CreateNotificationSchedule(r.Context(), db.CreateNotificationScheduleParams{
		Name: req.Name, Frequency: db.NotificationScheduleFrequency(req.Frequency), DayOfWeek: req.DayOfWeek,
		SendTime: sendTime, RoleFilter: req.RoleFilter, Recipients: req.Recipients, CcRecipients: req.CcRecipients,
		CreatedBy: user.ID, TargetPeriod: req.TargetPeriod, EmailFormat: req.EmailFormat,
	})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo crear la notificación de dotación")
		return
	}
	h.AuditLog.Log(r.Context(), "dotacion.notification_schedule.created", audit.LevelInfo, audit.Success(), map[string]any{"scheduleId": schedule.ID.String(), "name": schedule.Name})
	writeData(w, http.StatusCreated, toNotificationScheduleDTO(schedule))
}

type patchNotificationScheduleRequest struct {
	Enabled      *bool    `json:"enabled,omitempty"`
	Name         *string  `json:"name,omitempty"`
	Frequency    *string  `json:"frequency,omitempty"`
	DayOfWeek    *int32   `json:"dayOfWeek,omitempty"`
	SendTime     *string  `json:"sendTime,omitempty"`
	RoleFilter   []string `json:"roleFilter,omitempty"`
	Recipients   []string `json:"recipients,omitempty"`
	CcRecipients []string `json:"ccRecipients,omitempty"`
	TargetPeriod *string  `json:"targetPeriod,omitempty"`
	EmailFormat  *string  `json:"emailFormat,omitempty"`
}

func (h *DotacionHandler) PatchNotificationSchedule(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-path", "id inválido")
		return
	}
	var req patchNotificationScheduleRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	params := db.PatchNotificationScheduleParams{
		ID: id, Enabled: optionalBool(req.Enabled), Name: nonEmptyText(req.Name),
		RoleFilter: req.RoleFilter, Recipients: req.Recipients, CcRecipients: req.CcRecipients,
	}
	if req.Frequency != nil {
		if *req.Frequency != "weekly" && *req.Frequency != "monthly" {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "frequency debe ser weekly o monthly")
			return
		}
		params.Frequency = db.NullNotificationScheduleFrequency{NotificationScheduleFrequency: db.NotificationScheduleFrequency(*req.Frequency), Valid: true}
	}
	if req.EmailFormat != nil {
		if !validEmailFormat(*req.EmailFormat) {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "emailFormat debe ser list o calendar")
			return
		}
		params.EmailFormat = pgtype.Text{String: *req.EmailFormat, Valid: true}
	}
	if req.TargetPeriod != nil {
		if !validTargetPeriod(*req.TargetPeriod) {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "targetPeriod debe ser current_week o next_week")
			return
		}
		params.TargetPeriod = pgtype.Text{String: *req.TargetPeriod, Valid: true}
	}
	if req.DayOfWeek != nil {
		params.DayOfWeek = pgtype.Int4{Int32: *req.DayOfWeek, Valid: true}
	}
	if req.SendTime != nil {
		t, timeErr := parseTimeOfDay(*req.SendTime)
		if timeErr != nil {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "sendTime debe tener formato HH:MM")
			return
		}
		params.SendTime = t
	}
	schedule, err := h.Queries.PatchNotificationSchedule(r.Context(), params)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			problemdetails.Write(w, r, http.StatusNotFound, "not-found", "notificación de dotación no encontrada")
			return
		}
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo actualizar la notificación de dotación")
		return
	}
	h.AuditLog.Log(r.Context(), "dotacion.notification_schedule.updated", audit.LevelInfo, audit.Success(), map[string]any{"scheduleId": schedule.ID.String()})
	writeData(w, http.StatusOK, toNotificationScheduleDTO(schedule))
}
