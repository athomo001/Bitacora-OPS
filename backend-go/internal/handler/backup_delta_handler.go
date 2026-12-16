package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/backup"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var deltaSpecs = map[string]string{
	"tickets":                `SELECT row_to_json(t)::text FROM tickets t WHERE t.updated_at >= $1 AND t.updated_at < $2`,
	"entries":                `SELECT row_to_json(t)::text FROM entries t WHERE t.updated_at >= $1 AND t.updated_at < $2`,
	"entry_comments":         `SELECT row_to_json(t)::text FROM entry_comments t WHERE t.updated_at >= $1 AND t.updated_at < $2`,
	"entry_attachments":      `SELECT row_to_json(t)::text FROM entry_attachments t WHERE t.created_at >= $1 AND t.created_at < $2`,
	"ticket_comments":        `SELECT row_to_json(t)::text FROM ticket_comments t WHERE t.created_at >= $1 AND t.created_at < $2`,
	"ticket_resolvers":       `SELECT row_to_json(t)::text FROM ticket_resolvers t WHERE t.added_at >= $1 AND t.added_at < $2`,
	"ticket_images":          `SELECT row_to_json(t)::text FROM ticket_images t WHERE t.created_at >= $1 AND t.created_at < $2`,
	"ticket_tasks":           `SELECT row_to_json(t)::text FROM ticket_tasks t WHERE t.created_at >= $1 AND t.created_at < $2`,
	"escalation_action_logs": `SELECT row_to_json(t)::text FROM escalation_action_logs t WHERE t.created_at >= $1 AND t.created_at < $2`,
	"shift_checks":           `SELECT row_to_json(t)::text FROM shift_checks t WHERE t.check_date >= $1 AND t.check_date < $2`,
	// Los ítems de cada checklist viajan con su check (antes el delta traía el check vacío).
	"shift_check_services": `SELECT row_to_json(t)::text FROM shift_check_services t JOIN shift_checks c ON c.id = t.shift_check_id WHERE c.check_date >= $1 AND c.check_date < $2`,
	"shift_closures":       `SELECT row_to_json(t)::text FROM shift_closures t WHERE t.created_at >= $1 AND t.created_at < $2`,
}

// deltaImportOrder respeta las FK (padres antes que hijos). Debe cubrir
// exactamente las tablas de deltaSpecs — lo verifica un test.
var deltaImportOrder = []string{"tickets", "entries", "entry_comments", "entry_attachments", "ticket_comments", "ticket_resolvers", "ticket_images", "ticket_tasks", "escalation_action_logs", "shift_checks", "shift_check_services", "shift_closures"}

func deltaWindow(rawPreset, fromRaw, toRaw string, now time.Time) (time.Time, time.Time, error) {
	if fromRaw != "" || toRaw != "" {
		from, err := time.Parse(time.RFC3339, fromRaw)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		to, err := time.Parse(time.RFC3339, toRaw)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		return from, to, nil
	}
	var duration time.Duration
	switch rawPreset {
	case "6h":
		duration = 6 * time.Hour
	case "12h":
		duration = 12 * time.Hour
	case "24h":
		duration = 24 * time.Hour
	case "3d":
		duration = 72 * time.Hour
	case "7d":
		duration = 7 * 24 * time.Hour
	default:
		return time.Time{}, time.Time{}, os.ErrInvalid
	}
	return now.Add(-duration), now, nil
}

func (h *BackupsHandler) ExportDelta(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TimeWindowPreset string `json:"timeWindowPreset"`
		From             string `json:"from"`
		To               string `json:"to"`
		Passphrase       string `json:"passphrase"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, 400, "invalid-payload", "cuerpo inválido")
		return
	}
	if req.Passphrase == "" {
		req.Passphrase = os.Getenv("BACKUP_PASSPHRASE")
	}
	if rejectShortPassphrase(w, r, req.Passphrase) {
		return
	}
	from, to, err := deltaWindow(req.TimeWindowPreset, req.From, req.To, time.Now().UTC())
	if err != nil || !to.After(from) || to.Sub(from) > 7*24*time.Hour {
		problemdetails.Write(w, r, 400, "invalid-query", "ventana delta inválida")
		return
	}
	user, _ := middleware.UserFromContext(r.Context())
	run, err := h.Queries.CreateBackupRun(r.Context(), db.CreateBackupRunParams{Kind: db.BackupKindDelta, WindowFrom: pgtype.Timestamptz{Time: from, Valid: true}, WindowTo: pgtype.Timestamptz{Time: to, Valid: true}, TriggeredBy: pgtype.UUID{Bytes: user.ID, Valid: true}})
	if err != nil {
		problemdetails.Write(w, r, 500, "internal-error", "no se pudo registrar el delta")
		return
	}
	tx, err := backup.BeginLong(r.Context(), h.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		problemdetails.Write(w, r, 500, "internal-error", "no se pudo abrir snapshot")
		return
	}
	defer tx.Rollback(r.Context())
	file, err := h.Service.Write("", run.ID.String()+".delta.zst.enc", backup.Meta{Kind: "delta", From: from.Format(time.RFC3339), To: to.Format(time.RFC3339)}, req.Passphrase, func(out *backup.Writer) error {
		for name, query := range deltaSpecs {
			if err := out.Query(r.Context(), tx, name, query, from, to); err != nil {
				return err
			}
		}
		return nil
	})
	_ = tx.Rollback(r.Context()) // solo leyó: suelta la conexión antes de usar otra
	if err != nil {
		_ = h.fail(r, run.ID, err)
		problemdetails.Write(w, r, 500, "internal-error", "no se pudo exportar el delta")
		return
	}
	marked, err := h.Queries.MarkBackupRun(r.Context(), file.Success(run.ID))
	if err != nil {
		problemdetails.Write(w, r, 500, "internal-error", "no se pudo finalizar delta")
		return
	}
	if h.AuditLog != nil {
		h.AuditLog.Log(r.Context(), "backup.delta_exported", audit.LevelInfo, audit.Success(), map[string]any{"backupId": marked.ID.String(), "records": file.Records})
	}
	writeData(w, 201, map[string]any{"backupRunId": marked.ID, "windowFrom": from, "windowTo": to, "recordsCount": file.Records, "checksumSha256": file.Checksum, "downloadUrl": "/api/backups/" + marked.ID.String() + "/download"})
}

func (h *BackupsHandler) ImportDelta(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 101<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		problemdetails.Write(w, r, 400, "invalid-payload", "archivo delta inválido")
		return
	}
	passphrase := r.FormValue("passphrase")
	if passphrase == "" {
		passphrase = os.Getenv("BACKUP_PASSPHRASE")
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		problemdetails.Write(w, r, 400, "invalid-payload", "falta archivo delta")
		return
	}
	defer file.Close()
	delta, err := h.Service.Read(file, passphrase)
	if errors.Is(err, backup.ErrPassphraseRequired) {
		problemdetails.Write(w, r, 400, "passphrase-required", "este delta se hizo con frase: escríbela")
		return
	}
	if err != nil || delta.Kind != "delta" {
		problemdetails.Write(w, r, 400, "invalid-payload", "delta corrupto o passphrase incorrecta")
		return
	}
	tx, err := backup.BeginLong(r.Context(), h.Pool, pgx.TxOptions{})
	if err != nil {
		problemdetails.Write(w, r, 500, "internal-error", "no se pudo iniciar importación")
		return
	}
	defer tx.Rollback(r.Context())
	res, err := backup.MergeDelta(r.Context(), tx, deltaImportOrder, delta)
	if err != nil {
		slog.Error("no se pudo importar el delta", "error", err)
		problemdetails.Write(w, r, 400, "invalid-payload", "delta no compatible con el esquema actual")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		problemdetails.Write(w, r, 500, "internal-error", "no se pudo confirmar importación")
		return
	}
	if h.AuditLog != nil {
		h.AuditLog.Log(r.Context(), "backup.delta_imported", audit.LevelInfo, audit.Success(), map[string]any{"importedRecords": res.Inserted, "updatedRecords": res.Updated, "skippedRecords": res.Skipped, "renumberedTickets": res.Renumbered, "windowFrom": delta.From, "windowTo": delta.To})
	}
	writeData(w, 200, map[string]any{"status": "merged", "windowFrom": delta.From, "windowTo": delta.To, "importedRecords": res.Inserted, "updatedRecords": res.Updated, "skippedRecords": res.Skipped, "renumberedTickets": res.Renumbered})
}
