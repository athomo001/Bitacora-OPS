package handler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/ratelimit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	defaultEntriesPageSize = 50
	maxEntriesPageSize     = 200
	maxImageBytes          = 5 * 1024 * 1024 // mismo límite que chk_attachment_size en el esquema
	attachmentURLPrefix    = "/api/attachments/"
)

// EntriesHandler es la Bitácora — registro operativo central (Fase 9,
// spec/04-contratos-api.md sección "Bitácora y Trazabilidad Operativa",
// HU-7 y siguientes). Alcance recortado a lo que pide la Fase 9 en
// spec/02-alcance-y-roadmap.md: sin sinergia de ticketing (createTicket/
// ticketNumber/assignedTeamId, Fase 10) ni GLPI (Backlog Post-Corte). Núcleo
// siempre activo, sin gate SOC/NOC — `scope` es un dato, no un permiso.
type EntriesHandler struct {
	Pool     *pgxpool.Pool
	Queries  *db.Queries
	Tickets  *TicketsHandler
	AuditLog *audit.Logger
	Now      func() time.Time
	// Glpi: «Crear en GLPI» y «También en GLPI» (10d.2); nil = no.
	Glpi *GlpiHandler
	// ImageLimiter: cupo diario de imágenes por persona; nil = sin cupo (tests).
	ImageLimiter *ratelimit.APILimiter
}

func (h *EntriesHandler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func attachmentURL(id uuid.UUID) string {
	return attachmentURLPrefix + id.String()
}

func attachmentIDFromURL(raw string) (uuid.UUID, bool) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, attachmentURLPrefix) {
		return uuid.UUID{}, false
	}
	id, err := uuid.Parse(strings.TrimPrefix(raw, attachmentURLPrefix))
	if err != nil {
		return uuid.UUID{}, false
	}
	return id, true
}

// ===== DTOs =====

type entryDTO struct {
	ID             uuid.UUID  `json:"id"`
	AuthorUsername string     `json:"authorUsername"`
	EntryType      string     `json:"entryType"`
	Scope          string     `json:"scope"`
	Content        string     `json:"content"`
	Tags           []string   `json:"tags"`
	ServiceID      *uuid.UUID `json:"serviceId,omitempty"`
	AssetID        *uuid.UUID `json:"assetId,omitempty"`
	ImageURL       *string    `json:"imageUrl,omitempty"`
	ImageHash      *string    `json:"imageHash,omitempty"`
	ImageSizeBytes *int32     `json:"imageSizeBytes,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
	// APIKeyName: la creó una llave de la API de integraciones (spec/19).
	APIKeyName *string `json:"apiKeyName,omitempty"`
	// Seguimiento (10j): abierta hasta que alguien la cierra; en la lista,
	// cuántos seguimientos tiene y cuándo fue el último.
	FollowUpOpen   bool       `json:"followUpOpen"`
	FollowUpCount  int32      `json:"followUpCount"`
	LastFollowUpAt *time.Time `json:"lastFollowUpAt,omitempty"`
}

func int4Ptr(v pgtype.Int4) *int32 {
	if !v.Valid {
		return nil
	}
	return &v.Int32
}

func toEntryDTO(e db.Entry, authorUsername string) entryDTO {
	dto := entryDTO{
		ID: e.ID, AuthorUsername: authorUsername, EntryType: string(e.EntryType), Scope: string(e.Scope),
		Content: e.Content, Tags: e.Tags, ServiceID: uuidPtr(e.ServiceID), AssetID: uuidPtr(e.AssetID),
		ImageURL: textPtr(e.ImageUrl), ImageHash: textPtr(e.ImageHash), ImageSizeBytes: int4Ptr(e.ImageSizeBytes),
		APIKeyName: textPtr(e.ApiKeyName), FollowUpOpen: e.FollowUpOpen,
	}
	if e.CreatedAt.Valid {
		dto.CreatedAt = e.CreatedAt.Time
	}
	if e.UpdatedAt.Valid {
		dto.UpdatedAt = e.UpdatedAt.Time
	}
	return dto
}

func entryFromRow(row db.GetEntryRow) db.Entry {
	return db.Entry{ID: row.ID, UserID: row.UserID, EntryType: row.EntryType, Scope: row.Scope, Content: row.Content, Tags: row.Tags, ServiceID: row.ServiceID, AssetID: row.AssetID, WorkShiftID: row.WorkShiftID, GlpiTicketID: row.GlpiTicketID, GlpiLinkedAt: row.GlpiLinkedAt, TicketID: row.TicketID, ImageUrl: row.ImageUrl, ImageHash: row.ImageHash, ImageSizeBytes: row.ImageSizeBytes, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, ApiKeyName: row.ApiKeyName, FollowUpOpen: row.FollowUpOpen}
}

type entryCommentDTO struct {
	ID                uuid.UUID `json:"id"`
	EntryID           uuid.UUID `json:"entryId"`
	AuthorUsername    string    `json:"authorUsername"`
	Comment           string    `json:"comment"`
	IsSystemGenerated bool      `json:"isSystemGenerated"`
	CreatedAt         time.Time `json:"createdAt"`
	// GlpiPush: «También en GLPI» (10d.2): queued | sent | failed.
	GlpiPush      string  `json:"glpiPush,omitempty"`
	GlpiPushError *string `json:"glpiPushError,omitempty"`
	// Via: el complemento o la llave de API con que se dejó (10i).
	Via *string `json:"via,omitempty"`
}

// maxEntryEdits: cuántas veces se puede editar una entrada, también el super admin.
const maxEntryEdits = 2

type entryEditDTO struct {
	EditorUsername string    `json:"editorUsername"`
	BySuperAdmin   bool      `json:"bySuperAdmin"`
	ContentBefore  string    `json:"contentBefore"`
	CreatedAt      time.Time `json:"createdAt"`
}

// entryChecklistDTO: el checklist detrás de una entrada de tipo checklist.
type entryChecklistDTO struct {
	CheckType      string                 `json:"checkType"`
	HasRedServices bool                   `json:"hasRedServices"`
	Services       []shiftCheckServiceDTO `json:"services"`
}

type entryDetailDTO struct {
	entryDTO
	Comments []entryCommentDTO `json:"comments"`
	// Ediciones: lo que decía antes cada vez, quién y cuándo (máx. maxEntryEdits).
	Edits     []entryEditDTO     `json:"edits"`
	Checklist *entryChecklistDTO `json:"checklist,omitempty"`
	// EditsLeft: intentos que le quedan a quien mira; -1 si no tiene tope (super admin).
	EditsLeft int `json:"editsLeft"`
	// CanEdit: quien mira es el autor o el super admin y le quedan intentos.
	CanEdit bool `json:"canEdit"`
	// GlpiWrite: «Escribir en GLPI» encendido (10d.2): se ofrece «Crear en
	// GLPI» y «También en GLPI».
	GlpiWrite bool `json:"glpiWrite"`
	// Quién cerró el seguimiento, cuándo y con qué nota (10j).
	FollowUpClosedAt  *time.Time `json:"followUpClosedAt,omitempty"`
	FollowUpClosedBy  string     `json:"followUpClosedBy,omitempty"`
	FollowUpCloseNote *string    `json:"followUpCloseNote,omitempty"`
	// Enlaces a tickets (entry_links.go).
	Ticket        *entryTicketDTO `json:"ticket,omitempty"`
	GlpiTicketID  string          `json:"glpiTicketId,omitempty"`
	GlpiTicketURL string          `json:"glpiTicketUrl,omitempty"`
}

// ===== Listar =====

type entryFilters struct {
	Scope     db.NullEntryScope
	EntryType db.NullEntryType
	Tag       pgtype.Text
	FromDate  pgtype.Timestamptz
	ToDate    pgtype.Timestamptz
	Q         pgtype.Text
	// Autor y cliente (paridad con el legacy, 2026-10-16). author=me: el usuario.
	AuthorID pgtype.UUID
	ClientID pgtype.UUID
	// followUp=open: solo las que están en seguimiento (10j).
	FollowUpOpen pgtype.Bool
}

// parseEntryFilters: los días from/to son días de la instalación (loc), no UTC.
func parseEntryFilters(r *http.Request, loc *time.Location) (entryFilters, error) {
	q := r.URL.Query()
	var f entryFilters
	if v := q.Get("scope"); v != "" {
		if !validEntryScope(v) {
			return f, errors.New(entryScopeHelp)
		}
		f.Scope = db.NullEntryScope{EntryScope: db.EntryScope(v), Valid: true}
	}
	if v := q.Get("type"); v != "" {
		if !validEntryType(v) {
			return f, errors.New("type debe ser operativa, incidente u ofensa")
		}
		f.EntryType = db.NullEntryType{EntryType: db.EntryType(v), Valid: true}
	}
	f.Tag = queryText(q.Get("tag"))
	f.Q = queryText(q.Get("q"))
	if q.Get("followUp") == "open" {
		f.FollowUpOpen = pgtype.Bool{Bool: true, Valid: true}
	}
	switch v := q.Get("author"); v {
	case "":
	case "me":
		user, _ := middleware.UserFromContext(r.Context())
		f.AuthorID = pgUUIDOf(user.ID)
	default:
		id, err := uuid.Parse(v)
		if err != nil {
			return f, err
		}
		f.AuthorID = pgUUIDOf(id)
	}
	if v := q.Get("client"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return f, err
		}
		f.ClientID = pgUUIDOf(id)
	}
	if v := q.Get("from"); v != "" {
		t, err := time.ParseInLocation("2006-01-02", v, loc)
		if err != nil {
			return f, err
		}
		f.FromDate = pgtype.Timestamptz{Time: t, Valid: true}
	}
	if v := q.Get("to"); v != "" {
		t, err := time.ParseInLocation("2006-01-02", v, loc)
		if err != nil {
			return f, err
		}
		f.ToDate = pgtype.Timestamptz{Time: t.AddDate(0, 0, 1), Valid: true} // "hasta" inclusivo del día completo
	}
	return f, nil
}

func (h *EntriesHandler) List(w http.ResponseWriter, r *http.Request) {
	f, err := parseEntryFilters(r, importLocation(r.Context(), h.Queries))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-query", "from/to deben tener formato YYYY-MM-DD; author y client, un id; scope y type, un valor conocido")
		return
	}
	page := parsePositiveInt(r.URL.Query().Get("page"), 1)
	pageSize := parsePositiveInt(r.URL.Query().Get("pageSize"), defaultEntriesPageSize)
	if pageSize > maxEntriesPageSize {
		pageSize = maxEntriesPageSize
	}
	ctx := r.Context()
	allowed := visibleEntryScopes(ctx)
	rows, err := h.Queries.ListEntries(ctx, db.ListEntriesParams{
		Scope: f.Scope, AllowedScopes: allowed, EntryType: f.EntryType, Tag: f.Tag, FromDate: f.FromDate, ToDate: f.ToDate, Q: f.Q, AuthorID: f.AuthorID, ClientID: f.ClientID, FollowUpOpen: f.FollowUpOpen,
		PageSize: int32(pageSize), PageOffset: int32((page - 1) * pageSize),
	})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron listar las entradas")
		return
	}
	total, err := h.Queries.CountEntries(ctx, db.CountEntriesParams{
		Scope: f.Scope, AllowedScopes: allowed, EntryType: f.EntryType, Tag: f.Tag, FromDate: f.FromDate, ToDate: f.ToDate, Q: f.Q, AuthorID: f.AuthorID, ClientID: f.ClientID, FollowUpOpen: f.FollowUpOpen,
	})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron contar las entradas")
		return
	}
	items := make([]entryDTO, 0, len(rows))
	for _, row := range rows {
		item := toEntryDTO(db.Entry{
			ID: row.ID, UserID: row.UserID, EntryType: row.EntryType, Scope: row.Scope, Content: row.Content, Tags: row.Tags,
			ServiceID: row.ServiceID, AssetID: row.AssetID, ImageUrl: row.ImageUrl, ImageHash: row.ImageHash,
			ImageSizeBytes: row.ImageSizeBytes, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, ApiKeyName: row.ApiKeyName,
			FollowUpOpen: row.FollowUpOpen,
		}, row.AuthorUsername)
		item.FollowUpCount, item.LastFollowUpAt = row.FollowUpCount, timestamptzPtr(row.LastFollowUpAt)
		items = append(items, item)
	}
	writeData(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

// ===== Crear =====

type createEntryRequest struct {
	EntryType      string     `json:"entryType"`
	Scope          string     `json:"scope"`
	Content        string     `json:"content"`
	Tags           []string   `json:"tags"`
	ServiceID      *uuid.UUID `json:"serviceId,omitempty"`
	AssetID        *uuid.UUID `json:"assetId,omitempty"`
	ImageURL       *string    `json:"imageUrl,omitempty"`
	CreateTicket   bool       `json:"createTicket,omitempty"`
	TicketType     string     `json:"ticketType,omitempty"`
	AssignedTeamID *uuid.UUID `json:"assignedTeamId,omitempty"`
	ClientID       *uuid.UUID `json:"clientId,omitempty"`
	TicketNumber   string     `json:"ticketNumber,omitempty"`
	// Impacto/urgencia del ticket nuevo; si faltan, medium/medium.
	Impact  string `json:"impact,omitempty"`
	Urgency string `json:"urgency,omitempty"`
}

func validEntryType(t string) bool {
	switch db.EntryType(t) {
	case db.EntryTypeOperativa, db.EntryTypeIncidente, db.EntryTypeOfensa:
		return true
	}
	return false
}

const entryScopeHelp = "scope debe ser soc, noc o general"

func validEntryScope(s string) bool {
	switch db.EntryScope(s) {
	case db.EntryScopeSoc, db.EntryScopeNoc, db.EntryScopeGeneral:
		return true
	}
	return false
}

// ===== Leer =====

func (h *EntriesHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-path", "id inválido")
		return
	}
	ctx := r.Context()
	row, err := h.Queries.GetEntry(ctx, id)
	if err != nil || !canSeeEntryScope(ctx, row.Scope) { // de otro ámbito: como si no existiera
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "entrada no encontrada")
		return
	}
	commentRows, err := h.Queries.ListEntryComments(ctx, id)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron cargar los comentarios")
		return
	}
	comments := make([]entryCommentDTO, 0, len(commentRows))
	for _, c := range commentRows {
		comment := entryCommentDTO{ID: c.ID, EntryID: c.EntryID, AuthorUsername: c.AuthorUsername, Comment: c.Comment, IsSystemGenerated: c.IsSystemGenerated,
			GlpiPush: c.GlpiPushState.String, GlpiPushError: textPtr(c.GlpiPushError), Via: textPtr(c.Via)}
		if c.CreatedAt.Valid {
			comment.CreatedAt = c.CreatedAt.Time
		}
		comments = append(comments, comment)
	}
	editRows, err := h.Queries.ListEntryEdits(ctx, id)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo cargar el historial de ediciones")
		return
	}
	edits := make([]entryEditDTO, 0, len(editRows))
	for _, e := range editRows {
		edits = append(edits, entryEditDTO{EditorUsername: e.EditorUsername, BySuperAdmin: e.BySuperAdmin, ContentBefore: e.ContentBefore, CreatedAt: e.CreatedAt.Time})
	}
	viewer, _ := middleware.UserFromContext(ctx)
	editsLeft := max(maxEntryEdits-len(edits), 0)
	if viewer.IsSuperAdmin {
		editsLeft = -1
	}
	canEdit := (row.UserID == viewer.ID || viewer.IsSuperAdmin) && editsLeft != 0 && row.EntryType != db.EntryTypeChecklist
	entry := db.Entry{
		ID: row.ID, UserID: row.UserID, EntryType: row.EntryType, Scope: row.Scope, Content: row.Content, Tags: row.Tags,
		ServiceID: row.ServiceID, AssetID: row.AssetID, ImageUrl: row.ImageUrl, ImageHash: row.ImageHash,
		ImageSizeBytes: row.ImageSizeBytes, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, ApiKeyName: row.ApiKeyName,
		FollowUpOpen: row.FollowUpOpen,
	}
	dto := entryDetailDTO{entryDTO: toEntryDTO(entry, row.AuthorUsername), Comments: comments, Edits: edits, EditsLeft: editsLeft, CanEdit: canEdit,
		FollowUpClosedAt: timestamptzPtr(row.FollowUpClosedAt), FollowUpClosedBy: row.FollowUpClosedByName, FollowUpCloseNote: textPtr(row.FollowUpCloseNote)}
	dto.FollowUpCount = int32(len(comments))
	dto.Checklist = h.entryChecklist(ctx, row)
	dto.GlpiWrite = h.Glpi.WriteReady(ctx)
	h.entryLinks(ctx, &dto, row.TicketID, row.GlpiTicketID)
	writeData(w, http.StatusOK, dto)
}

// entryChecklist: el checklist guardado detrás de una entrada de tipo checklist
// (tags: checklist + inicio|cierre); nil si no se encuentra.
func (h *EntriesHandler) entryChecklist(ctx context.Context, row db.GetEntryRow) *entryChecklistDTO {
	if row.EntryType != db.EntryTypeChecklist || !row.WorkShiftID.Valid || len(row.Tags) < 2 {
		return nil
	}
	check, err := h.Queries.GetShiftCheckForEntry(ctx, db.GetShiftCheckForEntryParams{
		WorkShiftID: uuid.UUID(row.WorkShiftID.Bytes), CheckType: db.ChecklistCheckType(row.Tags[1]), At: row.CreatedAt})
	if err != nil {
		return nil
	}
	services, err := h.Queries.ListShiftCheckServices(ctx, check.ID)
	if err != nil {
		return nil
	}
	out := &entryChecklistDTO{CheckType: string(check.CheckType), HasRedServices: check.HasRedServices, Services: make([]shiftCheckServiceDTO, 0, len(services))}
	for _, s := range services {
		out.Services = append(out.Services, toShiftCheckServiceDTO(s))
	}
	return out
}

// ===== Editar =====

// Lo que no viene no cambia. Para vaciar: tags [], serviceId o assetId null.
type patchEntryRequest struct {
	Scope     *string      `json:"scope,omitempty"`
	Content   *string      `json:"content,omitempty"`
	Tags      []string     `json:"tags,omitempty"`
	ServiceID nullableUUID `json:"serviceId"`
	AssetID   nullableUUID `json:"assetId"`
}

// entryBefore es lo que decía la entrada en los campos que la edición cambió.
func entryBefore(old db.GetEntryRow, now db.Entry) map[string]any {
	before := map[string]any{}
	if old.Content != now.Content {
		before["contentBefore"] = audit.Evidence(old.Content)
	}
	if old.Scope != now.Scope {
		before["scopeBefore"] = string(old.Scope)
	}
	if !slices.Equal(old.Tags, now.Tags) {
		before["tagsBefore"] = old.Tags
	}
	if old.ServiceID != now.ServiceID {
		before["serviceBefore"] = old.ServiceID
	}
	if old.AssetID != now.AssetID {
		before["assetBefore"] = old.AssetID
	}
	return before
}

func (h *EntriesHandler) Patch(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-path", "id inválido")
		return
	}
	ctx := r.Context()
	existing, err := h.Queries.GetEntry(ctx, id)
	if err != nil || !canSeeEntryScope(ctx, existing.Scope) { // de otro ámbito: como si no existiera
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "entrada no encontrada")
		return
	}
	user, _ := middleware.UserFromContext(ctx)
	if existing.EntryType == db.EntryTypeChecklist {
		problemdetails.Write(w, r, http.StatusConflict, "checklist-entry", "una entrada de checklist no se edita")
		return
	}
	if existing.UserID != user.ID && !user.IsSuperAdmin {
		problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "solo el autor o el super admin pueden editar esta entrada")
		return
	}
	var req patchEntryRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	var scope db.NullEntryScope
	if req.Scope != nil {
		if !validEntryScope(*req.Scope) {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", entryScopeHelp)
			return
		}
		scope = db.NullEntryScope{EntryScope: db.EntryScope(*req.Scope), Valid: true}
	}
	entry, err := h.Queries.PatchEntry(ctx, db.PatchEntryParams{
		ID: id, Unlimited: user.IsSuperAdmin, MaxEdits: maxEntryEdits, EditorID: user.ID,
		BySuperAdmin: user.IsSuperAdmin && existing.UserID != user.ID, Scope: scope, Content: nonEmptyText(req.Content), Tags: req.Tags,
		SetService: req.ServiceID.Set, ServiceID: optionalUUID(req.ServiceID.Value), SetAsset: req.AssetID.Set, AssetID: optionalUUID(req.AssetID.Value),
	})
	if errors.Is(err, pgx.ErrNoRows) { // la sentencia no encontró cupo: tope de ediciones alcanzado
		problemdetails.Write(w, r, http.StatusConflict, "edit-limit-reached", "esta entrada ya se editó el máximo de veces (2): te quedan 0 intentos")
		return
	}
	if isForeignKeyViolation(err) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "el servicio o activo indicado no existe")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo actualizar la entrada")
		return
	}
	details := entryBefore(existing, entry)
	details["entryId"] = entry.ID.String()
	h.AuditLog.Log(ctx, "entry.updated", audit.LevelInfo, audit.Success(), details)
	author := existing.AuthorUsername
	if user.ID == existing.UserID {
		author = user.Username
	}
	writeData(w, http.StatusOK, toEntryDTO(entry, author))
}

// ===== Borrar =====

func (h *EntriesHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-path", "id inválido")
		return
	}
	ctx := r.Context()
	existing, err := h.Queries.GetEntry(ctx, id)
	if err != nil || !canSeeEntryScope(ctx, existing.Scope) { // de otro ámbito: como si no existiera
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "entrada no encontrada")
		return
	}
	user, _ := middleware.UserFromContext(ctx)
	if existing.UserID != user.ID && user.Role != "admin" {
		problemdetails.Write(w, r, http.StatusForbidden, "forbidden", "solo el autor o un admin pueden borrar esta entrada")
		return
	}
	deleted, err := h.Queries.DeleteEntry(ctx, id)
	if isImmutableLogRef(err) {
		problemdetails.Write(w, r, http.StatusConflict, "entry-in-escalation-log", "esta entrada es parte del registro de un escalamiento y no se puede borrar")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo borrar la entrada")
		return
	}
	// Borrado real (HU-7g): no queda soft-delete, pero la auditoría sí es
	// inmutable — el snapshot del contenido queda en metadata como evidencia
	// de qué se borró y quién lo hizo.
	h.AuditLog.Log(ctx, "entry.deleted", audit.LevelWarn, audit.Success(), map[string]any{
		"entryId": deleted.ID.String(), "entryType": string(deleted.EntryType), "scope": string(deleted.Scope),
		"contentSnapshot": audit.Evidence(deleted.Content), "tags": deleted.Tags,
	})
	writeNoContent(w)
}

// ===== Reclasificación masiva (admin) =====

type bulkPatchEntriesRequest struct {
	EntryIDs []uuid.UUID `json:"entryIds"`
	Scope    *string     `json:"scope,omitempty"`
	Tags     []string    `json:"tags,omitempty"`
}

func (h *EntriesHandler) BulkPatch(w http.ResponseWriter, r *http.Request) {
	var req bulkPatchEntriesRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	if len(req.EntryIDs) == 0 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "entryIds vacío")
		return
	}
	var scope db.NullEntryScope
	if req.Scope != nil {
		if !validEntryScope(*req.Scope) {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", entryScopeHelp)
			return
		}
		scope = db.NullEntryScope{EntryScope: db.EntryScope(*req.Scope), Valid: true}
	}
	ctx := r.Context()
	before, err := h.Queries.BulkPatchEntries(ctx, db.BulkPatchEntriesParams{Ids: req.EntryIDs, Scope: scope, Tags: req.Tags})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo reclasificar el lote")
		return
	}
	h.AuditLog.Log(ctx, "entry.bulk_patched", audit.LevelInfo, audit.Success(), map[string]any{
		"scope": req.Scope, "tags": req.Tags, "updatedCount": len(before), "before": evidenceJSON(before)})
	writeData(w, http.StatusOK, map[string]any{"updatedCount": len(before)})
}

// ===== Exportar a CSV =====

func (h *EntriesHandler) Export(w http.ResponseWriter, r *http.Request) {
	f, err := parseEntryFilters(r, importLocation(r.Context(), h.Queries))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-query", "from/to deben tener formato YYYY-MM-DD")
		return
	}
	ctx := r.Context()
	rows, err := h.Queries.ListEntriesForExport(ctx, db.ListEntriesForExportParams{
		Scope: f.Scope, AllowedScopes: visibleEntryScopes(ctx), EntryType: f.EntryType, Tag: f.Tag, FromDate: f.FromDate, ToDate: f.ToDate, Q: f.Q, AuthorID: f.AuthorID, ClientID: f.ClientID, FollowUpOpen: f.FollowUpOpen,
	})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo exportar")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="entries.csv"`)
	writer := csv.NewWriter(w)
	_ = writer.Write([]string{"fecha", "autor", "tipo", "ambito", "tags", "contenido"})
	for _, row := range rows {
		createdAt := ""
		if row.CreatedAt.Valid {
			createdAt = row.CreatedAt.Time.Format(time.RFC3339)
		}
		_ = writer.Write(csvCells([]string{createdAt, row.AuthorUsername, string(row.EntryType), string(row.Scope), strings.Join(row.Tags, "|"), row.Content}))
	}
	writer.Flush()
	h.AuditLog.Log(ctx, "entry.export", audit.LevelInfo, audit.Success(), map[string]any{"rows": len(rows)})
}

// ===== Comentarios (HU-7c) =====

type createCommentRequest struct {
	Comment      string `json:"comment"`
	SyncToTicket bool   `json:"syncToTicket"`
	// SyncToGlpi: «También en GLPI», al ticket de GLPI enlazado (10d.2).
	SyncToGlpi bool `json:"syncToGlpi"`
}

func (h *EntriesHandler) AddComment(w http.ResponseWriter, r *http.Request) {
	entryID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-path", "id inválido")
		return
	}
	var req createCommentRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	req.Comment = strings.TrimSpace(req.Comment)
	if req.Comment == "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "comment vacío")
		return
	}
	ctx := r.Context()
	entry, err := h.Queries.GetEntry(ctx, entryID)
	if err != nil || !canSeeEntryScope(ctx, entry.Scope) { // de otro ámbito: como si no existiera
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "entrada no encontrada")
		return
	}
	user, _ := middleware.UserFromContext(ctx)
	if req.SyncToTicket && h.Tickets != nil && !h.Tickets.allowLinkedTicket(w, r, entry.TicketID) {
		return
	}
	comment, err := h.Queries.CreateEntryComment(ctx, db.CreateEntryCommentParams{EntryID: entryID, UserID: user.ID, Comment: req.Comment, IsSystemGenerated: false})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo agregar el comentario")
		return
	}
	if req.SyncToTicket && entry.TicketID.Valid && h.Tickets != nil {
		if err := h.Tickets.AddEntryCommentToTicket(ctx, uuid.UUID(entry.TicketID.Bytes), user, req.Comment, false); err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo sincronizar el comentario con el ticket")
			return
		}
	}
	h.AuditLog.Log(ctx, "entry.comment_added", audit.LevelInfo, audit.Success(), map[string]any{"entryId": entryID.String(), "commentId": comment.ID.String()})
	dto := entryCommentDTO{ID: comment.ID, EntryID: comment.EntryID, AuthorUsername: user.Username, Comment: comment.Comment, IsSystemGenerated: comment.IsSystemGenerated}
	if comment.CreatedAt.Valid {
		dto.CreatedAt = comment.CreatedAt.Time
	}
	if req.SyncToGlpi && h.pushEntryComment(ctx, entry, comment.ID, req.Comment) != "" {
		if push, err := h.Queries.GetEntryCommentPush(ctx, comment.ID); err == nil {
			dto.GlpiPush, dto.GlpiPushError = push.GlpiPushState.String, textPtr(push.GlpiPushError)
		}
	}
	writeData(w, http.StatusCreated, dto)
}

// ===== Seguimiento (10j) =====

type followUpRequest struct {
	Open bool   `json:"open"`
	Note string `json:"note"`
}

// SetFollowUp es PUT /api/entries/{id}/follow-up: cerrar el seguimiento (con
// nota opcional) o ponerla en seguimiento sin agregar uno. Un seguimiento
// nuevo la vuelve a abrir sola.
func (h *EntriesHandler) SetFollowUp(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-path", "id inválido")
		return
	}
	var req followUpRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	note := strings.TrimSpace(req.Note)
	if len([]rune(note)) > 500 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "la nota de cierre admite hasta 500 caracteres")
		return
	}
	ctx := r.Context()
	if !entryVisible(ctx, h.Queries, id) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "entrada no encontrada")
		return
	}
	user, _ := middleware.UserFromContext(ctx)
	row, err := h.Queries.SetEntryFollowUp(ctx, db.SetEntryFollowUpParams{ID: id, Open: req.Open, ClosedBy: pgUUIDOf(user.ID),
		Note: pgtype.Text{String: note, Valid: note != ""}})
	if errors.Is(err, pgx.ErrNoRows) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "entrada no encontrada")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo cambiar el seguimiento")
		return
	}
	event := "entry.follow_up.closed"
	if row.FollowUpOpen {
		event = "entry.follow_up.opened"
	}
	h.AuditLog.Log(ctx, event, audit.LevelInfo, audit.Success(), map[string]any{"entryId": id.String(), "note": note})
	writeData(w, http.StatusOK, map[string]any{"followUpOpen": row.FollowUpOpen, "followUpClosedAt": timestamptzPtr(row.FollowUpClosedAt)})
}

// ===== Imagen simple (versión sin WebP/EXIF, ver spec/00-mapa-mental.md) =====

var allowedImageTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/webp": true, "image/jxl": true}

// sniffImage es DetectContentType más JPEG XL, que Go no conoce: código desnudo (FF 0A) o contenedor ISOBMFF.
func sniffImage(raw []byte) string {
	if bytes.HasPrefix(raw, []byte{0xFF, 0x0A}) || bytes.HasPrefix(raw, []byte("\x00\x00\x00\x0cJXL \x0d\x0a\x87\x0a")) {
		return "image/jxl"
	}
	return http.DetectContentType(raw)
}

type uploadImageResponse struct {
	ImageURL  string `json:"imageUrl"`
	ImageHash string `json:"imageHash"`
	SizeBytes int32  `json:"sizeBytes"`
}

// UploadImage guarda la imagen tal cual se subió (sin conversión a WebP ni
// limpieza de metadatos EXIF — decisión de esta fase, ver
// spec/00-mapa-mental.md) directamente en Postgres (entry_attachments,
// migración 000005: entry_id NULL hasta que POST /api/entries la reclama) —
// nunca en el sistema de archivos local (spec/09-alta-disponibilidad-2-
// nodos.md).
func (h *EntriesHandler) UploadImage(w http.ResponseWriter, r *http.Request) {
	img, ok := readImageUpload(w, r, h.ImageLimiter)
	if !ok {
		return
	}
	raw, mimeType, hash, fileName := img.data, img.mime, img.hash, img.name

	ctx := r.Context()
	attachment, err := h.Queries.CreateOrphanAttachment(ctx, db.CreateOrphanAttachmentParams{
		FileName: fileName, MimeType: mimeType, SizeBytes: int32(len(raw)), FileData: raw, HashSha256: hash,
	})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar la imagen")
		return
	}
	h.AuditLog.Log(ctx, "entry.image_uploaded", audit.LevelInfo, audit.Success(), map[string]any{"attachmentId": attachment.ID.String(), "sizeBytes": attachment.SizeBytes})
	writeData(w, http.StatusCreated, uploadImageResponse{ImageURL: attachmentURL(attachment.ID), ImageHash: attachment.HashSha256, SizeBytes: attachment.SizeBytes})
}

// ServeAttachment es GET /api/attachments/{id} — sirve la imagen esté o no
// todavía reclamada por una entrada (variante mínima de la ruta general
// /api/entries/:id/attachments/:attachmentId del contrato, que es para el
// sistema de evidencias múltiples — fuera de alcance de esta fase).
func (h *EntriesHandler) ServeAttachment(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "adjunto no encontrado")
		return
	}
	attachment, err := h.Queries.GetAttachment(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			problemdetails.Write(w, r, http.StatusNotFound, "not-found", "adjunto no encontrado")
			return
		}
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el adjunto")
		return
	}
	// Ya reclamada, la imagen es de su entrada y se ve con su ámbito. Una sin
	// reclamar (recién pegada en el redactor) solo se conoce por su id.
	if attachment.EntryID.Valid && !entryVisible(r.Context(), h.Queries, uuid.UUID(attachment.EntryID.Bytes)) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "adjunto no encontrado")
		return
	}
	w.Header().Set("Content-Type", attachment.MimeType)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(attachment.FileData)
}

// uploadedImage es una imagen ya validada (tipo real, tamaño, hash).
type uploadedImage struct {
	data []byte
	mime string
	hash string
	name string
}

// readImageUpload lee el campo multipart "image" con los límites de la app
// (5 MB, png/jpg/webp/jxl por el contenido, no por la extensión). Si algo falla
// ya respondió el error y devuelve false. Lo usan la bitácora y los tickets.
func readImageUpload(w http.ResponseWriter, r *http.Request, limiter *ratelimit.APILimiter) (uploadedImage, bool) {
	if u, ok := middleware.UserFromContext(r.Context()); ok && limiter != nil && !limiter.Allow(u.ID.String()) {
		problemdetails.WriteRateLimited(w, r, 3600, "llegaste al máximo de imágenes por día")
		return uploadedImage{}, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxImageBytes+64<<10)
	if err := r.ParseMultipartForm(maxImageBytes); err != nil {
		problemdetails.Write(w, r, http.StatusRequestEntityTooLarge, "payload-too-large", "la imagen supera el límite permitido (5MB)")
		return uploadedImage{}, false
	}
	file, header, err := r.FormFile("image")
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "falta la imagen en el campo 'image'")
		return uploadedImage{}, false
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxImageBytes+1))
	if err != nil || len(raw) > maxImageBytes {
		problemdetails.Write(w, r, http.StatusRequestEntityTooLarge, "payload-too-large", "la imagen supera el límite permitido (5MB)")
		return uploadedImage{}, false
	}
	mimeType := sniffImage(raw)
	if !allowedImageTypes[mimeType] {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "formato no soportado (solo png/jpg/webp/jxl)")
		return uploadedImage{}, false
	}
	sum := sha256.Sum256(raw)
	name := header.Filename
	if name == "" {
		name = "imagen"
	}
	return uploadedImage{data: raw, mime: mimeType, hash: hex.EncodeToString(sum[:]), name: name}, true
}

// Authors: GET /api/entries/authors — quienes escribieron en la Bitácora
// (filtro por autor).
func (h *EntriesHandler) Authors(w http.ResponseWriter, r *http.Request) {
	rows, err := h.Queries.ListEntryAuthors(r.Context())
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer los autores")
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, a := range rows {
		out = append(out, map[string]any{"id": a.ID, "name": a.Name, "username": a.Username})
	}
	writeData(w, http.StatusOK, out)
}
