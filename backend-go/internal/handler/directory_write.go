package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/directory"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type channelInput struct {
	ChannelType string  `json:"channelType"`
	Value       string  `json:"value"`
	Label       *string `json:"label"`
	Preferred   bool    `json:"preferred"`
}

// normalizeChannel valida y limpia un canal; el valor se guarda tal como lo
// escribió el analista (para mostrarlo), el índice se calcula normalizado.
func normalizeChannel(in channelInput) (channelInput, string) {
	in.ChannelType = strings.TrimSpace(in.ChannelType)
	in.Value = directory.Sanitize(in.Value, 180)
	if !channelTypes[in.ChannelType] {
		return in, "channelType debe ser call, whatsapp, sms, email u other"
	}
	if in.Value == "" {
		return in, "el valor del canal no puede estar vacío"
	}
	if in.ChannelType == "email" {
		in.Value = directory.NormalizeEmail(in.Value)
		if !directory.ValidEmail(in.Value) {
			return in, "correo con formato inválido: " + in.Value
		}
	}
	if isPhoneChannel(in.ChannelType) && directory.NormalizePhone(in.Value) == "" {
		return in, "teléfono sin dígitos: " + in.Value
	}
	return in, ""
}

func (h *DirectoryHandler) createChannel(ctx context.Context, q *db.Queries, contactID uuid.UUID, in channelInput) error {
	enc, err := h.Crypto.Encrypt(in.Value)
	if err != nil {
		return err
	}
	if in.Preferred {
		// A lo sumo un canal preferido por contacto (índice único del
		// esquema): es "la" forma preferida de contactarlo, no una por tipo.
		if err := q.ClearPreferredContactChannel(ctx, pgtype.UUID{Bytes: contactID, Valid: true}); err != nil {
			return err
		}
	}
	_, err = q.CreateContactChannel(ctx, db.CreateContactChannelParams{
		ContactID: pgtype.UUID{Bytes: contactID, Valid: true}, ChannelType: db.ContactChannelType(in.ChannelType),
		ValueEncrypted: enc, Label: nonEmptyText(in.Label), Preferred: in.Preferred,
	})
	return err
}

// syncPrimaryChannels recalcula contacts.email/phone (cifrado + índice ciego)
// a partir del canal preferido de cada tipo.
func (h *DirectoryHandler) syncPrimaryChannels(ctx context.Context, q *db.Queries, contactID uuid.UUID) error {
	chans, err := q.ListChannelsForContacts(ctx, []uuid.UUID{contactID})
	if err != nil {
		return err
	}
	params := db.SetContactPrimaryChannelsParams{ID: contactID}
	for _, c := range chans { // ya vienen ordenados: preferidos primero
		value := h.decrypt(pgtype.Text{String: c.ValueEncrypted, Valid: true})
		switch {
		case c.ChannelType == db.ContactChannelTypeEmail && !params.EmailHash.Valid:
			params.EmailEncrypted = pgtype.Text{String: c.ValueEncrypted, Valid: true}
			params.EmailHash = pgtype.Text{String: h.Crypto.BlindIndex(directory.NormalizeEmail(value)), Valid: true}
		case isPhoneChannel(string(c.ChannelType)) && !params.PhoneHash.Valid:
			params.PhoneEncrypted = pgtype.Text{String: c.ValueEncrypted, Valid: true}
			params.PhoneHash = pgtype.Text{String: h.Crypto.BlindIndex(directory.NormalizePhone(value)), Valid: true}
		}
	}
	return q.SetContactPrimaryChannels(ctx, params)
}

// setPrimaryValue implementa los campos de conveniencia email/phone del
// formulario legacy: reemplaza el valor del canal principal de ese tipo, lo
// crea si no existe, o lo borra si llega vacío.
func (h *DirectoryHandler) setPrimaryValue(ctx context.Context, q *db.Queries, contactID uuid.UUID, kind, value string) error {
	chans, err := q.ListChannelsForContacts(ctx, []uuid.UUID{contactID})
	if err != nil {
		return err
	}
	var current *db.ContactChannel
	for i := range chans {
		c := chans[i]
		if (kind == "email" && c.ChannelType == db.ContactChannelTypeEmail) || (kind == "phone" && isPhoneChannel(string(c.ChannelType))) {
			current = &c
			break
		}
	}
	if strings.TrimSpace(value) == "" {
		if current != nil {
			_, err = q.DeleteContactChannel(ctx, db.DeleteContactChannelParams{ID: current.ID, ContactID: pgtype.UUID{Bytes: contactID, Valid: true}})
		}
		return err
	}
	channelType := "email"
	if kind == "phone" {
		channelType = "call"
		if current != nil {
			channelType = string(current.ChannelType)
		}
	}
	in, problem := normalizeChannel(channelInput{ChannelType: channelType, Value: value, Preferred: len(chans) == 0})
	if problem != "" {
		return errors.New(problem)
	}
	if current == nil {
		return h.createChannel(ctx, q, contactID, in)
	}
	enc, err := h.Crypto.Encrypt(in.Value)
	if err != nil {
		return err
	}
	return q.UpdateChannelValue(ctx, db.UpdateChannelValueParams{ID: current.ID, ValueEncrypted: enc})
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// hasChannelValue dice si el contacto ya tiene un canal del MISMO tipo con el
// mismo valor normalizado. Llamada y WhatsApp al mismo número son canales
// distintos (se puede llamar sin WhatsApp y viceversa), así que no se funden.
func (h *DirectoryHandler) hasChannelValue(ctx context.Context, q *db.Queries, contactID uuid.UUID, in channelInput) (bool, error) {
	chans, err := q.ListChannelsForContacts(ctx, []uuid.UUID{contactID})
	if err != nil {
		return false, err
	}
	for _, c := range chans {
		if string(c.ChannelType) != in.ChannelType {
			continue
		}
		value := h.decrypt(pgtype.Text{String: c.ValueEncrypted, Valid: true})
		if (in.ChannelType == "email" && directory.NormalizeEmail(value) == in.Value) ||
			(isPhoneChannel(in.ChannelType) && directory.NormalizePhone(value) == directory.NormalizePhone(in.Value)) {
			return true, nil
		}
	}
	return false, nil
}

type contactInput struct {
	OrganizationID *uuid.UUID     `json:"organizationId"`
	Name           *string        `json:"name"`
	Position       *string        `json:"position"`
	Specialty      *string        `json:"specialty"`
	Scope          *string        `json:"scope"`
	Kind           *string        `json:"kind"`
	IsFavorite     *bool          `json:"isFavorite"`
	Notes          *string        `json:"notes"`
	Email          *string        `json:"email"`
	Phone          *string        `json:"phone"`
	Channels       []channelInput `json:"channels"`
}

func sanitizedPtr(s *string, max int) *string {
	if s == nil {
		return nil
	}
	v := directory.Sanitize(*s, max)
	return &v
}

// validationError distingue un error de datos (400) de un error interno (500)
// dentro de una transacción.
type validationError struct{ msg string }

func (e validationError) Error() string { return e.msg }

func (h *DirectoryHandler) inTx(ctx context.Context, fn func(q *db.Queries) error) error {
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := fn(db.New(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (h *DirectoryHandler) writeTxError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	var ve validationError
	switch {
	case errors.As(err, &ve):
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", ve.msg)
	case errors.Is(err, pgx.ErrNoRows):
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "no encontrado")
	default:
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", fallback)
	}
}

// Create es POST /api/directory (capacidad directory:write).
func (h *DirectoryHandler) Create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req contactInput
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	name := sanitizedPtr(req.Name, 120)
	if name == nil || *name == "" || req.OrganizationID == nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "organizationId y name son obligatorios")
		return
	}
	scope := "external"
	if req.Scope != nil && *req.Scope == "internal" {
		scope = "internal"
	}
	kind := "person"
	if req.Kind != nil {
		if !validContactKind(*req.Kind) {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "kind debe ser person o list")
			return
		}
		kind = *req.Kind
	}

	var contactID uuid.UUID
	err := h.inTx(ctx, func(q *db.Queries) error {
		if _, err := q.GetOrganization(ctx, *req.OrganizationID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return validationError{"la organización indicada no existe"}
			}
			return err
		}
		var err error
		contactID, err = q.CreateContact(ctx, db.CreateContactParams{
			OrganizationID: *req.OrganizationID, Name: *name, Position: nonEmptyText(sanitizedPtr(req.Position, 120)),
			Specialty: nonEmptyText(sanitizedPtr(req.Specialty, 120)), Scope: db.ContactScope(scope), Source: db.ContactSourceManual,
			IsFavorite: req.IsFavorite != nil && *req.IsFavorite, Notes: nonEmptyText(req.Notes), Kind: kind,
		})
		if err != nil {
			return err
		}
		for _, in := range req.Channels {
			clean, problem := normalizeChannel(in)
			if problem != "" {
				return validationError{problem}
			}
			if err := h.createChannel(ctx, q, contactID, clean); err != nil {
				return err
			}
		}
		// Los campos de conveniencia email/phone (formulario legacy) se
		// agregan como canales propios; en el alta nunca reemplazan un canal
		// enviado en channels (ej. phone + un WhatsApp distinto = 2 canales).
		for _, extra := range []channelInput{{ChannelType: "email", Value: deref(req.Email)}, {ChannelType: "call", Value: deref(req.Phone)}} {
			if strings.TrimSpace(extra.Value) == "" {
				continue
			}
			clean, problem := normalizeChannel(extra)
			if problem != "" {
				return validationError{problem}
			}
			dup, err := h.hasChannelValue(ctx, q, contactID, clean)
			if err != nil {
				return err
			}
			if !dup {
				// Si no mandaron channels explícitos, el preferido es el
				// teléfono (lo primero que se usa al escalar); sin teléfono,
				// el correo. Con channels explícitos, deciden ellos.
				noExplicitChannels := len(req.Channels) == 0
				hasPhone := strings.TrimSpace(deref(req.Phone)) != ""
				clean.Preferred = noExplicitChannels && (extra.ChannelType == "call" || !hasPhone)
				if err := h.createChannel(ctx, q, contactID, clean); err != nil {
					return err
				}
			}
		}
		return h.syncPrimaryChannels(ctx, q, contactID)
	})
	if err != nil {
		h.writeTxError(w, r, err, "no se pudo crear el contacto")
		return
	}
	dto, err := h.loadContact(ctx, h.Queries, contactID)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "contacto creado pero no se pudo leer")
		return
	}
	// Sin PII en la auditoría (el legacy registraba correo y teléfono en claro).
	h.AuditLog.Log(ctx, "directory.contact.create", audit.LevelInfo, audit.Success(), map[string]any{"contactId": contactID.String(), "organizationId": dto.OrganizationID.String()})
	writeData(w, http.StatusCreated, dto)
}

// Update es PUT /api/directory/:id (capacidad directory:write). Campos
// parciales. Un contacto sincronizado desde Usuarios (source=user_sync) solo
// admite teléfono, organización, ámbito y favorito — misma regla del legacy.
func (h *DirectoryHandler) Update(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "id inválido")
		return
	}
	var req contactInput
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	err = h.inTx(ctx, func(q *db.Queries) error {
		current, err := q.GetDirectoryContact(ctx, id)
		if err != nil {
			return err
		}
		if current.Source == db.ContactSourceUserSync {
			req.Name, req.Email, req.Position, req.Specialty, req.Notes, req.Kind = nil, nil, nil, nil, nil, nil
		}
		name := sanitizedPtr(req.Name, 120)
		if name != nil && *name == "" {
			return validationError{"el nombre no puede quedar vacío"}
		}
		params := db.UpdateContactParams{
			ID: id, OrganizationID: optionalUUID(req.OrganizationID), Name: nonEmptyText(name),
			Position: nonEmptyText(sanitizedPtr(req.Position, 120)), Specialty: nonEmptyText(sanitizedPtr(req.Specialty, 120)),
			IsFavorite: optionalBool(req.IsFavorite), Notes: nonEmptyText(req.Notes),
		}
		if req.Scope != nil {
			if *req.Scope != "internal" && *req.Scope != "external" {
				return validationError{"scope debe ser internal o external"}
			}
			params.Scope = db.NullContactScope{ContactScope: db.ContactScope(*req.Scope), Valid: true}
		}
		if req.Kind != nil {
			if !validContactKind(*req.Kind) {
				return validationError{"kind debe ser person o list"}
			}
			params.Kind = pgtype.Text{String: *req.Kind, Valid: true}
		}
		if _, err := q.UpdateContact(ctx, params); err != nil {
			if isForeignKeyViolation(err) {
				return validationError{"la organización indicada no existe"}
			}
			return err
		}
		for kind, value := range map[string]*string{"email": req.Email, "phone": req.Phone} {
			if value != nil {
				if err := h.setPrimaryValue(ctx, q, id, kind, *value); err != nil {
					return validationError{err.Error()}
				}
			}
		}
		return h.syncPrimaryChannels(ctx, q, id)
	})
	if err != nil {
		h.writeTxError(w, r, err, "no se pudo actualizar el contacto")
		return
	}
	dto, err := h.loadContact(ctx, h.Queries, id)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el contacto")
		return
	}
	h.AuditLog.Log(ctx, "directory.contact.update", audit.LevelInfo, audit.Success(), map[string]any{"contactId": id.String()})
	writeData(w, http.StatusOK, dto)
}

// Delete es DELETE /api/directory/:id (admin o capacidad directory:delete).
// Borrado lógico. Los sincronizados desde Usuarios no se borran desde acá.
func (h *DirectoryHandler) Delete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "id inválido")
		return
	}
	current, err := h.Queries.GetDirectoryContact(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !current.Active) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "contacto no encontrado")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el contacto")
		return
	}
	if current.Source == db.ContactSourceUserSync {
		problemdetails.Write(w, r, http.StatusForbidden, "user-synced-contact", "los contactos sincronizados desde Usuarios no se eliminan desde el directorio")
		return
	}
	if _, err := h.Queries.SoftDeleteContact(ctx, id); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo eliminar el contacto")
		return
	}
	h.AuditLog.Log(ctx, "directory.contact.delete", audit.LevelWarn, audit.Success(), map[string]any{"contactId": id.String(), "name": current.Name})
	writeNoContent(w)
}

// validContactKind: una persona o una lista de correo (el Tipo del legacy).
func validContactKind(k string) bool { return k == "person" || k == "list" }

func contactKindOf(list bool) string {
	if list {
		return "list"
	}
	return "person"
}
