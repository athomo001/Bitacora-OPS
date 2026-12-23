//go:build integration

// Escalamiento por departamento (spec/16 §3.7, fase 3, migración 000081):
// políticas por área dueña y marcadas, incidentes, intentos, pools, RACI y
// servicios de los clientes de cada departamento, por perfil (SOC, NOC, TI,
// auditor y admin), dentro de una transacción que se deshace.
//
//	BITACORA_TEST_DSN="postgres://…" go test -tags=integration ./internal/handler/ -run TestEscalamiento_PorDepartamento
package handler

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
)

func TestEscalamiento_PorDepartamento(t *testing.T) {
	tx, log := securityTx(t)
	ctx := context.Background()
	q := db.New(tx)
	n := uuid.NewString()[:8]
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}

	// CDC (SOC y NOC) y TI.
	soc, noc := uuid.MustParse(areaSOCID), uuid.MustParse(areaNOCID)
	cdc := insertID(t, tx, `INSERT INTO departments (name) VALUES ('CDC '||$1::text) RETURNING id`, n)
	dti := insertID(t, tx, `INSERT INTO departments (name) VALUES ('TI '||$1::text) RETURNING id`, n)
	exec(`UPDATE areas SET department_id = $1, active = true WHERE id IN ($2, $3)`, cdc, soc, noc)
	tiCode := "ti" + n
	ti := insertID(t, tx, `INSERT INTO areas (code, name, department_id) VALUES ($1, 'TI '||$1, $2) RETURNING id`, tiCode, dti)
	person := func(name string, area uuid.UUID, profile string) uuid.UUID {
		g := insertID(t, tx, `INSERT INTO permission_groups (code, name, capabilities, profile) VALUES ($1, $1, '{}', $2) RETURNING id`, "g"+name+n, profile)
		insertID(t, tx, `INSERT INTO permission_group_areas (permission_group_id, area_id) VALUES ($1, $2) RETURNING area_id`, g, area)
		u := insertID(t, tx, `INSERT INTO users (username, email, password_hash) VALUES ($1, $1 || '@test.local', 'x') RETURNING id`, name+n)
		insertID(t, tx, `INSERT INTO user_permission_groups (user_id, permission_group_id) VALUES ($1, $2) RETURNING user_id`, u, g)
		return u
	}
	as := func(id uuid.UUID, role string) context.Context {
		return middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: id, Username: "u", Role: role})
	}
	sofia, nico, tomas := person("so", soc, "operativo"), person("ni", noc, "operativo"), person("to", ti, "resolutor")
	enSOC, enNOC, enTI := as(sofia, "user"), as(nico, "user"), as(tomas, "user")
	admin, auditor := as(uuid.New(), "admin"), as(uuid.New(), "auditor")

	// Un cliente de todos los departamentos y otro solo de TI.
	todos := insertID(t, tx, `INSERT INTO organizations (name, code) VALUES ('Orion '||$1::text, 'or'||$1::text) RETURNING id`, n)
	soloTI := insertID(t, tx, `INSERT INTO organizations (name, code, all_departments) VALUES ('Globex '||$1::text, 'gx'||$1::text, false) RETURNING id`, n)
	exec(`INSERT INTO organization_departments (organization_id, department_id) VALUES ($1, $2)`, soloTI, dti)
	service := func(org uuid.UUID, code string) uuid.UUID {
		return insertID(t, tx, `INSERT INTO services (organization_id, name, code) VALUES ($1, $2, $2) RETURNING id`, org, code+n)
	}
	svcSOC, svcNOC, svcTI, svcLibre := service(todos, "a"), service(todos, "b"), service(soloTI, "c"), service(soloTI, "d")
	policy := func(svc, area uuid.UUID) uuid.UUID {
		return insertID(t, tx, `INSERT INTO escalation_policies (service_id, area_id) VALUES ($1, $2) RETURNING id`, svc, area)
	}
	deSOC, deNOC, deTI := policy(svcSOC, soc), policy(svcNOC, noc), policy(svcTI, ti)
	h := &EscalationHandler{DB: tx, Queries: q, AuditLog: log}

	// ===== Políticas: la ven su área dueña y las marcadas =====
	policies := func(who context.Context) map[uuid.UUID][]string {
		t.Helper()
		code, body := paReq(h.ListPolicies, who, "GET", "/api/escalation/policies", "")
		var out struct{ Data []policyDTO }
		if code != 200 || json.Unmarshal([]byte(body), &out) != nil {
			t.Fatalf("políticas: %d %s", code, body)
		}
		m := map[uuid.UUID][]string{}
		for _, p := range out.Data {
			m[p.ID] = p.Areas
		}
		return m
	}
	ours := func(m map[uuid.UUID][]string) []uuid.UUID {
		var out []uuid.UUID
		for _, id := range []uuid.UUID{deSOC, deNOC, deTI} {
			if _, ok := m[id]; ok {
				out = append(out, id)
			}
		}
		return out
	}
	if got := policies(admin); !slices.Equal(got[deSOC], []string{"soc", "noc"}) || !slices.Equal(got[deNOC], []string{"noc", "soc"}) || !slices.Equal(got[deTI], []string{tiCode}) {
		t.Fatalf("las de SOC y NOC quedan marcadas para las dos; la de TI, solo TI: %v", got)
	}
	for name, c := range map[string]struct {
		who  context.Context
		want []uuid.UUID
	}{
		"SOC ve las de SOC y NOC": {enSOC, []uuid.UUID{deSOC, deNOC}},
		"NOC ve las de SOC y NOC": {enNOC, []uuid.UUID{deSOC, deNOC}},
		"TI ve solo la suya":      {enTI, []uuid.UUID{deTI}},
		"el auditor, todas":       {auditor, []uuid.UUID{deSOC, deNOC, deTI}},
	} {
		if got := ours(policies(c.who)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, esperaba %v", name, got, c.want)
		}
	}
	// Una solo de NOC: SOC deja de verla y de resolverla.
	if code, body := paReq(h.PatchPolicy, admin, "PATCH", "/x", `{"areas":[]}`, "id", deNOC.String()); code != 204 {
		t.Fatalf("dejarla solo de NOC: %d %s", code, body)
	}
	if got := ours(policies(enSOC)); !slices.Equal(got, []uuid.UUID{deSOC}) {
		t.Errorf("SOC no ve la de solo NOC: %v", got)
	}
	if got := policies(enNOC)[deNOC]; !slices.Equal(got, []string{"noc"}) {
		t.Errorf("NOC la ve, solo de NOC: %v", got)
	}
	resolves := func(who context.Context, svc uuid.UUID) int {
		w := httptest.NewRecorder()
		if _, ok := h.resolveVisible(w, httptest.NewRequest("GET", "/x", nil).WithContext(who), scope{ServiceID: &svc}); ok {
			return 200
		}
		return w.Code
	}
	if code := resolves(enSOC, svcNOC); code != 404 {
		t.Errorf("SOC resuelve la de solo NOC: %d", code)
	}
	if code := resolves(enNOC, svcNOC); code != 200 {
		t.Errorf("NOC resuelve la suya: %d", code)
	}
	if code := resolves(enSOC, svcTI); code != 404 {
		t.Errorf("SOC resuelve la de TI (cliente de dos departamentos): %d", code)
	}
	if code, _ := paReq(h.PatchPolicy, admin, "PATCH", "/x", `{"areas":["`+tiCode+`"]}`, "id", deSOC.String()); code != 400 {
		t.Errorf("marcar un área de otro departamento: %d", code)
	}
	// Al pasarla a TI pierde las marcas de CDC.
	if code, body := paReq(h.PatchPolicy, admin, "PATCH", "/x", `{"area":"`+tiCode+`"}`, "id", deSOC.String()); code != 204 {
		t.Fatalf("pasarla a TI: %d %s", code, body)
	}
	if got := policies(admin)[deSOC]; !slices.Equal(got, []string{tiCode}) {
		t.Errorf("pasada a TI: %v", got)
	}

	// ===== Incidentes: se ven en su departamento =====
	incident := func(svc, area, by uuid.UUID) uuid.UUID {
		return insertID(t, tx, `INSERT INTO escalation_incidents (service_id, title, opened_by, area_id) VALUES ($1, 'Caída', $2, $3) RETURNING id`, svc, by, area)
	}
	incSOC, incTI := incident(svcNOC, soc, sofia), incident(svcTI, ti, tomas)
	for name, c := range map[string]struct {
		who  context.Context
		inc  uuid.UUID
		want int
	}{
		"NOC ve el de SOC (mismo departamento)": {enNOC, incSOC, 200},
		"TI no ve el de SOC":                    {enTI, incSOC, 404},
		"SOC no ve el de TI":                    {enSOC, incTI, 404},
		"el auditor ve el de TI":                {auditor, incTI, 200},
	} {
		if code, _ := paReq(h.ListIncidentNotes, c.who, "GET", "/x", "", "id", c.inc.String()); code != c.want {
			t.Errorf("%s: %d, esperaba %d", name, code, c.want)
		}
	}
	if code, _ := paReq(h.PatchIncident, enTI, "PATCH", "/x", `{"closed":true}`, "id", incSOC.String()); code != 404 {
		t.Errorf("TI cierra el de SOC: %d", code)
	}
	if code, _ := paReq(h.AddIncidentNote, enTI, "POST", "/x", `{"note":"hola"}`, "id", incSOC.String()); code != 404 {
		t.Errorf("TI comenta el de SOC: %d", code)
	}
	// El área de uno nuevo: la de la política; sin política, la de quien lo abre.
	for name, c := range map[string]struct {
		who  context.Context
		svc  uuid.UUID
		want uuid.UUID
	}{
		"con política de NOC":                 {enNOC, svcNOC, noc},
		"sin política, lo abre SOC":           {enSOC, svcLibre, soc},
		"sin política, lo abre alguien de TI": {enTI, svcLibre, ti},
	} {
		acc, err := loadAreaAccess(c.who, q)
		if err != nil {
			t.Fatal(err)
		}
		svc := c.svc
		if got := h.incidentArea(ctx, acc, scope{ServiceID: &svc}); got != c.want {
			t.Errorf("%s: %s, esperaba %s", name, got, c.want)
		}
	}

	// ===== Intentos: de políticas que ve y de incidentes de su departamento =====
	exec(`INSERT INTO escalation_action_logs (policy_id, step_order, channel_type, result, operator_id) VALUES ($1, 1, 'call', 'answered', $2)`, deNOC, nico)
	exec(`INSERT INTO escalation_action_logs (incident_id, step_order, channel_type, result, operator_id) VALUES ($1, 1, 'call', 'answered', $2)`, incTI, tomas)
	actions := func(who context.Context, filter string) int {
		t.Helper()
		code, body := paReq(h.ListActions, who, "GET", "/x?"+filter, "")
		var out struct{ Data []actionLogDTO }
		if code != 200 || json.Unmarshal([]byte(body), &out) != nil {
			t.Fatalf("intentos: %d %s", code, body)
		}
		return len(out.Data)
	}
	if actions(enSOC, "policyId="+deNOC.String()) != 0 || actions(enNOC, "policyId="+deNOC.String()) != 1 {
		t.Error("los intentos de la política solo de NOC los ve solo NOC")
	}
	if actions(enSOC, "incidentId="+incTI.String()) != 0 || actions(enTI, "incidentId="+incTI.String()) != 1 {
		t.Error("los intentos del incidente de TI los ve solo TI")
	}

	// ===== Pools =====
	poolSOC := insertID(t, tx, `INSERT INTO escalation_pools (name) VALUES ('Redes '||$1::text) RETURNING id`, n)
	poolTI := insertID(t, tx, `INSERT INTO escalation_pools (name, area_id) VALUES ('Mesa '||$1::text, $2) RETURNING id`, n, ti)
	pools := func(who context.Context) []uuid.UUID {
		t.Helper()
		code, body := paReq(h.ListPools, who, "GET", "/x", "")
		var out struct{ Data []poolDTO }
		if code != 200 || json.Unmarshal([]byte(body), &out) != nil {
			t.Fatalf("pools: %d %s", code, body)
		}
		var ids []uuid.UUID
		for _, p := range out.Data {
			if p.ID == poolSOC || p.ID == poolTI {
				ids = append(ids, p.ID)
			}
		}
		return ids
	}
	if got := pools(enNOC); !slices.Equal(got, []uuid.UUID{poolSOC}) {
		t.Errorf("NOC ve el pool de SOC y no el de TI: %v", got)
	}
	if got := pools(enTI); !slices.Equal(got, []uuid.UUID{poolTI}) {
		t.Errorf("TI ve solo el suyo: %v", got)
	}
	if code, _ := paReq(h.ListPoolMembers, enTI, "GET", "/x", "", "id", poolSOC.String()); code != 404 {
		t.Errorf("TI lee las personas del pool de SOC: %d", code)
	}
	if code, body := paReq(h.CreatePool, admin, "POST", "/x", `{"name":"Soporte `+n+`","area":"`+tiCode+`"}`); code != 201 || !json.Valid([]byte(body)) {
		t.Errorf("crear un pool de TI: %d %s", code, body)
	} else {
		var out struct{ Data poolDTO }
		_ = json.Unmarshal([]byte(body), &out)
		if out.Data.Area != tiCode {
			t.Errorf("el pool nuevo quedó en %q", out.Data.Area)
		}
	}

	// ===== RACI =====
	raciSOC := insertID(t, tx, `INSERT INTO raci_activities (client_id, topic, activity) VALUES ($1, 'Red', 'Cambiar el firewall') RETURNING id`, todos)
	raciTI := insertID(t, tx, `INSERT INTO raci_activities (client_id, topic, activity, area_id) VALUES ($1, 'Mesa', 'Alta de usuarios', $2) RETURNING id`, todos, ti)
	raci := func(who context.Context) []uuid.UUID {
		t.Helper()
		code, body := paReq(h.ListRaci, who, "GET", "/x?clientId="+todos.String(), "")
		var out struct{ Data []raciActivityDTO }
		if code != 200 || json.Unmarshal([]byte(body), &out) != nil {
			t.Fatalf("RACI: %d %s", code, body)
		}
		var ids []uuid.UUID
		for _, a := range out.Data {
			ids = append(ids, a.ID)
		}
		return ids
	}
	if got := raci(enSOC); !slices.Equal(got, []uuid.UUID{raciSOC}) {
		t.Errorf("SOC ve solo el RACI de CDC: %v", got)
	}
	if got := raci(enTI); !slices.Equal(got, []uuid.UUID{raciTI}) {
		t.Errorf("TI ve solo el suyo: %v", got)
	}
	if got := raci(auditor); len(got) != 2 {
		t.Errorf("el auditor ve los dos: %v", got)
	}

	// ===== Servicios: solo los de los clientes de su departamento =====
	services := func(who context.Context) []uuid.UUID {
		t.Helper()
		code, body := paReq(h.ListServices, who, "GET", "/x", "")
		var out struct{ Data []serviceDTO }
		if code != 200 || json.Unmarshal([]byte(body), &out) != nil {
			t.Fatalf("servicios: %d %s", code, body)
		}
		var ids []uuid.UUID
		for _, s := range out.Data {
			if slices.Contains([]uuid.UUID{svcSOC, svcTI}, s.ID) {
				ids = append(ids, s.ID)
			}
		}
		return ids
	}
	if got := services(enSOC); !slices.Equal(got, []uuid.UUID{svcSOC}) {
		t.Errorf("SOC no ve los servicios del cliente solo de TI: %v", got)
	}
	if got := services(enTI); len(got) != 2 {
		t.Errorf("TI ve los de los dos clientes: %v", got)
	}
}
