//go:build integration

// Inventario por departamento (spec/16 §3.7.4, fase 5): todos los que tienen
// un área ven todo; crea, edita, importa y pide la baja el departamento del
// área dueña; anotan trabajos además las áreas responsables; cada equipo
// muestra su departamento dueño. Por perfil, en una transacción que se deshace.
//
//	BITACORA_TEST_DSN="postgres://…" go test -tags=integration ./internal/handler/ -run TestInventario_PorDepartamento
package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
)

func TestInventario_PorDepartamento(t *testing.T) {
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
	cdcName := "CDC " + n
	cdc := insertID(t, tx, `INSERT INTO departments (name) VALUES ($1) RETURNING id`, cdcName)
	dti := insertID(t, tx, `INSERT INTO departments (name) VALUES ('TI '||$1::text) RETURNING id`, n)
	exec(`UPDATE areas SET department_id = $1, active = true WHERE id IN ($2, $3)`, cdc, soc, noc)
	tiCode := "ti" + n
	ti := insertID(t, tx, `INSERT INTO areas (code, name, department_id) VALUES ($1, 'TI '||$1, $2) RETURNING id`, tiCode, dti)
	person := func(name string, area uuid.UUID) uuid.UUID {
		g := insertID(t, tx, `INSERT INTO permission_groups (code, name, capabilities, profile) VALUES ($1, $1, '{}', 'resolutor') RETURNING id`, "g"+name+n)
		insertID(t, tx, `INSERT INTO permission_group_areas (permission_group_id, area_id) VALUES ($1, $2) RETURNING area_id`, g, area)
		u := insertID(t, tx, `INSERT INTO users (username, email, password_hash) VALUES ($1, $1 || '@test.local', 'x') RETURNING id`, name+n)
		insertID(t, tx, `INSERT INTO user_permission_groups (user_id, permission_group_id) VALUES ($1, $2) RETURNING user_id`, u, g)
		return u
	}
	as := func(id uuid.UUID, role string) context.Context {
		return middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: id, Username: "u", Role: role})
	}
	sofia, nico, tomas := person("so", soc), person("ni", noc), person("to", ti)
	nadie := insertID(t, tx, `INSERT INTO users (username, email, password_hash) VALUES ($1, $1 || '@test.local', 'x') RETURNING id`, "na"+n)
	enSOC, enNOC, enTI, sinAreas := as(sofia, "user"), as(nico, "user"), as(tomas, "user"), as(nadie, "user")
	admin, auditor := as(uuid.New(), "admin"), as(uuid.New(), "auditor")

	h := &InventoryHandler{Pool: tx, Queries: q, AuditLog: log}
	asset := func(code, area string, responsibles ...map[string]any) string {
		in := map[string]any{"kind": "server", "name": "SRV " + code, "code": code, "area": area,
			"attributes": map[string]string{"os": "Ubuntu Server", "os_version": "24.04", "ram_gb": "32", "virtualization": "Físico"}}
		if len(responsibles) > 0 {
			in["responsibles"] = responsibles
		}
		b, _ := json.Marshal(in)
		return string(b)
	}
	detail := func(name string, code int, body string) inventoryDetailDTO {
		t.Helper()
		var out struct{ Data inventoryDetailDTO }
		if code != 200 || json.Unmarshal([]byte(body), &out) != nil {
			t.Fatalf("%s: %d %s", name, code, body)
		}
		return out.Data
	}

	// ===== Alta: en un área del propio departamento =====
	// NOC crea un equipo de SOC (mismo departamento), con TI como responsable.
	srvSOC := detail(paReqT(h.Create, enNOC, "POST", "/api/inventory", asset("soc-"+n, "soc", map[string]any{"type": "config", "area": tiCode})))
	if srvSOC.DepartmentName == nil || *srvSOC.DepartmentName != cdcName || !srvSOC.CanEdit {
		t.Errorf("el equipo muestra su departamento dueño y NOC lo edita: %+v", srvSOC)
	}
	if code, body := paReq(h.Create, enTI, "POST", "/api/inventory", asset("x-"+n, "soc")); code != 403 {
		t.Errorf("TI crea un equipo de SOC: %d %s", code, body)
	}
	srvTI := detail(paReqT(h.Create, enTI, "POST", "/api/inventory", asset("ti-"+n, tiCode)))
	socID, tiID := srvSOC.ID.String(), srvTI.ID.String()

	// ===== Ver: todos los que tienen un área; sin áreas, nada =====
	if code, body := paReq(h.List, enTI, "GET", "/api/inventory?scope=all&q="+n, ""); code != 200 || !strings.Contains(body, "soc-"+n) || !strings.Contains(body, `"departmentName":"`+cdcName+`"`) {
		t.Errorf("TI ve el equipo de SOC con su departamento: %d %s", code, body)
	}
	if _, body := paReq(h.List, sinAreas, "GET", "/api/inventory?scope=all&q="+n, ""); strings.Contains(body, n) {
		t.Errorf("sin áreas ve equipos: %s", body)
	}
	if code, _ := paReq(h.Get, sinAreas, "GET", "/x", "", "id", socID); code != 404 {
		t.Errorf("sin áreas abre un equipo: %d", code)
	}
	fromTI := detail(paReqT(h.Get, enTI, "GET", "/x", "", "id", socID))
	if fromTI.CanEdit || !fromTI.CanWork {
		t.Errorf("TI (responsable) no edita pero anota trabajos: edita=%v anota=%v", fromTI.CanEdit, fromTI.CanWork)
	}
	if d := detail(paReqT(h.Get, auditor, "GET", "/x", "", "id", tiID)); d.CanEdit || d.CanWork {
		t.Errorf("el auditor solo mira: %+v", d)
	}
	if d := detail(paReqT(h.Get, enSOC, "GET", "/x", "", "id", tiID)); d.CanEdit || d.CanWork {
		t.Errorf("SOC no edita ni anota en el de TI: %+v", d)
	}

	// ===== Editar, anotar y pedir la baja =====
	if code, _ := paReq(h.Update, enTI, "PUT", "/x", asset("soc-"+n, "soc"), "id", socID); code != 403 {
		t.Errorf("TI edita el equipo de SOC: %d", code)
	}
	if code, body := paReq(h.Update, enSOC, "PUT", "/x", asset("soc-"+n, "noc", map[string]any{"type": "config", "area": tiCode}), "id", socID); code != 200 {
		t.Errorf("SOC lo pasa a NOC (mismo departamento): %d %s", code, body)
	}
	if code, _ := paReq(h.Update, enSOC, "PUT", "/x", asset("soc-"+n, tiCode), "id", socID); code != 403 {
		t.Errorf("SOC lo regala a TI: %d", code)
	}
	if code, body := paReq(h.AddEvent, enTI, "POST", "/x", `{"description":"Cambio de disco"}`, "id", socID); code != 200 {
		t.Errorf("TI, responsable, anota un trabajo: %d %s", code, body)
	}
	if code, _ := paReq(h.AddEvent, enSOC, "POST", "/x", `{"description":"x"}`, "id", tiID); code != 403 {
		t.Errorf("SOC anota en el equipo de TI: %d", code)
	}
	if code, _ := paReq(h.Request, enSOC, "POST", "/x", `{"action":"deactivate","reason":"no se usa"}`, "id", tiID); code != 403 {
		t.Errorf("SOC pide la baja del de TI: %d", code)
	}
	if code, body := paReq(h.Update, admin, "PUT", "/x", asset("ti-"+n, tiCode), "id", tiID); code != 200 {
		t.Errorf("el admin edita cualquiera: %d %s", code, body)
	}

	// ===== Grupos: los del departamento =====
	if code, _ := paReq(h.CreateGroup, enSOC, "POST", "/x", `{"name":"Rack TI `+n+`","area":"`+tiCode+`"}`); code != 403 {
		t.Errorf("SOC crea un grupo de TI: %d", code)
	}

	// ===== CSV: solo lo del departamento, y sin pasarlo a otro =====
	csv := "codigo;nombre;area;os;os_version;ram_gb\n" +
		"soc-" + n + ";SRV;noc;Ubuntu Server;24.04;64\n" +
		"ti-" + n + ";SRV;soc;Ubuntu Server;24.04;64\n"
	code, body := paReq(h.Import, enTI, "POST", "/api/inventory/import?kind=server&dryRun=true", csv)
	var res struct{ Data csvImportResult }
	if code != 200 || json.Unmarshal([]byte(body), &res) != nil || res.Data.Errors != 2 || res.Data.Updated != 0 {
		t.Errorf("TI no carga el de CDC ni pasa el suyo a SOC: %d %s", code, body)
	}
	if !strings.Contains(body, "otro departamento") || !strings.Contains(body, "área de tu departamento") {
		t.Errorf("los motivos del CSV: %s", body)
	}
}

// paReqT es paReq para pasar su resultado a otra función.
func paReqT(h func(w http.ResponseWriter, r *http.Request), ctx context.Context, method, url, body string, path ...string) (string, int, string) {
	code, out := paReq(h, ctx, method, url, body, path...)
	return method + " " + url, code, out
}
