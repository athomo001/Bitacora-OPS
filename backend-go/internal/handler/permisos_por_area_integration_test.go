//go:build integration

// Pendiente F: permisos por registro. Un usuario de un área no ve ni modifica
// el registro de otra, y tras el intento denegado la base queda igual. Cada
// prueba corre en una transacción que se deshace.
//
//	BITACORA_TEST_DSN="postgres://…" go test -tags=integration ./internal/handler/ -run TestPermisosPorArea
package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// paDos: dos áreas (A y B), con un miembro y una jefatura en cada una.
type paDos struct {
	n            string
	areaA, areaB uuid.UUID
	codeA, codeB string
	anaA, jefaA  uuid.UUID // miembro y jefatura de A
	pedroB       uuid.UUID // miembro de B
	jefaB        uuid.UUID // jefatura de B
}

type paTx interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func paSetup(t *testing.T, tx paTx, level string) paDos {
	t.Helper()
	d := paDos{n: uuid.NewString()[:8]}
	d.codeA, d.codeB = "pa"+d.n, "pb"+d.n
	d.areaA = insertID(t, tx, `INSERT INTO areas (code, name) VALUES ($1, 'A '||$1) RETURNING id`, d.codeA)
	d.areaB = insertID(t, tx, `INSERT INTO areas (code, name) VALUES ($1, 'B '||$1) RETURNING id`, d.codeB)
	person := func(tag string, area uuid.UUID, lead bool) uuid.UUID {
		caps := []string{}
		if lead {
			caps = append(caps, CapAreaLead)
		}
		var lv any
		if level != "" {
			lv = level
		}
		g := insertID(t, tx, `INSERT INTO permission_groups (code, name, capabilities, profile, level_id) VALUES ($1, $1, $2, 'resolutor', $3) RETURNING id`, "g"+tag+d.n, caps, lv)
		insertID(t, tx, `INSERT INTO permission_group_areas (permission_group_id, area_id) VALUES ($1, $2) RETURNING area_id`, g, area)
		u := insertID(t, tx, `INSERT INTO users (username, email, password_hash) VALUES ($1, $1 || '@test.local', 'x') RETURNING id`, tag+d.n)
		insertID(t, tx, `INSERT INTO user_permission_groups (user_id, permission_group_id) VALUES ($1, $2) RETURNING user_id`, u, g)
		return u
	}
	d.anaA, d.jefaA = person("ana", d.areaA, false), person("jfa", d.areaA, true)
	d.pedroB, d.jefaB = person("ped", d.areaB, false), person("jfb", d.areaB, true)
	return d
}

func paAs(id uuid.UUID) context.Context {
	return middleware.WithUser(context.Background(), middleware.AuthenticatedUser{ID: id, Username: "u", Role: "user"})
}

// paReq llama al handler con método, URL (con query), cuerpo y path values.
func paReq(h http.HandlerFunc, ctx context.Context, method, url, body string, path ...string) (int, string) {
	r := httptest.NewRequest(method, url, strings.NewReader(body)).WithContext(ctx)
	for i := 0; i+1 < len(path); i += 2 {
		r.SetPathValue(path[i], path[i+1])
	}
	w := httptest.NewRecorder()
	h(w, r)
	return w.Code, w.Body.String()
}

// paVal lee una celda como texto (para comparar antes y después).
func paVal(t *testing.T, tx paTx, sql string, args ...any) string {
	t.Helper()
	var s string
	if err := tx.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return s
}

func paWant(t *testing.T, name string, got, want int) {
	t.Helper()
	if got != want {
		t.Errorf("%s: %d, esperaba %d", name, got, want)
	}
}

func paSame(t *testing.T, name, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: la base cambió tras un intento denegado: %q, antes %q", name, got, want)
	}
}

// Agenda: ve y edita tareas de su área; una persona de otra área ni siquiera
// sabe que existen (404), aunque tenga el mismo nivel.
func TestPermisosPorArea_Agenda(t *testing.T) {
	tx, log := securityTx(t)
	const n1 = "a0000000-0000-4000-8000-000000000101"
	d := paSetup(t, tx, n1)
	ctx := context.Background()
	loc, _ := time.LoadLocation("America/Santiago")
	now := time.Date(2026, 10, 14, 15, 0, 0, 0, loc)
	h := &AgendaHandler{Queries: db.New(tx), AuditLog: log, Now: func() time.Time { return now }}

	task := func(name string, kind string, user any, level any) uuid.UUID {
		return insertID(t, tx, `INSERT INTO agenda_tasks (name, area_id, assignee_kind, assignee_user_id, assignee_level_id, recurrence, created_by)
			VALUES ($1, $2, $3, $4, $5, '{"kind":"once","date":"2026-10-14"}', $6) RETURNING id`, name+d.n, d.areaA, kind, user, level, d.jefaA)
	}
	occ := func(taskID uuid.UUID, user, level any) uuid.UUID {
		return insertID(t, tx, `INSERT INTO agenda_occurrences (task_id, due_date, user_id, offered_level_id) VALUES ($1, '2026-10-14', $2, $3) RETURNING id`, taskID, user, level)
	}
	tPer := task("Propia", "person", d.anaA, nil)
	oPer := occ(tPer, d.anaA, nil)
	tLvl := task("Nivel", "level", nil, n1)
	oLvl := occ(tLvl, nil, n1)

	taskState := func(id uuid.UUID) string {
		return paVal(t, tx, `SELECT name||'|'||active||'|'||area_id||'|'||recurrence::text FROM agenda_tasks WHERE id = $1`, id)
	}
	occState := func(id uuid.UUID) string {
		return paVal(t, tx, `SELECT status||'|'||COALESCE(user_id::text,'-')||'|'||COALESCE(closed_by::text,'-') FROM agenda_occurrences WHERE id = $1`, id)
	}
	update := func(name string) string {
		return fmt.Sprintf(`{"name":%q,"areaId":%q,"assigneeKind":"person","assigneeId":%q,"recurrence":{"kind":"once","date":"2026-10-20"}}`, name, d.areaA, d.anaA)
	}

	beforeT, beforePer, beforeLvl := taskState(tPer), occState(oPer), occState(oLvl)
	// Lectura: miembro de A (200), otra área (404), jefatura de otra área (404).
	for name, c := range map[string]struct {
		who  uuid.UUID
		want int
	}{"miembro de A": {d.anaA, 200}, "jefatura de A": {d.jefaA, 200}, "miembro de B": {d.pedroB, 404}, "jefatura de B": {d.jefaB, 404}} {
		code, _ := paReq(h.GetTask, paAs(c.who), "GET", "/x", "", "id", tPer.String())
		paWant(t, "GetTask "+name, code, c.want)
	}
	// Escritura denegada desde otra área: 404 y sin cambios.
	for name, who := range map[string]uuid.UUID{"miembro de B": d.pedroB, "jefatura de B": d.jefaB} {
		code, _ := paReq(h.UpdateTask, paAs(who), "PUT", "/x", update("Hackeada"), "id", tPer.String())
		paWant(t, "UpdateTask "+name, code, 404)
		code, _ = paReq(h.DeleteTask, paAs(who), "DELETE", "/x", "", "id", tPer.String())
		paWant(t, "DeleteTask "+name, code, 404)
		code, _ = paReq(h.Take, paAs(who), "POST", "/x", "", "id", oLvl.String())
		paWant(t, "Take "+name, code, 404)
		code, _ = paReq(h.Done, paAs(who), "POST", "/x", `{"note":"x"}`, "id", oPer.String())
		paWant(t, "Done "+name, code, 404)
	}
	paSame(t, "tarea", taskState(tPer), beforeT)
	paSame(t, "ocurrencia propia", occState(oPer), beforePer)
	paSame(t, "ocurrencia de nivel", occState(oLvl), beforeLvl)

	// Misma área pero sin ser dueña ni jefatura: ve la tarea y no la edita (403).
	code, _ := paReq(h.UpdateTask, paAs(d.anaA), "PUT", "/x", update("Otra"), "id", tPer.String())
	paWant(t, "UpdateTask miembro de A que no la creó", code, 403)
	code, _ = paReq(h.DeleteTask, paAs(d.anaA), "DELETE", "/x", "", "id", tPer.String())
	paWant(t, "DeleteTask miembro de A que no la creó", code, 403)
	paSame(t, "tarea tras 403", taskState(tPer), beforeT)

	// Éxitos del mismo ámbito.
	code, _ = paReq(h.Take, paAs(d.anaA), "POST", "/x", "", "id", oLvl.String())
	paWant(t, "Take miembro de A del nivel ofrecido", code, 200)
	if got := occState(oLvl); !strings.Contains(got, d.anaA.String()) {
		t.Errorf("Take: la ocurrencia no quedó con Ana: %s", got)
	}
	code, _ = paReq(h.Done, paAs(d.anaA), "POST", "/x", `{"note":"listo"}`, "id", oPer.String())
	paWant(t, "Done del responsable", code, 200)
	if got := occState(oPer); !strings.HasPrefix(got, "done|") {
		t.Errorf("Done: %s", got)
	}
	code, body := paReq(h.UpdateTask, paAs(d.jefaA), "PUT", "/x", update("Renombrada"), "id", tPer.String())
	paWant(t, "UpdateTask jefatura de A", code, 200)
	if code != 200 {
		t.Logf("respuesta: %s", body)
	}
	if got := paVal(t, tx, `SELECT name FROM agenda_tasks WHERE id = $1`, tPer); got != "Renombrada" {
		t.Errorf("UpdateTask no guardó el nombre: %q", got)
	}
	code, _ = paReq(h.DeleteTask, paAs(d.jefaA), "DELETE", "/x", "", "id", tLvl.String())
	paWant(t, "DeleteTask jefatura de A", code, 204)
	if got := paVal(t, tx, `SELECT active::text FROM agenda_tasks WHERE id = $1`, tLvl); got != "false" {
		t.Errorf("DeleteTask no desactivó la tarea: %s", got)
	}
	_ = ctx
}

// Inventario: lo ve quien es de un área responsable o no tiene áreas (ve todo);
// lo edita solo un área responsable; desactiva y borra la jefatura del área dueña.
func TestPermisosPorArea_Inventario(t *testing.T) {
	tx, log := securityTx(t)
	d := paSetup(t, tx, "")
	h := &InventoryHandler{Pool: tx, Queries: db.New(tx), AuditLog: log}
	// Sin grupos: el código lo trata como quien ve todo (solo lectura).
	solo := insertID(t, tx, `INSERT INTO users (username, email, password_hash) VALUES ($1, $1 || '@test.local', 'x') RETURNING id`, "sin"+d.n)

	in := func(name string) string {
		return fmt.Sprintf(`{"kind":"server","name":%q,"code":"srv-%s","area":%q,"attributes":{"os":"Ubuntu Server","os_version":"20.04","ram_gb":"32","virtualization":"físico"}}`, name, d.n, d.codeA)
	}
	code, body := paReq(h.Create, paAs(d.jefaA), "POST", "/x", in("SRV original"))
	if code != 200 {
		t.Fatalf("crear el equipo: %d %s", code, body)
	}
	asset := uuid.MustParse(paVal(t, tx, `SELECT id::text FROM assets WHERE code = $1`, "srv-"+d.n))
	state := func() string {
		return paVal(t, tx, `SELECT name||'|'||active||'|'||metadata::text FROM assets WHERE id = $1`, asset)
	}
	events := func() string {
		return paVal(t, tx, `SELECT count(*)::text FROM asset_events WHERE asset_id = $1`, asset)
	}
	id := asset.String()
	before, ev := state(), events()

	for name, c := range map[string]struct {
		who  uuid.UUID
		want int
	}{"miembro de A": {d.anaA, 200}, "miembro de B": {d.pedroB, 404}, "jefatura de B": {d.jefaB, 404}, "sin áreas (ve todo)": {solo, 200}} {
		code, _ := paReq(h.Get, paAs(c.who), "GET", "/x", "", "id", id)
		paWant(t, "Get "+name, code, c.want)
	}
	for name, c := range map[string]struct {
		who  uuid.UUID
		want int
	}{"miembro de B": {d.pedroB, 404}, "jefatura de B": {d.jefaB, 404}, "sin áreas (solo lectura)": {solo, 403}} {
		code, _ := paReq(h.Update, paAs(c.who), "PUT", "/x", in("Hackeado"), "id", id)
		paWant(t, "Update "+name, code, c.want)
	}
	for name, c := range map[string]struct {
		who  uuid.UUID
		want int
	}{"miembro de B": {d.pedroB, 404}, "jefatura de B": {d.jefaB, 404}, "miembro de A sin jefatura": {d.anaA, 403}, "sin áreas": {solo, 403}} {
		code, _ := paReq(h.SetActive, paAs(c.who), "POST", "/x", `{"active":false,"reason":"x"}`, "id", id)
		paWant(t, "SetActive "+name, code, c.want)
		code, _ = paReq(h.Delete, paAs(c.who), "DELETE", "/x", "", "id", id)
		paWant(t, "Delete "+name, code, c.want)
	}
	paSame(t, "equipo", state(), before)
	paSame(t, "historial del equipo", events(), ev)

	code, body = paReq(h.Update, paAs(d.anaA), "PUT", "/x", in("SRV renombrado"), "id", id)
	paWant(t, "Update miembro de A", code, 200)
	if got := paVal(t, tx, `SELECT name FROM assets WHERE id = $1`, asset); got != "SRV renombrado" {
		t.Errorf("Update no guardó (%d %s): %q", code, body, got)
	}
	code, _ = paReq(h.SetActive, paAs(d.jefaA), "POST", "/x", `{"active":false,"reason":"baja"}`, "id", id)
	paWant(t, "SetActive jefatura de A", code, 200)
	if got := paVal(t, tx, `SELECT active::text FROM assets WHERE id = $1`, asset); got != "false" {
		t.Errorf("SetActive no desactivó: %s", got)
	}
}

// Directorio (sin prueba: no hay nada que afirmar entre áreas): no restringe por área a propósito. Contactos y canales los ve
// cualquier usuario con el módulo, y borrar exige admin o la capacidad
// directory:delete (directory_write.go, Delete), no pertenecer a un área.

// Guardias: ver la línea de tiempo es abierto; cambiar una guardia (turnos,
// ajustes, integrantes) solo lo hace la jefatura del área dueña o un admin.
// Nota: crear y editar un turno (CreateSlot/UpdateSlot) responden 400 con el
// mensaje de «no es tu área» (por memberOfCycle) y no 403 como el resto.
func TestPermisosPorArea_Guardias(t *testing.T) {
	tx, log := securityTx(t)
	d := paSetup(t, tx, "")
	h := &GuardsHandler{Pool: tx, Queries: db.New(tx), AuditLog: log}

	team := insertID(t, tx, `INSERT INTO teams (name, slug, kind, audience, area_id) VALUES ('Guardia '||$1::text, 'g-'||$1::text, 'oncall', 'internal', $2) RETURNING id`, d.n, d.areaA)
	member := insertID(t, tx, `INSERT INTO team_members (team_id, user_id) VALUES ($1, $2) RETURNING id`, team, d.anaA)
	cycle := insertID(t, tx, `INSERT INTO rotation_cycles (team_id, start_day_of_week, start_time_utc) VALUES ($1, 1, '12:00') RETURNING id`, team)
	slot := insertID(t, tx, `INSERT INTO rotation_slots (cycle_id, team_member_id, week_start_date, week_end_date, starts_at, ends_at)
		VALUES ($1, $2, '2027-03-01', '2027-03-08', '2027-03-01T12:00:00Z', '2027-03-08T12:00:00Z') RETURNING id`, cycle, member)
	slotState := func() string {
		return paVal(t, tx, `SELECT starts_at::text||'|'||ends_at::text FROM rotation_slots WHERE id = $1`, slot)
	}
	slotCount := func() string {
		return paVal(t, tx, `SELECT count(*)::text FROM rotation_slots WHERE cycle_id = $1`, cycle)
	}
	cycleState := func() string {
		return paVal(t, tx, `SELECT must_be_covered::text||'|'||start_day_of_week FROM rotation_cycles WHERE id = $1`, cycle)
	}
	memberActive := func() string { return paVal(t, tx, `SELECT active::text FROM team_members WHERE id = $1`, member) }
	before, count, cyc := slotState(), slotCount(), cycleState()

	slotBody := fmt.Sprintf(`{"cycleId":%q,"teamMemberId":%q,"startsAt":"2027-03-02T12:00:00Z","endsAt":"2027-03-09T12:00:00Z"}`, cycle, member)
	cfg := `{"mustBeCovered":true,"changeDay":3}`
	for name, who := range map[string]uuid.UUID{"jefatura de B": d.jefaB, "miembro de B": d.pedroB, "miembro de A sin jefatura": d.anaA} {
		code, _ := paReq(h.CreateSlot, paAs(who), "POST", "/x", slotBody)
		paWant(t, "CreateSlot "+name, code, 400)
		code, _ = paReq(h.UpdateSlot, paAs(who), "PUT", "/x", slotBody, "id", slot.String())
		paWant(t, "UpdateSlot "+name, code, 400)
		code, _ = paReq(h.DeleteSlot, paAs(who), "DELETE", "/x", "", "id", slot.String())
		paWant(t, "DeleteSlot "+name, code, 403)
		code, _ = paReq(h.UpdateGuard, paAs(who), "PATCH", "/x", cfg, "cycleId", cycle.String())
		paWant(t, "UpdateGuard "+name, code, 403)
		code, _ = paReq(h.AddMember, paAs(who), "POST", "/x", fmt.Sprintf(`{"userId":%q}`, d.jefaA), "cycleId", cycle.String())
		paWant(t, "AddMember "+name, code, 403)
		code, _ = paReq(h.RemoveMember, paAs(who), "DELETE", "/x", "", "cycleId", cycle.String(), "memberId", member.String())
		paWant(t, "RemoveMember "+name, code, 403)
	}
	paSame(t, "turno", slotState(), before)
	paSame(t, "cantidad de turnos", slotCount(), count)
	paSame(t, "ajustes de la guardia", cycleState(), cyc)
	paSame(t, "integrante", memberActive(), "true")

	code, body := paReq(h.UpdateSlot, paAs(d.jefaA), "PUT", "/x", slotBody, "id", slot.String())
	paWant(t, "UpdateSlot jefatura de A", code, 200)
	if code == 200 && slotState() == before {
		t.Errorf("UpdateSlot no movió el turno: %s", body)
	}
	code, _ = paReq(h.UpdateGuard, paAs(d.jefaA), "PATCH", "/x", cfg, "cycleId", cycle.String())
	paWant(t, "UpdateGuard jefatura de A", code, 204)
	if got := cycleState(); got != "true|3" {
		t.Errorf("UpdateGuard no guardó: %s", got)
	}
	code, _ = paReq(h.RemoveMember, paAs(d.jefaA), "DELETE", "/x", "", "cycleId", cycle.String(), "memberId", member.String())
	paWant(t, "RemoveMember jefatura de A", code, 204)
	code, _ = paReq(h.DeleteSlot, paAs(d.jefaA), "DELETE", "/x", "", "id", slot.String())
	paWant(t, "DeleteSlot jefatura de A", code, 204)
	if slotCount() != "0" {
		t.Errorf("DeleteSlot no borró el turno")
	}
}

// Avisos: las notificaciones (incluidos los avisos) son de cada persona;
// marcar leídas las de otra no hace nada. Enviar avisos a un área se decide
// por capacidad (canSendNotices), no por pertenecer al área.
func TestPermisosPorArea_Avisos(t *testing.T) {
	tx, log := securityTx(t)
	d := paSetup(t, tx, "")
	h := &NotificationsHandler{Queries: db.New(tx), AuditLog: log}
	mine := insertID(t, tx, `INSERT INTO notifications (user_id, kind, title) VALUES ($1, 'notice', 'Aviso de A') RETURNING id`, d.anaA)
	unread := func() string {
		return paVal(t, tx, `SELECT (read_at IS NULL)::text FROM notifications WHERE id = $1`, mine)
	}

	// Pedro (B) intenta marcarla, tanto por id como «todas».
	for _, body := range []string{fmt.Sprintf(`{"ids":[%q]}`, mine), `{}`} {
		code, _ := paReq(h.Read, paAs(d.pedroB), "POST", "/x", body)
		paWant(t, "Read ajena "+body, code, 200)
		paSame(t, "notificación de Ana", unread(), "true")
	}
	if code, _ := paReq(h.List, paAs(d.pedroB), "GET", "/x", ""); code != 200 {
		t.Errorf("List de Pedro: %d", code)
	} else if _, out := paReq(h.List, paAs(d.pedroB), "GET", "/x", ""); strings.Contains(out, mine.String()) {
		t.Errorf("Pedro ve la notificación de Ana: %s", out)
	}
	code, _ := paReq(h.Read, paAs(d.anaA), "POST", "/x", fmt.Sprintf(`{"ids":[%q]}`, mine))
	paWant(t, "Read propia", code, 200)
	if got := unread(); got != "false" {
		t.Errorf("Ana no pudo marcar la suya: %s", got)
	}
}

// Escalamiento: cada área ve y edita solo sus políticas; la jefatura del área
// dueña (o un admin) las cambia. Resolve va por módulo y no se prueba aquí.
func TestPermisosPorArea_Escalamiento(t *testing.T) {
	tx, log := securityTx(t)
	d := paSetup(t, tx, "")
	h := &EscalationHandler{DB: tx, Queries: db.New(tx), AuditLog: log}
	org := insertID(t, tx, `INSERT INTO organizations (name, code) VALUES ('Orion '||$1::text, 'or'||$1::text) RETURNING id`, d.n)
	svc := insertID(t, tx, `INSERT INTO services (organization_id, name, code) VALUES ($1, 'Svc', 'svc'||$2::text) RETURNING id`, org, d.n)
	pol := insertID(t, tx, `INSERT INTO escalation_policies (service_id, area_id) VALUES ($1, $2) RETURNING id`, svc, d.areaA)
	state := func() string {
		return paVal(t, tx, `SELECT area_id::text||'|'||COALESCE(reminder,'-')||'|'||active||'|'||(SELECT count(*) FROM escalation_steps WHERE policy_id = $1) FROM escalation_policies WHERE id = $1`, pol)
	}
	before := state()
	id := pol.String()
	list := "/x?serviceId=" + svc.String()

	// Lectura: A la ve, B no (la lista sale vacía).
	for name, c := range map[string]struct {
		who  uuid.UUID
		seen bool
	}{"miembro de A": {d.anaA, true}, "jefatura de A": {d.jefaA, true}, "miembro de B": {d.pedroB, false}, "jefatura de B": {d.jefaB, false}} {
		code, out := paReq(h.ListPolicies, paAs(c.who), "GET", list, "")
		paWant(t, "ListPolicies "+name, code, 200)
		if got := strings.Contains(out, id); got != c.seen {
			t.Errorf("ListPolicies %s: ve la política=%v, esperaba %v", name, got, c.seen)
		}
	}
	// Escritura: todo 403 para B y para el miembro de A sin jefatura.
	step := `{"mode":"unique","waitBeforeEscalateMinutes":5,"title":"x"}`
	for name, who := range map[string]uuid.UUID{"miembro de B": d.pedroB, "jefatura de B": d.jefaB, "miembro de A sin jefatura": d.anaA} {
		code, _ := paReq(h.PatchPolicy, paAs(who), "PATCH", "/x", `{"reminder":"hackeado"}`, "id", id)
		paWant(t, "PatchPolicy recordatorio "+name, code, 403)
		code, _ = paReq(h.PatchPolicy, paAs(who), "PATCH", "/x", fmt.Sprintf(`{"area":%q}`, d.codeB), "id", id)
		paWant(t, "PatchPolicy cambiar de área "+name, code, 403)
		code, _ = paReq(h.AddStep, paAs(who), "POST", "/x", step, "id", id)
		paWant(t, "AddStep "+name, code, 403)
		code, _ = paReq(h.DeletePolicy, paAs(who), "DELETE", "/x", "", "id", id)
		paWant(t, "DeletePolicy "+name, code, 403)
	}
	paSame(t, "política", state(), before)

	code, _ := paReq(h.PatchPolicy, paAs(d.jefaA), "PATCH", "/x", `{"reminder":"avisar"}`, "id", id)
	paWant(t, "PatchPolicy jefatura de A", code, 204)
	if got := paVal(t, tx, `SELECT reminder FROM escalation_policies WHERE id = $1`, pol); got != "avisar" {
		t.Errorf("PatchPolicy no guardó el recordatorio: %q", got)
	}
	code, _ = paReq(h.DeletePolicy, paAs(d.jefaA), "DELETE", "/x", "", "id", id)
	paWant(t, "DeletePolicy jefatura de A", code, 204)
	if got := paVal(t, tx, `SELECT count(*)::text FROM escalation_policies WHERE id = $1`, pol); got != "0" {
		t.Errorf("DeletePolicy no borró la política")
	}
}

// Escalamiento por nivel (pedido del dueño): N2 o más edita el escalamiento
// de su área sin ser jefatura; N1 no; un N2 de otra área tampoco. Las
// guardias siguen siendo solo de la jefatura.
func TestPermisosPorArea_EscalamientoPorNivel(t *testing.T) {
	for _, c := range []struct {
		level  string
		canA   bool
		status int
	}{{"n1", false, 403}, {"n2", true, 201}, {"n3", true, 201}} {
		t.Run(c.level, func(t *testing.T) {
			tx, log := securityTx(t)
			level := paVal(t, tx, `SELECT id::text FROM levels WHERE code = $1`, c.level)
			paVal(t, tx, `UPDATE app_config SET soc_module_enabled = true RETURNING 'ok'`)
			d := paSetup(t, tx, level)
			h := &EscalationHandler{DB: tx, Queries: db.New(tx), AuditLog: log, Modules: &repository.ModuleAccess{Queries: db.New(tx)}}
			org := insertID(t, tx, `INSERT INTO organizations (name, code) VALUES ('Orion '||$1::text, 'or'||$1::text) RETURNING id`, d.n)
			svc := insertID(t, tx, `INSERT INTO services (organization_id, name, code) VALUES ($1, 'Svc', 'svc'||$2::text) RETURNING id`, org, d.n)
			pol := insertID(t, tx, `INSERT INTO escalation_policies (service_id, area_id) VALUES ($1, $2) RETURNING id`, svc, d.areaA).String()
			step := `{"mode":"unique","waitBeforeEscalateMinutes":5,"title":"x"}`

			code, _ := paReq(h.AddStep, paAs(d.pedroB), "POST", "/x", step, "id", pol)
			paWant(t, "AddStep "+c.level+" de otra área", code, 403)
			code, _ = paReq(h.AddStep, paAs(d.anaA), "POST", "/x", step, "id", pol)
			paWant(t, "AddStep "+c.level+" de A", code, c.status)

			code, out := paReq(h.Resolve, paAs(d.anaA), "GET", "/x?serviceId="+svc.String(), "")
			if code != 200 || strings.Contains(out, `"canEdit":true`) != c.canA {
				t.Errorf("Resolve %s: canEdit esperado %v: %s", c.level, c.canA, out)
			}

			g := &GuardsHandler{Pool: tx, Queries: db.New(tx), AuditLog: log}
			team := insertID(t, tx, `INSERT INTO teams (name, slug, kind, audience, area_id) VALUES ('Guardia '||$1::text, 'g-'||$1::text, 'oncall', 'internal', $2) RETURNING id`, d.n, d.areaA)
			cycle := insertID(t, tx, `INSERT INTO rotation_cycles (team_id, start_day_of_week, start_time_utc) VALUES ($1, 1, '12:00') RETURNING id`, team)
			code, _ = paReq(g.UpdateGuard, paAs(d.anaA), "PATCH", "/x", `{"mustBeCovered":true}`, "cycleId", cycle.String())
			paWant(t, "UpdateGuard "+c.level+" sin jefatura", code, 403)
		})
	}
}
