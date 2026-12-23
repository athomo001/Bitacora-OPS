package handler

import (
	"context"
	"encoding/csv"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/crypto"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/directory"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DirectoryHandler cubre /api/directory/* y /api/contacts/:id/channels,
// /api/users/:id/channels (spec/04-contratos-api.md "Directorio Global de
// Contactos", HU-DIR-1/2). Portado de directoryContactController.js del
// legacy; los permisos por capacidad los pone main.go (RequireCapability).
//
// Modelo: los canales (contact_channels) son la fuente de verdad de cómo
// contactar a alguien; contacts.email/phone guardan la copia cifrada e
// indexada del canal preferido de cada tipo, para listar y buscar sin
// recorrer canales (ver syncPrimaryChannels).
type DirectoryHandler struct {
	Pool     *pgxpool.Pool
	Queries  *db.Queries
	Crypto   *crypto.Box
	AuditLog *audit.Logger
}

const (
	maxDirectoryQueryLength = 64 // mismo tope que el legacy
	defaultDirectoryPage    = 50
	maxDirectoryPage        = 500
	searchLimit             = 20
	maxCSVBytes             = 2 << 20 // 2MB, mismo tope que multer en el legacy
)

var channelTypes = map[string]bool{"call": true, "whatsapp": true, "sms": true, "email": true, "other": true}

// isPhoneChannel: tipos cuyo valor es un número (el preferido de estos alimenta contacts.phone).
func isPhoneChannel(t string) bool { return t == "call" || t == "whatsapp" || t == "sms" }

type channelDTO struct {
	ID          uuid.UUID `json:"id"`
	ChannelType string    `json:"channelType"`
	Value       string    `json:"value"`
	Label       *string   `json:"label,omitempty"`
	Preferred   bool      `json:"preferred"`
}

type contactDTO struct {
	ID               uuid.UUID    `json:"id"`
	OrganizationID   uuid.UUID    `json:"organizationId"`
	OrganizationName string       `json:"organizationName"`
	OrganizationType string       `json:"organizationType"`
	Name             string       `json:"name"`
	Position         *string      `json:"position,omitempty"`
	Specialty        *string      `json:"specialty,omitempty"`
	Scope            string       `json:"scope"`
	// Kind: "person" o "list" (lista de correo), como el Tipo del legacy.
	Kind             string       `json:"kind"`
	Source           string       `json:"source"`
	IsFavorite       bool         `json:"isFavorite"`
	Email            string       `json:"email"`
	Phone            string       `json:"phone"`
	Notes            *string      `json:"notes,omitempty"`
	Active           bool         `json:"active"`
	CreatedAt        time.Time    `json:"createdAt"`
	UpdatedAt        time.Time    `json:"updatedAt"`
	Channels         []channelDTO `json:"channels"`
}

// contactRow unifica ListDirectoryRow y GetDirectoryContactRow (mismas
// columnas, tipos distintos generados por sqlc).
type contactRow struct {
	ID               uuid.UUID
	OrganizationID   uuid.UUID
	OrganizationName string
	OrganizationType string
	Name             string
	Position         pgtype.Text
	Specialty        pgtype.Text
	Scope            db.ContactScope
	Source           db.ContactSource
	IsFavorite       bool
	EmailEncrypted   pgtype.Text
	PhoneEncrypted   pgtype.Text
	Notes            pgtype.Text
	Active           bool
	CreatedAt        pgtype.Timestamptz
	UpdatedAt        pgtype.Timestamptz
	Kind             string
}

func fromListRow(c db.ListDirectoryRow) contactRow {
	return contactRow{c.ID, c.OrganizationID, c.OrganizationName, c.OrganizationType, c.Name, c.Position, c.Specialty,
		c.Scope, c.Source, c.IsFavorite, c.EmailEncrypted, c.PhoneEncrypted, c.Notes, c.Active, c.CreatedAt, c.UpdatedAt, c.Kind}
}

func fromGetRow(c db.GetDirectoryContactRow) contactRow {
	return contactRow{c.ID, c.OrganizationID, c.OrganizationName, c.OrganizationType, c.Name, c.Position, c.Specialty,
		c.Scope, c.Source, c.IsFavorite, c.EmailEncrypted, c.PhoneEncrypted, c.Notes, c.Active, c.CreatedAt, c.UpdatedAt, c.Kind}
}

func (h *DirectoryHandler) decrypt(t pgtype.Text) string {
	if !t.Valid || t.String == "" {
		return ""
	}
	plain, err := h.Crypto.Decrypt(t.String)
	if err != nil {
		return "" // un dato ilegible no debe tumbar el listado completo
	}
	return plain
}

func (h *DirectoryHandler) toChannelDTO(c db.ContactChannel) channelDTO {
	return channelDTO{ID: c.ID, ChannelType: string(c.ChannelType), Value: h.decrypt(pgtype.Text{String: c.ValueEncrypted, Valid: true}), Label: textPtr(c.Label), Preferred: c.Preferred}
}

func (h *DirectoryHandler) toContactDTO(c contactRow, channels []db.ContactChannel) contactDTO {
	dto := contactDTO{
		ID: c.ID, OrganizationID: c.OrganizationID, OrganizationName: c.OrganizationName, OrganizationType: c.OrganizationType,
		Name: c.Name, Position: textPtr(c.Position), Specialty: textPtr(c.Specialty), Scope: string(c.Scope), Kind: c.Kind, Source: string(c.Source),
		IsFavorite: c.IsFavorite, Email: h.decrypt(c.EmailEncrypted), Phone: h.decrypt(c.PhoneEncrypted), Notes: textPtr(c.Notes),
		Active: c.Active, CreatedAt: c.CreatedAt.Time, UpdatedAt: c.UpdatedAt.Time, Channels: []channelDTO{},
	}
	for _, ch := range channels {
		dto.Channels = append(dto.Channels, h.toChannelDTO(ch))
	}
	return dto
}

// withChannels carga los canales de todos los contactos de una página en una sola query.
func (h *DirectoryHandler) withChannels(ctx context.Context, q *db.Queries, rows []contactRow) ([]contactDTO, error) {
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	byContact := map[uuid.UUID][]db.ContactChannel{}
	if len(ids) > 0 {
		chans, err := q.ListChannelsForContacts(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, c := range chans {
			if c.ContactID.Valid {
				id := uuid.UUID(c.ContactID.Bytes)
				byContact[id] = append(byContact[id], c)
			}
		}
	}
	dtos := make([]contactDTO, 0, len(rows))
	for _, r := range rows {
		dtos = append(dtos, h.toContactDTO(r, byContact[r.ID]))
	}
	return dtos, nil
}

// searchFilter arma el texto (para ILIKE) y los índices ciegos (para igualdad
// exacta sobre correo/teléfono cifrados) de una búsqueda libre — la misma
// estrategia del legacy (regex en nombre/empresa, sha256 en correo/fono).
func (h *DirectoryHandler) searchFilter(raw string) (q, emailHash, phoneHash pgtype.Text) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return
	}
	q = pgtype.Text{String: escapeLike(raw), Valid: true}
	if strings.Contains(raw, "@") {
		emailHash = pgtype.Text{String: h.Crypto.BlindIndex(directory.NormalizeEmail(raw)), Valid: true}
	}
	if directory.LooksLikePhone(raw) {
		phoneHash = pgtype.Text{String: h.Crypto.BlindIndex(directory.NormalizePhone(raw)), Valid: true}
	}
	return
}

// List es GET /api/directory — convención global {data, meta{page,pageSize,total}}.
func (h *DirectoryHandler) List(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	qs := r.URL.Query()
	f, bad := h.parseDirectoryFilter(qs)
	if bad != "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-parameter", bad)
		return
	}
	page := parsePositiveInt(qs.Get("page"), 1)
	pageSize := parsePositiveInt(qs.Get("pageSize"), defaultDirectoryPage)
	if pageSize > maxDirectoryPage {
		pageSize = maxDirectoryPage
	}
	f.PageSize, f.PageOffset = int32(pageSize), int32((page-1)*pageSize)
	q := f.Q

	rows, err := h.Queries.ListDirectory(ctx, f)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo listar el directorio")
		return
	}
	total, err := h.Queries.CountDirectory(ctx, db.CountDirectoryParams{
		Active: f.Active, OrganizationID: f.OrganizationID, Scope: f.Scope, Specialty: f.Specialty, Favorite: f.Favorite,
		Q: f.Q, QEmailHash: f.QEmailHash, QPhoneHash: f.QPhoneHash,
	})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo contar el directorio")
		return
	}
	crow := make([]contactRow, 0, len(rows))
	for _, c := range rows {
		crow = append(crow, fromListRow(c))
	}
	dtos, err := h.withChannels(ctx, h.Queries, crow)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer los canales")
		return
	}
	// Lectura de PII auditada como en el legacy (directory.central.list.view).
	// No se guarda lo buscado: puede ser un teléfono o un correo.
	h.AuditLog.Log(ctx, "directory.central.list.view", audit.LevelInfo, audit.Success(), map[string]any{
		"hasQuery": q.Valid, "page": page, "results": len(dtos), "total": total,
	})
	writeDataMeta(w, http.StatusOK, dtos, map[string]any{"page": page, "pageSize": pageSize, "total": total})
}

// parseDirectoryFilter lee los filtros del listado (los mismos del CSV).
func (h *DirectoryHandler) parseDirectoryFilter(qs url.Values) (db.ListDirectoryParams, string) {
	if len([]rune(qs.Get("q"))) > maxDirectoryQueryLength {
		return db.ListDirectoryParams{}, "q no puede superar 64 caracteres"
	}
	orgID, err := queryUUID(qs.Get("organizationId"))
	if err != nil {
		return db.ListDirectoryParams{}, "organizationId inválido"
	}
	var scope db.NullContactScope
	if s := qs.Get("scope"); s != "" {
		if s != "internal" && s != "external" {
			return db.ListDirectoryParams{}, "scope debe ser internal o external"
		}
		scope = db.NullContactScope{ContactScope: db.ContactScope(s), Valid: true}
	}
	q, emailHash, phoneHash := h.searchFilter(qs.Get("q"))
	specialty := queryText(qs.Get("specialty"))
	if specialty.Valid {
		specialty.String = escapeLike(specialty.String)
	}
	return db.ListDirectoryParams{
		Active: qs.Get("active") != "false", OrganizationID: orgID, Scope: scope, Specialty: specialty, Favorite: queryBool(qs.Get("favorite")),
		Q: q, QEmailHash: emailHash, QPhoneHash: phoneHash,
	}, ""
}

// Export: GET /api/directory/export — el directorio (con los filtros de la
// pantalla) en CSV con las columnas de la plantilla de importación, así el
// archivo vuelve a entrar tal cual (legacy: /escalation/admin/contacts/export-csv).
func (h *DirectoryHandler) Export(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	f, bad := h.parseDirectoryFilter(r.URL.Query())
	if bad != "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-parameter", bad)
		return
	}
	var all []contactDTO
	for f.PageSize, f.PageOffset = maxDirectoryPage, 0; ; f.PageOffset += maxDirectoryPage {
		rows, err := h.Queries.ListDirectory(ctx, f)
		if err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo exportar el directorio")
			return
		}
		crow := make([]contactRow, 0, len(rows))
		for _, c := range rows {
			crow = append(crow, fromListRow(c))
		}
		dtos, err := h.withChannels(ctx, h.Queries, crow)
		if err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer los canales")
			return
		}
		all = append(all, dtos...)
		if len(rows) < maxDirectoryPage {
			break
		}
	}
	// Sacar datos personales en bloque queda auditado (no se guarda lo buscado).
	h.AuditLog.Log(ctx, "directory.central.export", audit.LevelInfo, audit.Success(), map[string]any{"hasQuery": f.Q.Valid, "rows": len(all)})

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="contactos.csv"`)
	_, _ = w.Write([]byte("\xef\xbb\xbf")) // BOM: Excel abre bien los acentos
	writer := csv.NewWriter(w)
	_ = writer.Write([]string{"Nombre", "Correo", "Teléfono", "Empresa", "Cargo", "Especialidad", "Ámbito", "Favorito", "Tipo"})
	for _, c := range all {
		scope, fav := "Externo", "no"
		if c.Scope == "internal" {
			scope = "Interno"
		}
		if c.IsFavorite {
			fav = "sí"
		}
		kind := "Persona"
		if c.Kind == "list" {
			kind = "Lista"
		}
		_ = writer.Write([]string{csvCell(c.Name), csvCell(c.Email), csvCell(c.Phone), csvCell(c.OrganizationName),
			csvCell(deref(c.Position)), csvCell(deref(c.Specialty)), scope, fav, kind})
	}
	writer.Flush()
}

// csvCell evita que Excel tome un valor como fórmula (=, +, -, @ al inicio).
func csvCell(v string) string {
	if strings.Trim(v, "+-0123456789 ().,") == "" {
		return v // un teléfono ("+56 9 1234 5678") o una coordenada ("-33.44") quedan tal cual
	}
	if strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

// csvCells aplica csvCell a una fila (sobre una copia: no toca la original).
func csvCells(row []string) []string {
	out := make([]string, len(row))
	for i, v := range row {
		out[i] = csvCell(v)
	}
	return out
}

// Search es el typeahead GET /api/directory/search?q= (máx 20, favoritos primero).
func (h *DirectoryHandler) Search(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	raw := strings.TrimSpace(r.URL.Query().Get("q"))
	if raw == "" {
		writeData(w, http.StatusOK, []contactDTO{})
		return
	}
	if len([]rune(raw)) > maxDirectoryQueryLength {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-parameter", "q no puede superar 64 caracteres")
		return
	}
	q, emailHash, phoneHash := h.searchFilter(raw)
	rows, err := h.Queries.ListDirectory(ctx, db.ListDirectoryParams{Active: true, Q: q, QEmailHash: emailHash, QPhoneHash: phoneHash, PageSize: searchLimit})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo buscar en el directorio")
		return
	}
	crow := make([]contactRow, 0, len(rows))
	for _, c := range rows {
		crow = append(crow, fromListRow(c))
	}
	dtos, err := h.withChannels(ctx, h.Queries, crow)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer los canales")
		return
	}
	h.AuditLog.Log(ctx, "directory.central.list.view", audit.LevelInfo, audit.Success(), map[string]any{"hasQuery": true, "results": len(dtos), "typeahead": true})
	writeData(w, http.StatusOK, dtos)
}

func (h *DirectoryHandler) loadContact(ctx context.Context, q *db.Queries, id uuid.UUID) (contactDTO, error) {
	c, err := q.GetDirectoryContact(ctx, id)
	if err != nil {
		return contactDTO{}, err
	}
	dtos, err := h.withChannels(ctx, q, []contactRow{fromGetRow(c)})
	if err != nil {
		return contactDTO{}, err
	}
	return dtos[0], nil
}

func (h *DirectoryHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "id inválido")
		return
	}
	dto, err := h.loadContact(r.Context(), h.Queries, id)
	if errors.Is(err, pgx.ErrNoRows) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "contacto no encontrado")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el contacto")
		return
	}
	h.AuditLog.Log(r.Context(), "directory.central.detail.view", audit.LevelInfo, audit.Success(), map[string]any{"contactId": id.String()})
	writeData(w, http.StatusOK, dto)
}
