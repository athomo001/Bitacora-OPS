package handler

import (
	"net/http"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ===== Canales =====

func (h *DirectoryHandler) ListContactChannels(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "id inválido")
		return
	}
	if _, err := h.Queries.GetDirectoryContact(r.Context(), id); err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "contacto no encontrado")
		return
	}
	chans, err := h.Queries.ListChannelsForContacts(r.Context(), []uuid.UUID{id})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer los canales")
		return
	}
	dtos := make([]channelDTO, 0, len(chans))
	for _, c := range chans {
		dtos = append(dtos, h.toChannelDTO(c))
	}
	h.AuditLog.Log(r.Context(), "directory.central.detail.view", audit.LevelInfo, audit.Success(), map[string]any{"contactId": id.String(), "channels": true})
	writeData(w, http.StatusOK, dtos)
}

func (h *DirectoryHandler) AddContactChannel(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "id inválido")
		return
	}
	var req channelInput
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	clean, problem := normalizeChannel(req)
	if problem != "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-channel", problem)
		return
	}
	err = h.inTx(ctx, func(q *db.Queries) error {
		if _, err := q.GetDirectoryContact(ctx, id); err != nil {
			return err
		}
		if err := h.createChannel(ctx, q, id, clean); err != nil {
			return err
		}
		return h.syncPrimaryChannels(ctx, q, id)
	})
	if err != nil {
		h.writeTxError(w, r, err, "no se pudo agregar el canal")
		return
	}
	h.AuditLog.Log(ctx, "directory.channel.create", audit.LevelInfo, audit.Success(), map[string]any{"contactId": id.String(), "channelType": clean.ChannelType})
	dto, _ := h.loadContact(ctx, h.Queries, id)
	writeData(w, http.StatusCreated, dto)
}

func (h *DirectoryHandler) DeleteContactChannel(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err1 := uuid.Parse(r.PathValue("id"))
	channelID, err2 := uuid.Parse(r.PathValue("channelId"))
	if err1 != nil || err2 != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "id inválido")
		return
	}
	err := h.inTx(ctx, func(q *db.Queries) error {
		n, err := q.DeleteContactChannel(ctx, db.DeleteContactChannelParams{ID: channelID, ContactID: pgtype.UUID{Bytes: id, Valid: true}})
		if err != nil {
			return err
		}
		if n == 0 {
			return pgx.ErrNoRows
		}
		return h.syncPrimaryChannels(ctx, q, id)
	})
	if err != nil {
		h.writeTxError(w, r, err, "no se pudo eliminar el canal")
		return
	}
	h.AuditLog.Log(ctx, "directory.channel.delete", audit.LevelInfo, audit.Success(), map[string]any{"contactId": id.String()})
	writeNoContent(w)
}

// Canales de usuarios internos (miembros de equipo que son usuarios, no
// contactos del directorio) — mismo modelo, dueño user_id.

func (h *DirectoryHandler) ListUserChannels(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "id inválido")
		return
	}
	chans, err := h.Queries.ListChannelsForUser(r.Context(), pgtype.UUID{Bytes: id, Valid: true})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer los canales")
		return
	}
	dtos := make([]channelDTO, 0, len(chans))
	for _, c := range chans {
		dtos = append(dtos, h.toChannelDTO(c))
	}
	writeData(w, http.StatusOK, dtos)
}

func (h *DirectoryHandler) AddUserChannel(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "id inválido")
		return
	}
	var req channelInput
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	clean, problem := normalizeChannel(req)
	if problem != "" {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-channel", problem)
		return
	}
	enc, err := h.Crypto.Encrypt(clean.Value)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo cifrar el canal")
		return
	}
	if clean.Preferred {
		if err := h.Queries.ClearPreferredUserChannel(ctx, pgtype.UUID{Bytes: id, Valid: true}); err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo actualizar el canal preferido")
			return
		}
	}
	ch, err := h.Queries.CreateUserChannel(ctx, db.CreateUserChannelParams{
		UserID: pgtype.UUID{Bytes: id, Valid: true}, ChannelType: db.ContactChannelType(clean.ChannelType),
		ValueEncrypted: enc, Label: nonEmptyText(clean.Label), Preferred: clean.Preferred,
	})
	if isForeignKeyViolation(err) {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "usuario no encontrado")
		return
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo crear el canal")
		return
	}
	h.AuditLog.Log(ctx, "user.channel.create", audit.LevelInfo, audit.Success(), map[string]any{"userId": id.String(), "channelType": clean.ChannelType})
	writeData(w, http.StatusCreated, h.toChannelDTO(ch))
}

func (h *DirectoryHandler) DeleteUserChannel(w http.ResponseWriter, r *http.Request) {
	id, err1 := uuid.Parse(r.PathValue("id"))
	channelID, err2 := uuid.Parse(r.PathValue("channelId"))
	if err1 != nil || err2 != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "id inválido")
		return
	}
	n, err := h.Queries.DeleteUserChannel(r.Context(), db.DeleteUserChannelParams{ID: channelID, UserID: pgtype.UUID{Bytes: id, Valid: true}})
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo eliminar el canal")
		return
	}
	if n == 0 {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "canal no encontrado")
		return
	}
	h.AuditLog.Log(r.Context(), "user.channel.delete", audit.LevelInfo, audit.Success(), map[string]any{"userId": id.String(), "channelId": channelID.String()})
	writeNoContent(w)
}
