package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// ===== Historial =====

// AddEvent es POST /api/inventory/{id}/events: «Registrar trabajo».
func (h *InventoryHandler) AddEvent(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	acc, ok := h.access(w, r)
	if !ok {
		return
	}
	a, areas, ok := h.loadAssetFor(w, r, acc)
	if !ok {
		return
	}
	if !acc.canWork(a.AreaID, areas) {
		problemdetails.Write(w, r, http.StatusForbidden, "area-not-member", "solo anotan trabajos el departamento dueño, las áreas responsables o un administrador")
		return
	}
	var req struct {
		Description string     `json:"description"`
		HappenedAt  *time.Time `json:"happenedAt"`
		TicketID    *uuid.UUID `json:"ticketId"`
	}
	if err := decodeJSON(w, r, &req); err != nil || strings.TrimSpace(req.Description) == "" || len([]rune(req.Description)) > 2000 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "describe el trabajo (hasta 2000 caracteres)")
		return
	}
	when := time.Now()
	if req.HappenedAt != nil {
		when = *req.HappenedAt
	}
	if when.After(time.Now().Add(time.Hour)) {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "la fecha del trabajo no puede ser futura")
		return
	}
	if err := h.Queries.AddAssetEvent(ctx, db.AddAssetEventParams{AssetID: a.ID, Kind: "work", Description: strings.TrimSpace(req.Description), HappenedAt: pgtype.Timestamptz{Time: when, Valid: true}, UserID: userUUID(ctx), TicketID: optionalUUID(req.TicketID)}); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo anotar el trabajo")
		return
	}
	h.AuditLog.Log(ctx, "inventory.asset.work", audit.LevelInfo, audit.Success(), map[string]any{"assetId": a.ID.String()})
	h.reload(w, r, a.ID, acc)
}

// ===== Baja: desactivar, borrar y solicitudes =====

// SetActive es POST /api/inventory/{id}/active {active}: admin o jefatura del área dueña.
func (h *InventoryHandler) SetActive(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	acc, ok := h.access(w, r)
	if !ok {
		return
	}
	a, _, ok := h.loadAssetFor(w, r, acc)
	if !ok {
		return
	}
	if !acc.canDecide(a.AreaID) {
		problemdetails.Write(w, r, http.StatusForbidden, "not-decider", "desactiva el administrador o la jefatura del área dueña; tú puedes enviar una solicitud")
		return
	}
	var req struct {
		Active bool   `json:"active"`
		Reason string `json:"reason"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	if err := h.setActive(ctx, a.ID, req.Active, strings.TrimSpace(req.Reason)); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo cambiar el estado")
		return
	}
	h.reload(w, r, a.ID, acc)
}

func (h *InventoryHandler) setActive(ctx context.Context, id uuid.UUID, active bool, reason string) error {
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = applyActive(ctx, h.Queries.WithTx(tx), id, active, reason); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	h.auditActive(ctx, id, active, reason)
	return nil
}

// applyActive cambia el estado del equipo y deja el evento en su historial,
// dentro de la transacción de q.
func applyActive(ctx context.Context, q *db.Queries, id uuid.UUID, active bool, reason string) error {
	kind, text := activeKind(active)
	if reason != "" {
		text += ": " + reason
	}
	if err := q.SetAssetActive(ctx, db.SetAssetActiveParams{ID: id, Active: active}); err != nil {
		return err
	}
	return q.AddAssetEvent(ctx, db.AddAssetEventParams{AssetID: id, Kind: kind, Description: text + ".", HappenedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true}, UserID: userUUID(ctx)})
}

func activeKind(active bool) (kind, text string) {
	if active {
		return "reactivated", "Reactivado"
	}
	return "deactivated", "Dado de baja"
}

func (h *InventoryHandler) auditActive(ctx context.Context, id uuid.UUID, active bool, reason string) {
	kind, _ := activeKind(active)
	h.AuditLog.Log(ctx, "inventory.asset."+kind, audit.LevelInfo, audit.Success(), map[string]any{"assetId": id.String(), "reason": reason})
}

// errAssetInUse: el equipo tiene registros (bitácora, escalamiento) que no se pueden perder.
var errAssetInUse = errors.New("equipo en uso")

func (h *InventoryHandler) deleteAsset(ctx context.Context, id uuid.UUID, code string) error {
	if err := h.Queries.DeleteAsset(ctx, id); err != nil {
		if isFKViolation(err) {
			return errAssetInUse
		}
		return err
	}
	h.AuditLog.Log(ctx, "inventory.asset.delete", audit.LevelWarn, audit.Success(), map[string]any{"assetId": id.String(), "code": code})
	return nil
}

// Delete es DELETE /api/inventory/{id}: admin o jefatura del área dueña.
func (h *InventoryHandler) Delete(w http.ResponseWriter, r *http.Request) {
	acc, ok := h.access(w, r)
	if !ok {
		return
	}
	a, _, ok := h.loadAssetFor(w, r, acc)
	if !ok {
		return
	}
	if !acc.canDecide(a.AreaID) {
		problemdetails.Write(w, r, http.StatusForbidden, "not-decider", "borra el administrador o la jefatura del área dueña; tú puedes enviar una solicitud")
		return
	}
	switch err := h.deleteAsset(r.Context(), a.ID, a.Code); {
	case errors.Is(err, errAssetInUse):
		problemdetails.Write(w, r, http.StatusConflict, "asset-in-use", "el equipo tiene registros en la bitácora o en escalamiento: desactívalo en vez de borrarlo")
	case err != nil:
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo borrar el equipo")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// Request es POST /api/inventory/{id}/requests {action: deactivate|delete, reason}.
func (h *InventoryHandler) Request(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	acc, ok := h.access(w, r)
	if !ok {
		return
	}
	a, _, ok := h.loadAssetFor(w, r, acc)
	if !ok {
		return
	}
	if !acc.canEdit(a.AreaID) {
		problemdetails.Write(w, r, http.StatusForbidden, "area-not-member", "solo pide la baja el departamento dueño del equipo")
		return
	}
	var req struct {
		Action string `json:"action"`
		Reason string `json:"reason"`
	}
	if err := decodeJSON(w, r, &req); err != nil || (req.Action != "deactivate" && req.Action != "delete") || strings.TrimSpace(req.Reason) == "" || len([]rune(req.Reason)) > 500 {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "elige desactivar o borrar y escribe el motivo (hasta 500 caracteres)")
		return
	}
	if pending, err := h.Queries.PendingAssetRequestExists(ctx, a.ID); err != nil || pending {
		problemdetails.Write(w, r, http.StatusConflict, "request-pending", "ya hay una solicitud pendiente para este equipo")
		return
	}
	u, _ := middleware.UserFromContext(ctx)
	if _, err := h.Queries.CreateAssetRequest(ctx, db.CreateAssetRequestParams{AssetID: a.ID, Action: req.Action, Reason: strings.TrimSpace(req.Reason), RequestedBy: pgtype.UUID{Bytes: u.ID, Valid: true}}); err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo enviar la solicitud")
		return
	}
	h.AuditLog.Log(ctx, "inventory.request.create", audit.LevelInfo, audit.Success(), map[string]any{"assetId": a.ID.String(), "action": req.Action})
	if h.Notify != nil {
		deciders, _ := h.Queries.ListAreaLeadUserIDs(ctx, a.AreaID)
		admins, _ := h.Queries.ListAdminUserIDs(ctx)
		what := map[string]string{"deactivate": "dar de baja", "delete": "borrar"}[req.Action]
		h.Notify.Send(ctx, append(deciders, admins...), NotifMsg{Kind: NotifInventoryReq, Link: "/inventory", Exclude: u.ID,
			Title: fmt.Sprintf("%s pide %s %s", h.Notify.userNameOr(ctx, u.ID), what, a.Name), Body: strings.TrimSpace(req.Reason)})
	}
	// Aviso en vivo: a quien decide se le actualiza el número de solicitudes.
	publishSync(ctx, h.Hub, "inventory.request", map[string]string{"assetId": a.ID.String()})
	h.reload(w, r, a.ID, acc)
}

// Requests es GET /api/inventory/requests: las pendientes que decide el usuario.
func (h *InventoryHandler) Requests(w http.ResponseWriter, r *http.Request) {
	acc, ok := h.access(w, r)
	if !ok {
		return
	}
	out := []assetRequestDTO{}
	if !acc.admin && len(acc.leads) == 0 {
		writeData(w, http.StatusOK, out)
		return
	}
	rows, err := h.Queries.ListPendingAssetRequests(r.Context(), acc.decidable())
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer las solicitudes")
		return
	}
	for _, p := range rows {
		out = append(out, assetRequestDTO{ID: p.ID, AssetID: p.AssetID, AssetName: p.AssetName, AssetCode: p.AssetCode, Action: p.Action, Reason: p.Reason, RequestedByName: p.RequestedByName, AreaName: p.AreaName, CreatedAt: p.CreatedAt.Time})
	}
	writeData(w, http.StatusOK, out)
}

// Decide es POST /api/inventory/requests/{id}/decide {approve, note}.
func (h *InventoryHandler) Decide(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	acc, ok := h.access(w, r)
	if !ok {
		return
	}
	rid, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "solicitud no encontrada")
		return
	}
	req, err := h.Queries.GetAssetRequest(ctx, rid)
	if err != nil || req.Status != "pending" {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "solicitud no encontrada o ya decidida")
		return
	}
	a, err := h.Queries.GetInventoryAsset(ctx, req.AssetID)
	if err != nil {
		problemdetails.Write(w, r, http.StatusNotFound, "not-found", "equipo no encontrado")
		return
	}
	if !acc.canDecide(a.AreaID) {
		problemdetails.Write(w, r, http.StatusForbidden, "not-decider", "decide el administrador o la jefatura del área dueña")
		return
	}
	var body struct {
		Approve bool   `json:"approve"`
		Note    string `json:"note"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cuerpo de la request inválido")
		return
	}
	status := "rejected"
	decision := db.DecideAssetRequestParams{ID: rid, DecidedBy: userUUID(ctx), DecisionNote: optString(body.Note)}
	if body.Approve {
		status = "approved"
	}
	decision.Status = status
	switch {
	case body.Approve && req.Action == "delete":
		if err := h.deleteAsset(ctx, a.ID, a.Code); errors.Is(err, errAssetInUse) {
			problemdetails.Write(w, r, http.StatusConflict, "asset-in-use", "el equipo tiene registros en la bitácora o en escalamiento: no se puede borrar; recházala y desactívalo")
			return
		} else if err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo aplicar la solicitud")
			return
		}
		// Si se borró el equipo, la solicitud se fue con él (ON DELETE CASCADE).
		logged("DecideAssetRequest", h.Queries.DecideAssetRequest(ctx, decision))
	case body.Approve:
		// Desactivar y resolver el pedido van juntos: si falla uno, no queda ninguno (E-51).
		if err := h.deactivateAndDecide(ctx, a.ID, req.Reason, decision); err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo aplicar la solicitud")
			return
		}
	default:
		if err := h.Queries.DecideAssetRequest(ctx, decision); err != nil {
			problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo guardar la decisión")
			return
		}
	}
	if !body.Approve {
		logged("AddAssetEvent", h.Queries.AddAssetEvent(ctx, db.AddAssetEventParams{AssetID: a.ID, Kind: "edited", Description: "Solicitud de baja rechazada" + map[bool]string{true: ": " + strings.TrimSpace(body.Note), false: "."}[strings.TrimSpace(body.Note) != ""], HappenedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true}, UserID: userUUID(ctx)}))
	}
	h.AuditLog.Log(ctx, "inventory.request.decide", audit.LevelInfo, audit.Success(), map[string]any{"requestId": rid.String(), "assetId": a.ID.String(), "status": status})
	publishSync(ctx, h.Hub, "inventory.request", map[string]string{"assetId": a.ID.String()})
	writeData(w, http.StatusOK, map[string]string{"status": status})
}

func (h *InventoryHandler) deactivateAndDecide(ctx context.Context, id uuid.UUID, reason string, d db.DecideAssetRequestParams) error {
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := h.Queries.WithTx(tx)
	if err = applyActive(ctx, q, id, false, reason); err != nil {
		return err
	}
	if err = q.DecideAssetRequest(ctx, d); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	h.auditActive(ctx, id, false, reason)
	return nil
}

// ===== Tickets resueltos → historial =====

// recordTicketResolved: un ticket resuelto cuyo lugar es un equipo deja el
// trabajo en el historial del equipo (con el enlace al ticket).
func recordTicketResolved(ctx context.Context, q *db.Queries, t db.Ticket) {
	if !t.AssetID.Valid {
		return
	}
	logged("AddAssetEvent", q.AddAssetEvent(ctx, db.AddAssetEventParams{AssetID: uuid.UUID(t.AssetID.Bytes), Kind: "ticket", Description: "Resuelto " + t.TicketNumber + ": " + t.Title,
		HappenedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true}, UserID: userUUID(ctx), TicketID: pgtype.UUID{Bytes: t.ID, Valid: true}}))
}
