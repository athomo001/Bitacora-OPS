//go:build integration

// Aislamiento por departamento, base (spec/16 §3.7): quién ve qué tickets
// (sin áreas, CSM con alcance o «todo», auditor), «Ve todo» de las CSM y los
// departamentos de un cliente, dentro de una transacción que se deshace.
//
//	BITACORA_TEST_DSN="postgres://…" go test -tags=integration ./internal/handler/ -run TestDepartamentos
package handler

import (
	"context"
	"testing"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestDepartamentos_QuienVeQueTickets(t *testing.T) {
	tx, _ := securityTx(t)
	ctx := context.Background()
	q := db.New(tx)
	n := uuid.NewString()[:8]
	csm := insertID(t, tx, `INSERT INTO areas (code, name, default_profile) VALUES ('csm'||$1::text, 'CSM '||$1::text, 'gestion') RETURNING id`, n)
	infra := insertID(t, tx, `INSERT INTO areas (code, name) VALUES ('infra'||$1::text, 'Infra '||$1::text) RETURNING id`, n)
	ti := insertID(t, tx, `INSERT INTO areas (code, name) VALUES ('ti'||$1::text, 'TI '||$1::text) RETURNING id`, n)
	gg := insertID(t, tx, `INSERT INTO permission_groups (code, name, capabilities, profile) VALUES ('g'||$1::text, 'g'||$1::text, '{}', 'gestion') RETURNING id`, n)
	insertID(t, tx, `INSERT INTO permission_group_areas (permission_group_id, area_id) VALUES ($1, $2) RETURNING area_id`, gg, csm)
	user := func(name string, group *uuid.UUID) uuid.UUID {
		id := insertID(t, tx, `INSERT INTO users (username, email, password_hash) VALUES ($1, $1 || '@test.local', 'x') RETURNING id`, name+n)
		if group != nil {
			insertID(t, tx, `INSERT INTO user_permission_groups (user_id, permission_group_id) VALUES ($1, $2) RETURNING user_id`, id, *group)
		}
		return id
	}
	lucia, ana, sinAlcance, nadie, auditor := user("lu", &gg), user("an", &gg), user("sa", &gg), user("na", nil), user("au", nil)
	insertID(t, tx, `INSERT INTO management_scopes (user_id, area_id) VALUES ($1, $2) RETURNING user_id`, lucia, infra)
	insertID(t, tx, `INSERT INTO management_scopes (user_id) VALUES ($1) RETURNING user_id`, ana) // «todo»
	deLucia := insertID(t, tx, `INSERT INTO organizations (name, code, csm_user_id) VALUES ('Orion '||$1::text, 'or'||$1::text, $2) RETURNING id`, n, lucia)
	otro := insertID(t, tx, `INSERT INTO organizations (name, code) VALUES ('Globex '||$1::text, 'gx'||$1::text) RETURNING id`, n)
	ticket := func(num string, area, org uuid.UUID, by *uuid.UUID) uuid.UUID {
		return insertID(t, tx, `INSERT INTO tickets (ticket_number, client_id, title, description, status, area_id, requested_area_id, created_by) VALUES ($1, $2, 'x', 'x', 'in_progress', $3, $3, $4) RETURNING id`, "TKT-"+n+"-"+num, org, area, by)
	}
	enInfra, enTI, clienteDeLucia, propio := ticket("1", infra, otro, nil), ticket("2", ti, otro, nil), ticket("3", ti, deLucia, nil), ticket("4", ti, otro, &nadie)
	all := []uuid.UUID{enInfra, enTI, clienteDeLucia, propio}

	for name, c := range map[string]struct {
		who      uuid.UUID
		role     string
		sees     []uuid.UUID
		worksTI  bool
		worksInf bool
	}{
		"CSM con alcance Infra: Infra y su cliente": {lucia, "user", []uuid.UUID{enInfra, clienteDeLucia}, false, true},
		"CSM con «todo»":                            {ana, "user", all, true, true},
		"CSM sin alcance: nada":                     {sinAlcance, "user", nil, false, false},
		"sin áreas: solo lo que creó":               {nadie, "user", []uuid.UUID{propio}, false, false},
		"auditor: todo, sin trabajar":               {auditor, "auditor", all, false, false},
	} {
		as := middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: c.who, Username: "u", Role: c.role})
		scope, err := loadTicketScope(as, q)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want := map[uuid.UUID]bool{}
		for _, id := range c.sees {
			want[id] = true
		}
		for _, id := range all {
			tk, err := q.GetTicket(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if got := scope.canView(refOf(tk)); got != want[id] {
				t.Errorf("%s: ticket %s visible=%v, esperaba %v", name, tk.TicketNumber, got, want[id])
			}
		}
		// La lista filtra igual en SQL.
		count, err := q.CountTicketsView(ctx, db.CountTicketsViewParams{Q: pgtype.Text{String: "TKT-" + n, Valid: true},
			VisibleAreas: scope.visible(), VisibleUser: scope.visibleUser(), VisibleClients: scope.visibleClients()})
		if err != nil || int(count) != len(c.sees) {
			t.Errorf("%s: la lista cuenta %d (%v), esperaba %d", name, count, err, len(c.sees))
		}
		if scope.canWork(ti) != c.worksTI || scope.canWork(infra) != c.worksInf {
			t.Errorf("%s: trabaja TI=%v Infra=%v", name, scope.canWork(ti), scope.canWork(infra))
		}
	}
}

func TestDepartamentos_CSMTodoYDepartamentosDelCliente(t *testing.T) {
	tx, log := securityTx(t)
	ctx := context.Background()
	q := db.New(tx)
	n := uuid.NewString()[:8]
	admin := middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: uuid.New(), Username: "admin", Role: "admin"})

	// «Ve todo» de las CSM: solo de las marcadas, y sin tocar a Gestión sin marca.
	marked := insertID(t, tx, `INSERT INTO permission_groups (code, name, capabilities, profile) VALUES ('c'||$1::text, 'c'||$1::text, '{csm}', 'gestion') RETURNING id`, n)
	unmarked := insertID(t, tx, `INSERT INTO permission_groups (code, name, capabilities, profile) VALUES ('m'||$1::text, 'm'||$1::text, '{}', 'gestion') RETURNING id`, n)
	person := func(name string, group uuid.UUID) uuid.UUID {
		id := insertID(t, tx, `INSERT INTO users (username, email, password_hash) VALUES ($1, $1 || '@test.local', 'x') RETURNING id`, name+n)
		insertID(t, tx, `INSERT INTO user_permission_groups (user_id, permission_group_id) VALUES ($1, $2) RETURNING user_id`, id, group)
		return id
	}
	maria, jefa := person("ma", marked), person("je", unmarked)
	insertID(t, tx, `INSERT INTO management_scopes (user_id) VALUES ($1) RETURNING user_id`, jefa)
	dh := &DepartmentsHandler{Queries: q, Pool: tx, AuditLog: log}
	if code, _ := call(dh.SetCSMAll, admin, `{"ids":["`+jefa.String()+`"]}`); code != 400 {
		t.Fatalf("«Ve todo» a alguien que no es CSM: %d", code)
	}
	if code, _ := call(dh.SetCSMAll, admin, `{"ids":["`+maria.String()+`"]}`); code != 200 {
		t.Fatalf("«Ve todo» a una CSM: %d", code)
	}
	for _, id := range []uuid.UUID{maria, jefa} {
		if s, err := loadManagementScope(ctx, q, id); err != nil || s != nil {
			t.Fatalf("debía ver todo: %v %v", s, err)
		}
	}
	if code, _ := call(dh.SetCSMAll, admin, `{"ids":[]}`); code != 200 {
		t.Fatalf("quitar «Ve todo»: %d", code)
	}
	if s, _ := loadManagementScope(ctx, q, maria); s == nil || len(s) != 0 {
		t.Fatalf("sin alcance no ve nada: %v", s)
	}
	if s, _ := loadManagementScope(ctx, q, jefa); s != nil {
		t.Fatalf("Gestión sin marca perdió su «todo»: %v", s)
	}

	// Departamentos de un cliente: todos, o los que lo atienden.
	oh := &OrganizationsHandler{Queries: q, AuditLog: log}
	org := insertID(t, tx, `INSERT INTO organizations (name, code) VALUES ('Orion '||$1::text, 'or'||$1::text) RETURNING id`, n)
	cdc := insertID(t, tx, `INSERT INTO departments (name) VALUES ('CDC '||$1::text) RETURNING id`, n)
	ti := insertID(t, tx, `INSERT INTO departments (name) VALUES ('TI '||$1::text) RETURNING id`, n)
	depsOf := func() []uuid.UUID {
		rows, err := q.ListOrganizationDepartments(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var out []uuid.UUID
		for _, r := range rows {
			if r.OrganizationID == org {
				out = append(out, r.DepartmentID)
			}
		}
		return out
	}
	if o, _ := q.GetOrganization(ctx, org); !o.AllDepartments {
		t.Fatal("un cliente nuevo es de todos los departamentos")
	}
	if code, _ := call(oh.SetDepartments, admin, `{"all":false,"departmentIds":[]}`, "id", org.String()); code != 400 {
		t.Fatalf("sin departamentos: %d", code)
	}
	if code, _ := call(oh.SetDepartments, admin, `{"all":false,"departmentIds":["`+cdc.String()+`","`+ti.String()+`"]}`, "id", org.String()); code != 204 {
		t.Fatalf("CDC y TI: %d", code)
	}
	if code, _ := call(oh.SetDepartments, admin, `{"all":false,"departmentIds":["`+ti.String()+`"]}`, "id", org.String()); code != 204 {
		t.Fatalf("solo TI: %d", code)
	}
	if o, _ := q.GetOrganization(ctx, org); o.AllDepartments || len(depsOf()) != 1 || depsOf()[0] != ti {
		t.Fatalf("debía quedar solo TI: all=%v %v", o.AllDepartments, depsOf())
	}
	if code, _ := call(oh.SetDepartments, admin, `{"all":true}`, "id", org.String()); code != 204 {
		t.Fatalf("todos: %d", code)
	}
	if o, _ := q.GetOrganization(ctx, org); !o.AllDepartments || len(depsOf()) != 0 {
		t.Fatalf("con «todos» la lista queda vacía: %v", depsOf())
	}
	if code, _ := call(oh.SetDepartments, admin, `{"all":true}`, "id", uuid.NewString()); code != 404 {
		t.Fatalf("cliente inexistente: %d", code)
	}
	// Al final: el error de la base deja abortada la transacción de la prueba.
	if code, _ := call(oh.SetDepartments, admin, `{"all":false,"departmentIds":["`+uuid.NewString()+`"]}`, "id", org.String()); code != 400 {
		t.Fatalf("departamento inexistente: %d", code)
	}
}
