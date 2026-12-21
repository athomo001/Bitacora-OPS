//go:build integration

// Pendiente F: los endpoints por id respetan el alcance de su lista (Gestión:
// acciones de un ticket y aplicar plantillas), dentro de una transacción que
// se deshace.
//
//	BITACORA_TEST_DSN="postgres://…" go test -tags=integration ./internal/handler/ -run TestAlcancePorID
package handler

import (
	"context"
	"testing"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
)

func TestAlcancePorID_AccionesDeTicketYPlantillas(t *testing.T) {
	tx, log := securityTx(t)
	ctx := context.Background()
	n := uuid.NewString()[:8]
	csm := insertID(t, tx, `INSERT INTO areas (code, name, default_profile) VALUES ('csm'||$1::text, 'CSM '||$1::text, 'gestion') RETURNING id`, n)
	infra := insertID(t, tx, `INSERT INTO areas (code, name) VALUES ('infra'||$1::text, 'Infra '||$1::text) RETURNING id`, n)
	ti := insertID(t, tx, `INSERT INTO areas (code, name) VALUES ('ti'||$1::text, 'TI '||$1::text) RETURNING id`, n)
	gg := insertID(t, tx, `INSERT INTO permission_groups (code, name, capabilities, profile) VALUES ('g'||$1::text, 'g'||$1::text, '{}', 'gestion') RETURNING id`, n)
	insertID(t, tx, `INSERT INTO permission_group_areas (permission_group_id, area_id) VALUES ($1, $2) RETURNING area_id`, gg, csm)
	gl := insertID(t, tx, `INSERT INTO permission_groups (code, name, capabilities, profile) VALUES ('l'||$1::text, 'l'||$1::text, '{area:lead}', 'resolutor') RETURNING id`, n)
	insertID(t, tx, `INSERT INTO permission_group_areas (permission_group_id, area_id) VALUES ($1, $2) RETURNING area_id`, gl, ti)
	user := func(name string, group uuid.UUID) uuid.UUID {
		id := insertID(t, tx, `INSERT INTO users (username, email, password_hash) VALUES ($1, $1 || '@test.local', 'x') RETURNING id`, name+n)
		insertID(t, tx, `INSERT INTO user_permission_groups (user_id, permission_group_id) VALUES ($1, $2) RETURNING user_id`, id, group)
		return id
	}
	lucia, jefe := user("lu", gg), user("jf", gl)
	insertID(t, tx, `INSERT INTO management_scopes (user_id, area_id) VALUES ($1, $2) RETURNING user_id`, lucia, csm)
	org := insertID(t, tx, `INSERT INTO organizations (name, code) VALUES ('Orion '||$1::text, 'or'||$1::text) RETURNING id`, n)
	ticket := func(num string, area uuid.UUID) uuid.UUID {
		return insertID(t, tx, `INSERT INTO tickets (ticket_number, client_id, title, description, status, area_id, requested_area_id) VALUES ($1, $2, 'x', 'x', 'in_progress', $3, $3) RETURNING id`, num, org, area)
	}
	propio, ajeno := ticket("TKT-"+n+"-1", csm), ticket("TKT-"+n+"-2", infra)

	h := &ManagementHandler{Queries: db.New(tx), Pool: tx, AuditLog: log}
	as := func(id uuid.UUID) context.Context {
		return middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: id, Username: "u", Role: "user"})
	}
	for name, c := range map[string]struct {
		who    uuid.UUID
		ticket uuid.UUID
		want   int
	}{
		"CSM con alcance, ticket de su área":   {lucia, propio, 200},
		"CSM con alcance, ticket de otra área": {lucia, ajeno, 404},
		"jefatura de TI, ticket de Infra":      {jefe, ajeno, 404},
		"ticket que no existe":                 {lucia, uuid.New(), 404},
	} {
		if code, _ := call(h.TicketActions, as(c.who), "", "id", c.ticket.String()); code != c.want {
			t.Errorf("%s: %d, esperaba %d", name, code, c.want)
		}
	}

	// Aplicar una plantilla a un cliente que la CSM con alcance no ve (sin tickets en su área): 404 y sin tareas.
	otro := insertID(t, tx, `INSERT INTO organizations (name, code) VALUES ('Globex '||$1::text, 'gx'||$1::text) RETURNING id`, n)
	body := `{"clientId":"` + otro.String() + `","anchorDate":"2027-01-15"}`
	if code, _ := call(h.ApplyPlaybook, as(lucia), body, "id", "b0000000-0000-4000-8000-000000000002"); code != 404 {
		t.Fatalf("aplicó una plantilla a un cliente que no ve: %d", code)
	}
	var tasks int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM agenda_tasks WHERE organization_id = $1`, otro).Scan(&tasks); err != nil || tasks != 0 {
		t.Fatalf("no debía crear tareas: %d %v", tasks, err)
	}
}
