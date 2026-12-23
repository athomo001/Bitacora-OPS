package handler

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// NotesHandler cubre el Pizarrón (uno por departamento, `department_notes`,
// spec/16 §3.7.6 fase 6; `admin_notes` queda para quien no está en ningún
// departamento) y la Libreta Personal (`personal_notes`, 1:1 por usuario) —
// Fase 9, spec/04-contratos-api.md sección "Notas Operativas". Ambas con
// autosave/debounce de 3s desde el frontend.
type NotesHandler struct {
	Queries  *db.Queries
	AuditLog *audit.Logger
}

type notesDTO struct {
	Content              string     `json:"content"`
	LastEditedByUsername *string    `json:"lastEditedByUsername,omitempty"`
	UpdatedAt            *time.Time `json:"updatedAt,omitempty"`
}

// boardDTO: el pizarrón con su departamento y si quien mira lo edita.
type boardDTO struct {
	notesDTO
	DepartmentID   *uuid.UUID `json:"departmentId,omitempty"`
	DepartmentName string     `json:"departmentName,omitempty"`
	CanEdit        bool       `json:"canEdit"`
	// Departments: el admin y el auditor eligen cuál mirar.
	Departments []departmentRefDTO `json:"departments,omitempty"`
}

type departmentRefDTO struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// boardDepartment: el departamento del pizarrón que ve alguien. El admin y el
// auditor eligen (?department=; por defecto, el de SOC o el primero); los
// demás ven el de sus áreas. ok=false: ninguno (el pizarrón global).
func (h *NotesHandler) boardDepartment(ctx context.Context, user middleware.AuthenticatedUser, requested string) (dept departmentRefDTO, list []departmentRefDTO, ok bool, err error) {
	if user.Role != "admin" && user.Role != "auditor" {
		row, err := h.Queries.GetUserNotesDepartment(ctx, user.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return dept, nil, false, nil
		}
		return departmentRefDTO(row), nil, err == nil, err
	}
	rows, err := h.Queries.ListDepartments(ctx)
	if err != nil || len(rows) == 0 {
		return dept, nil, false, err
	}
	pick := 0
	for i, d := range rows {
		list = append(list, departmentRefDTO{ID: d.ID, Name: d.Name})
		if slices.Contains(d.AreaCodes, "soc") && !slices.Contains(rows[pick].AreaCodes, "soc") {
			pick = i
		}
	}
	if id, err := uuid.Parse(requested); err == nil {
		if i := slices.IndexFunc(list, func(d departmentRefDTO) bool { return d.ID == id }); i >= 0 {
			pick = i
		}
	}
	return list[pick], list, true, nil
}

// canEditBoard: el admin, o el admin de ese departamento.
func (h *NotesHandler) canEditBoard(ctx context.Context, user middleware.AuthenticatedUser, dept uuid.UUID) (bool, error) {
	scope, err := loadAdminScope(ctx, h.Queries, user)
	return scope.all || scope.depts[dept], err
}

// GetAdmin es GET /api/notes/admin[?department=]: el pizarrón del departamento.
func (h *NotesHandler) GetAdmin(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := middleware.UserFromContext(ctx)
	dept, list, ok, err := h.boardDepartment(ctx, user, r.URL.Query().Get("department"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el pizarrón")
		return
	}
	dto := boardDTO{Departments: list}
	if !ok {
		row, err := h.Queries.GetAdminNotes(ctx)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el pizarrón")
			return
		}
		dto.Content, dto.LastEditedByUsername = row.Content, textPtr(row.LastEditedByUsername)
		dto.UpdatedAt = timestamptzPtr(row.UpdatedAt)
		dto.CanEdit = user.Role == "admin"
		writeData(w, http.StatusOK, dto)
		return
	}
	row, err := h.Queries.GetDepartmentNotes(ctx, dept.ID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el pizarrón")
		return
	}
	if dto.CanEdit, err = h.canEditBoard(ctx, user, dept.ID); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el pizarrón")
		return
	}
	dto.Content, dto.LastEditedByUsername = row.Content, textPtr(row.LastEditedByUsername)
	dto.UpdatedAt = timestamptzPtr(row.UpdatedAt)
	dto.DepartmentID, dto.DepartmentName = &dept.ID, dept.Name
	writeData(w, http.StatusOK, dto)
}

type putNotesRequest struct {
	Content string `json:"content"`
	// DepartmentID: el pizarrón de ese departamento; sin él, el global (solo el admin).
	DepartmentID *uuid.UUID `json:"departmentId"`
}

// PutAdmin es PUT /api/notes/admin: lo edita el admin o el admin del departamento.
func (h *NotesHandler) PutAdmin(w http.ResponseWriter, r *http.Request) {
	var req putNotesRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	ctx := r.Context()
	user, _ := middleware.UserFromContext(ctx)
	if req.DepartmentID == nil {
		if user.Role != "admin" {
			problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "el pizarrón general lo edita el admin")
			return
		}
		note, err := h.Queries.UpsertAdminNotes(ctx, db.UpsertAdminNotesParams{Content: req.Content, LastEditedBy: optionalUUID(&user.ID)})
		if err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar el pizarrón")
			return
		}
		h.AuditLog.Log(ctx, "notes.admin_updated", audit.LevelInfo, audit.Success(), nil)
		writeData(w, http.StatusOK, boardDTO{notesDTO: notesDTO{Content: note.Content, LastEditedByUsername: &user.Username, UpdatedAt: timestamptzPtr(note.UpdatedAt)}, CanEdit: true})
		return
	}
	can, err := h.canEditBoard(ctx, user, *req.DepartmentID)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar el pizarrón")
		return
	}
	if !can {
		problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "el pizarrón lo edita el admin o el admin del departamento")
		return
	}
	note, err := h.Queries.UpsertDepartmentNotes(ctx, db.UpsertDepartmentNotesParams{DepartmentID: *req.DepartmentID, Content: req.Content, LastEditedBy: optionalUUID(&user.ID)})
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "departamento no encontrado")
		return
	}
	h.AuditLog.Log(ctx, "notes.admin_updated", audit.LevelInfo, audit.Success(), map[string]any{"departmentId": req.DepartmentID.String()})
	writeData(w, http.StatusOK, boardDTO{notesDTO: notesDTO{Content: note.Content, LastEditedByUsername: &user.Username, UpdatedAt: timestamptzPtr(note.UpdatedAt)}, DepartmentID: req.DepartmentID, CanEdit: true})
}

func (h *NotesHandler) GetPersonal(w http.ResponseWriter, r *http.Request) {
	user, _ := middleware.UserFromContext(r.Context())
	row, err := h.Queries.GetPersonalNotes(r.Context(), user.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeData(w, http.StatusOK, notesDTO{Content: ""})
			return
		}
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer la libreta")
		return
	}
	dto := notesDTO{Content: row.Content}
	if row.UpdatedAt.Valid {
		dto.UpdatedAt = &row.UpdatedAt.Time
	}
	writeData(w, http.StatusOK, dto)
}

func (h *NotesHandler) PutPersonal(w http.ResponseWriter, r *http.Request) {
	var req putNotesRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	ctx := r.Context()
	user, _ := middleware.UserFromContext(ctx)
	note, err := h.Queries.UpsertPersonalNotes(ctx, db.UpsertPersonalNotesParams{UserID: user.ID, Content: req.Content})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar la libreta")
		return
	}
	dto := notesDTO{Content: note.Content}
	if note.UpdatedAt.Valid {
		dto.UpdatedAt = &note.UpdatedAt.Time
	}
	writeData(w, http.StatusOK, dto)
}
