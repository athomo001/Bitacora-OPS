//go:build integration

package handler

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"testing"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/dbtest"
	"github.com/google/uuid"
)

// together corre f n veces a la vez y cuenta los códigos HTTP.
func together(n int, f func(i int) int) map[int]int {
	codes := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { codes[i] = f(i) })
	}
	wg.Wait()
	out := map[int]int{}
	for _, c := range codes {
		out[c]++
	}
	return out
}

func TestAlMismoTiempo(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	q := db.New(pool)
	log := audit.NewLogger(nopAudit{}, slog.New(slog.DiscardHandler))
	id := func(sql string, args ...any) uuid.UUID {
		t.Helper()
		var out uuid.UUID
		if err := pool.QueryRow(ctx, sql, args...).Scan(&out); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return out
	}
	user := id(`INSERT INTO users (username, email, password_hash, role) VALUES ('ana', 'ana@test.local', 'x', 'admin') RETURNING id`)
	me := middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: user, Username: "ana", Role: "admin"})

	t.Run("checklist y cierre de turno", func(t *testing.T) {
		tmpl := id(`INSERT INTO checklist_templates (name) VALUES ('P') RETURNING id`)
		item := id(`INSERT INTO checklist_items (template_id, title) VALUES ($1, 'Firewall') RETURNING id`, tmpl)
		shift := id(`INSERT INTO work_shifts (name, start_time, end_time) VALUES ('T', '08:00', '20:00') RETURNING id`)
		h := &ChecklistsHandler{Pool: pool, Queries: q, AuditLog: log}
		body := fmt.Sprintf(`{"checklistTemplateId":%q,"workShiftId":%q,"checkType":"cierre","services":[{"checklistItemId":%q,"status":"verde"}]}`, tmpl, shift, item)
		if got := together(8, func(int) int { c, _ := call(h.Create, me, body); return c }); got[201] != 1 || got[409] != 7 {
			t.Errorf("checklists: %v, quería uno solo", got)
		}
		check := id(`SELECT id FROM shift_checks WHERE work_shift_id = $1 LIMIT 1`, shift)
		if got := together(8, func(int) int { c, _ := call(h.Close, me, fmt.Sprintf(`{"closureCheckId":%q}`, check)); return c }); got[201] != 1 || got[409] != 7 {
			t.Errorf("cierres: %v, quería uno solo", got)
		}
	})

	h := &TicketsHandler{Pool: pool, Queries: q, AuditLog: log}
	ticket := func(status string) uuid.UUID {
		t.Helper()
		return id(`INSERT INTO tickets (ticket_number, ticket_type, scope, client_id, status, impact, urgency, priority, title, description, created_by, area_id, requested_area_id, resolved_at)
			SELECT $1, 'incident', 'general', (SELECT id FROM organizations LIMIT 1), $2::ticket_status, 'low', 'low', 'p4_low', 'T', 'D', $3, a.id, a.id, CASE WHEN $2 = 'resolved' THEN now() END
			FROM (SELECT id FROM areas LIMIT 1) a RETURNING id`, uuid.NewString()[:8], status, user)
	}
	t.Run("comentarios sobre un ticket resuelto", func(t *testing.T) {
		tk := ticket("resolved")
		if got := together(8, func(int) int {
			c, _ := call(h.AddComment, me, `{"content":"sigue fallando"}`, "id", tk.String())
			return c
		}); got[201] != 8 {
			t.Fatalf("comentar: %v", got)
		}
		if now, _ := q.GetTicket(ctx, tk); now.Status != db.TicketStatusInProgress || now.ReopenedCount != 1 {
			t.Errorf("quedó %s y reabierto %d veces, quería una", now.Status, now.ReopenedCount)
		}
	})
	// Sin rol admin: así también se leen sus áreas dentro de la transacción.
	t.Run("entradas que crean o enlazan un ticket", func(t *testing.T) {
		analyst := id(`INSERT INTO users (username, email, password_hash, role) VALUES ('beto', 'beto@test.local', 'x', 'user') RETURNING id`)
		them := middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: analyst, Username: "beto", Role: "user"})
		if _, err := pool.Exec(ctx, `UPDATE system_features SET is_enabled = true`); err != nil {
			t.Fatal(err)
		}
		client := id(`SELECT id FROM organizations LIMIT 1`)
		entries := &EntriesHandler{Pool: pool, Queries: q, Tickets: h, AuditLog: log}
		body := fmt.Sprintf(`{"content":"algo pasó","entryType":"incidente","createTicket":true,"ticketType":"incident","clientId":%q}`, client)
		if got := together(8, func(int) int { c, _ := call(entries.Create, them, body); return c }); got[201] != 8 {
			t.Errorf("crear: %v", got)
		}
		var number string
		if err := pool.QueryRow(ctx, `SELECT ticket_number FROM tickets WHERE created_by = $1 LIMIT 1`, analyst).Scan(&number); err != nil {
			t.Fatal(err)
		}
		body = fmt.Sprintf(`{"content":"sigue","entryType":"operativa","ticketNumber":%q}`, number)
		if got := together(8, func(int) int { c, _ := call(entries.Create, them, body); return c }); got[201]+got[404] != 8 {
			t.Errorf("enlazar: %v", got)
		}
	})
	t.Run("pausar por proveedor y cambiar la urgencia", func(t *testing.T) {
		for range 10 {
			tk := ticket("in_progress")
			got := together(6, func(i int) int {
				body := `{"urgency":"high"}`
				if i == 3 {
					body = `{"status":"pending_vendor"}`
				}
				c, _ := call(h.Patch, me, body, "id", tk.String())
				return c
			})
			if now, _ := q.GetTicket(ctx, tk); got[200] != 6 || now.Status != db.TicketStatusPendingVendor || !now.SlaOnHoldSince.Valid || now.Urgency != "high" {
				t.Fatalf("%v: %s, pausa %v, urgencia %s: un cambio pisó al otro", got, now.Status, now.SlaOnHoldSince.Valid, now.Urgency)
			}
		}
	})
}

type nopAudit struct{}

func (nopAudit) InsertAuditLog(context.Context, audit.Entry) error { return nil }
