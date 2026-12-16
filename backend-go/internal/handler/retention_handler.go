package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// RetentionHandler es cuánto se guardan los datos (decisión del dueño,
// 2026-12-16): Auditoría 1 año; entradas y tickets sin límite hasta que el
// admin elija un plazo, de 3 años o más.
type RetentionHandler struct {
	Queries  *db.Queries
	AuditLog *audit.Logger
}

// retentionDTO va en años; null = sin límite.
type retentionDTO struct {
	AuditYears   *int16 `json:"auditYears"`
	EntriesYears *int16 `json:"entriesYears"`
	TicketsYears *int16 `json:"ticketsYears"`
}

func (h *RetentionHandler) Get(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	logged("EnsureAppConfigRow", h.Queries.EnsureAppConfigRow(ctx))
	c, err := h.Queries.GetRetention(ctx)
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron leer los plazos")
		return
	}
	years := func(v pgtype.Int2) *int16 {
		if !v.Valid {
			return nil
		}
		return &v.Int16
	}
	writeData(w, http.StatusOK, retentionDTO{years(c.AuditRetentionYears), years(c.EntriesRetentionYears), years(c.TicketsRetentionYears)})
}

func (h *RetentionHandler) Update(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req retentionDTO
	ok := decodeJSON(w, r, &req) == nil
	years := func(v *int16, least int16) pgtype.Int2 {
		if v == nil {
			return pgtype.Int2{}
		}
		ok = ok && *v >= least && *v <= 20
		return pgtype.Int2{Int16: *v, Valid: true}
	}
	p := db.SetRetentionParams{Audit: years(req.AuditYears, 1), Entries: years(req.EntriesYears, 3), Tickets: years(req.TicketsYears, 3)}
	if !ok {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "la Auditoría se guarda de 1 a 20 años; las entradas y los tickets, de 3 a 20; o sin límite")
		return
	}
	logged("EnsureAppConfigRow", h.Queries.EnsureAppConfigRow(ctx))
	if err := h.Queries.SetRetention(ctx, p); err != nil {
		h.AuditLog.Log(ctx, "retention.update", audit.LevelWarn, audit.Failure(err.Error()), nil)
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudieron guardar los plazos")
		return
	}
	h.AuditLog.Log(ctx, "retention.update", audit.LevelWarn, audit.Success(), map[string]any{"auditYears": req.AuditYears, "entriesYears": req.EntriesYears, "ticketsYears": req.TicketsYears})
	writeData(w, http.StatusOK, req)
}

// Purge borra lo que pasó su plazo y deja en la Auditoría cuánto borró.
func (h *RetentionHandler) Purge(ctx context.Context) error {
	c, err := h.Queries.GetRetention(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // todavía no se instala
	}
	if err != nil {
		return err
	}
	deleted := map[string]any{}
	purge := func(name string, years pgtype.Int2, batch func(context.Context, int32) (int64, error)) error {
		if !years.Valid {
			return nil
		}
		for total := int64(0); ; {
			n, err := batch(ctx, int32(years.Int16))
			if total += n; total > 0 {
				deleted[name] = total
			}
			if err != nil || n == 0 {
				return err
			}
		}
	}
	err = errors.Join(
		purge("audit", c.AuditRetentionYears, h.Queries.PurgeOldAuditLog),
		purge("entries", c.EntriesRetentionYears, h.Queries.PurgeOldEntries),
		purge("tickets", c.TicketsRetentionYears, h.Queries.PurgeOldTickets),
		purge("systemEvents", pgtype.Int2{Valid: true}, func(ctx context.Context, _ int32) (int64, error) { return h.Queries.PurgeOldSystemEvents(ctx) }),
	)
	if len(deleted) > 0 {
		h.AuditLog.Log(ctx, "retention.purged", audit.LevelInfo, audit.Success(), deleted)
	}
	return err
}
