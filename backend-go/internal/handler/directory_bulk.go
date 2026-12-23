package handler

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
)

// maxBulkContacts: tope por llamada, para que una selección enorme no tarde ni bloquee.
const maxBulkContacts = 500

type bulkContactsRequest struct {
	IDs []uuid.UUID `json:"ids"`
	// Solo para bulk-update; lo que no se manda no cambia.
	OrganizationID *uuid.UUID `json:"organizationId"`
	Scope          *string    `json:"scope"`
	Kind           *string    `json:"kind"`
}

func (h *DirectoryHandler) readBulk(w http.ResponseWriter, r *http.Request) (bulkContactsRequest, bool) {
	var req bulkContactsRequest
	if err := decodeJSON(w, r, &req); err != nil || len(req.IDs) == 0 || len(req.IDs) > maxBulkContacts {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "ids: entre 1 y 500 contactos")
		return req, false
	}
	return req, true
}

// BulkDelete es POST /api/directory/bulk-delete (capacidad directory:delete): borrado lógico de
// varios contactos. Devuelve cuántos se borraron y cuántos se saltaron (ya borrados o sincronizados
// desde Usuarios).
func (h *DirectoryHandler) BulkDelete(w http.ResponseWriter, r *http.Request) {
	req, ok := h.readBulk(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	n, err := h.Queries.BulkSoftDeleteContacts(ctx, req.IDs)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron eliminar los contactos")
		return
	}
	h.AuditLog.Log(ctx, "directory.contact.bulk_delete", audit.LevelWarn, audit.Success(), map[string]any{"requested": len(req.IDs), "deleted": n})
	writeData(w, http.StatusOK, map[string]int{"requested": len(req.IDs), "changed": int(n), "skipped": len(req.IDs) - int(n)})
}

// BulkUpdate es POST /api/directory/bulk-update (capacidad directory:write): mueve de organización
// y/o cambia el ámbito (internal | external) o el tipo (person | list) de varios contactos.
func (h *DirectoryHandler) BulkUpdate(w http.ResponseWriter, r *http.Request) {
	req, ok := h.readBulk(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	p := db.BulkUpdateContactsParams{Ids: req.IDs}
	if req.Scope != nil {
		if *req.Scope != "internal" && *req.Scope != "external" {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "scope: internal o external")
			return
		}
		p.Scope = db.NullContactScope{ContactScope: db.ContactScope(*req.Scope), Valid: true}
	}
	if req.OrganizationID != nil {
		if _, err := h.Queries.GetOrganization(ctx, *req.OrganizationID); err != nil {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "la organización no existe")
			return
		}
		p.OrganizationID = pgtype.UUID{Bytes: *req.OrganizationID, Valid: true}
	}
	if req.Kind != nil {
		if !validContactKind(*req.Kind) {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "kind debe ser person o list")
			return
		}
		p.Kind = pgtype.Text{String: *req.Kind, Valid: true}
	}
	if !p.OrganizationID.Valid && !p.Scope.Valid && !p.Kind.Valid {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "indica organizationId, scope o kind")
		return
	}
	n, err := h.Queries.BulkUpdateContacts(ctx, p)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron actualizar los contactos")
		return
	}
	h.AuditLog.Log(ctx, "directory.contact.bulk_update", audit.LevelWarn, audit.Success(), map[string]any{"requested": len(req.IDs), "updated": n, "organizationId": req.OrganizationID, "scope": req.Scope, "kind": req.Kind})
	writeData(w, http.StatusOK, map[string]int{"requested": len(req.IDs), "changed": int(n), "skipped": len(req.IDs) - int(n)})
}
