package backup

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// DeltaResult cuenta lo que hizo MergeDelta.
type DeltaResult struct {
	Inserted int64 `json:"importedRecords"`
	// Updated: filas que ya existían y estaban más nuevas en el delta.
	Updated int64 `json:"updatedRecords"`
	// Skipped: filas que apuntan a algo que no existe en este servidor.
	Skipped int64 `json:"skippedRecords"`
	// Renumbered: tickets distintos con un número ya usado acá; entran con «-C».
	Renumbered int64 `json:"renumberedTickets"`
}

// MergeDelta une un delta a la base: agrega lo que falta y, donde la fila ya
// existe, gana la versión con updated_at más nuevo. Las referencias se
// corrigen igual que al restaurar (insertTableSafe).
func MergeDelta(ctx context.Context, tx pgx.Tx, order []string, delta *Reader) (DeltaResult, error) {
	var res DeltaResult
	if err := stage(ctx, tx, delta); err != nil {
		return res, err
	}
	for _, table := range order {
		if table == "tickets" {
			var err error
			if res.Renumbered, err = renumberTickets(ctx, tx); err != nil {
				return res, fmt.Errorf("tabla tickets: %w", err)
			}
		}
		inserted, total, skipped, err := insertTableSafe(ctx, tx, table)
		if err != nil {
			return res, fmt.Errorf("tabla %s: %w", table, err)
		}
		res.Inserted += inserted
		res.Skipped += skipped
		if total == 0 {
			continue // sin filas no hay tabla temporal
		}
		updated, err := updateNewer(ctx, tx, table)
		if err != nil {
			return res, fmt.Errorf("tabla %s: %w", table, err)
		}
		res.Updated += updated
	}
	return res, nil
}

// renumberTickets: los dos servidores numeran por su cuenta. Sin esto, dos
// tickets distintos con el mismo número se tomarían por el mismo y los
// comentarios de uno quedarían en el otro.
func renumberTickets(ctx context.Context, tx pgx.Tx) (int64, error) {
	tag, err := tx.Exec(ctx, `
		UPDATE restore_stage SET stage_row = jsonb_set(stage_row::jsonb, '{ticket_number}', to_jsonb((stage_row->>'ticket_number') || '-C'))::json
		WHERE stage_table = 'tickets' AND EXISTS (SELECT 1 FROM tickets t WHERE t.ticket_number = stage_row->>'ticket_number' AND t.id::text <> stage_row->>'id'
			AND (t.glpi_id IS NULL OR t.glpi_id::text IS DISTINCT FROM stage_row->>'glpi_id'))`)
	return tag.RowsAffected(), err
}

// updateNewer pisa las filas existentes con las de restore_rows (ya corregidas)
// que sean más nuevas. Solo en tablas con updated_at.
func updateNewer(ctx context.Context, tx pgx.Tx, table string) (int64, error) {
	rows, err := tx.Query(ctx, `SELECT attname FROM pg_attribute WHERE attrelid = 'pg_temp.restore_rows'::regclass AND attnum > 0 AND NOT attisdropped`)
	if err != nil {
		return 0, err
	}
	cols, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	dated := false
	var sets []string
	for _, c := range cols {
		dated = dated || c == "updated_at"
		if c != "id" {
			sets = append(sets, quote(c)+" = r."+quote(c))
		}
	}
	if !dated {
		return 0, nil
	}
	tag, err := tx.Exec(ctx, `UPDATE `+quote(table)+` t SET `+strings.Join(sets, ", ")+` FROM restore_rows r WHERE r.id = t.id AND r.updated_at > t.updated_at`)
	return tag.RowsAffected(), err
}
