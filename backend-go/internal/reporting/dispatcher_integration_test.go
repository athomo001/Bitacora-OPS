//go:build integration

package reporting

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/service/mail"
	"github.com/jackc/pgx/v5"
)

// Con el correo caído el reporte queda pendiente durante la primera hora;
// después se da por fallido.
func TestReporteReintentaSiElCorreoFalla(t *testing.T) {
	dsn := os.Getenv("BITACORA_TEST_DSN")
	if dsn == "" {
		t.Skip("BITACORA_TEST_DSN no definido")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // se deshace siempre
	var id string
	if err := tx.QueryRow(ctx, `WITH s AS (INSERT INTO work_shifts (name, start_time, end_time, email_recipients) VALUES ('Reintento', '08:00', '20:00', '{noc@test.local}') RETURNING id),
		c AS (INSERT INTO shift_checks (checklist_template_id, user_id, work_shift_id, check_type, check_date)
			SELECT (SELECT id FROM checklist_templates LIMIT 1), (SELECT id FROM users LIMIT 1), s.id, 'cierre', now() FROM s RETURNING id, user_id)
		INSERT INTO shift_closures (user_id, shift_start_at, shift_end_at, closure_check_id) SELECT user_id, now(), now(), id FROM c RETURNING id::text`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	tries := 0
	d := &Dispatcher{Queries: db.New(tx), Sender: func(context.Context) (*mail.Sender, error) {
		tries++
		return nil, errors.New("caído")
	}}
	for _, c := range []struct {
		age    time.Duration
		force  bool
		tries  int
		status string
	}{
		{0, false, 1, "pending"},
		{13 * time.Minute, false, 0, "pending"}, // entre reintentos
		{13 * time.Minute, true, 1, "pending"},  // el botón no espera
		{20 * time.Minute, false, 1, "pending"},
		{61 * time.Minute, false, 1, "failed"},
	} {
		if _, err := tx.Exec(ctx, `UPDATE shift_closures SET created_at = $2 WHERE id = $1::uuid`, id, time.Now().Add(-c.age-time.Second)); err != nil {
			t.Fatal(err)
		}
		tries = 0
		if err := d.DispatchPending(ctx, c.force); err != nil {
			t.Fatal(err)
		}
		var status string
		if err := tx.QueryRow(ctx, `SELECT sent_status FROM shift_closures WHERE id = $1::uuid`, id).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if tries != c.tries || status != c.status {
			t.Errorf("a los %v (forzado %v): %d intentos y %q; quería %d y %q", c.age, c.force, tries, status, c.tries, c.status)
		}
	}
}
