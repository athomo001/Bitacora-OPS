//go:build integration

// Turnos, checklists, Dotación, reportes y guardias por departamento
// (spec/16 §3.7, fase 4, migración 000082), por perfil (SOC, NOC, TI, sin
// áreas, auditor y admin), dentro de una transacción que se deshace.
//
//	BITACORA_TEST_DSN="postgres://…" go test -tags=integration ./internal/handler/ -run TestTurnos_PorDepartamento
package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
)

func TestTurnos_PorDepartamento(t *testing.T) {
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
	nadie := insertID(t, tx, `INSERT INTO users (username, email, password_hash) VALUES ($1, $1 || '@test.local', 'x') RETURNING id`, "na"+n)
	enSOC, enNOC, enTI, sinAreas := as(sofia, "user"), as(nico, "user"), as(tomas, "user"), as(nadie, "user")
	admin, auditor := as(uuid.New(), "admin"), as(uuid.New(), "auditor")
	data := func(name string, code int, body string, out any) {
		t.Helper()
		wrap := struct{ Data any }{out}
		if code != 200 && code != 201 || json.Unmarshal([]byte(body), &wrap) != nil {
			t.Fatalf("%s: %d %s", name, code, body)
		}
	}

	// ===== Turnos: área dueña (lo existente, SOC) y se ven en su departamento =====
	rot := &RotationHandler{Queries: q, AuditLog: log}
	shiftCDC := insertID(t, tx, `INSERT INTO work_shifts (name, start_time, end_time) VALUES ('Día '||$1::text, '08:00', '20:00') RETURNING id`, n)
	var created workShiftDTO
	code, body := paReq(rot.CreateWorkShift, admin, "POST", "/x", `{"name":"TI `+n+`","startTime":"09:00","endTime":"18:00","area":"`+tiCode+`"}`)
	data("turno de TI", code, body, &created)
	shiftTI := created.ID
	if created.Area != tiCode {
		t.Errorf("el turno nuevo queda en TI: %q", created.Area)
	}
	shifts := func(who context.Context) []uuid.UUID {
		t.Helper()
		var out []workShiftDTO
		code, body := paReq(rot.ListWorkShifts, who, "GET", "/api/work-shifts", "")
		data("turnos", code, body, &out)
		var ids []uuid.UUID
		for _, s := range out {
			if s.ID == shiftCDC || s.ID == shiftTI {
				ids = append(ids, s.ID)
			}
		}
		return ids
	}
	for name, c := range map[string]struct {
		who  context.Context
		want []uuid.UUID
	}{
		"SOC ve el de CDC":  {enSOC, []uuid.UUID{shiftCDC}},
		"NOC ve el de CDC":  {enNOC, []uuid.UUID{shiftCDC}},
		"TI ve el suyo":     {enTI, []uuid.UUID{shiftTI}},
		"sin áreas, nada":   {sinAreas, nil},
		"el auditor, todos": {auditor, []uuid.UUID{shiftCDC, shiftTI}},
	} {
		if got := shifts(c.who); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, esperaba %v", name, got, c.want)
		}
	}
	var patched workShiftDTO
	code, body = paReq(rot.PatchWorkShift, admin, "PATCH", "/x", `{"area":"noc"}`, "id", shiftCDC.String())
	data("cambiar el área del turno", code, body, &patched)
	if patched.Area != "noc" || !slices.Equal(shifts(enSOC), []uuid.UUID{shiftCDC}) {
		t.Errorf("pasarlo a NOC lo deja en CDC: %q", patched.Area)
	}

	// ===== Checklists y cierres: el área de su turno =====
	ck := &ChecklistsHandler{Pool: tx, Queries: q, AuditLog: log}
	tmpl := insertID(t, tx, `INSERT INTO checklist_templates (name) VALUES ('Plantilla '||$1::text) RETURNING id`, n)
	check := func(shift uuid.UUID, kind string) uuid.UUID {
		return insertID(t, tx, `INSERT INTO shift_checks (checklist_template_id, user_id, work_shift_id, check_type) VALUES ($1, $2, $3, $4) RETURNING id`, tmpl, sofia, shift, kind)
	}
	checkCDC, checkTI := check(shiftCDC, "cierre"), check(shiftTI, "cierre")
	// El de TI es el último de todos: sin el filtro, SOC lo recibiría en el relevo.
	closureCDC := insertID(t, tx, `INSERT INTO shift_closures (user_id, shift_start_at, shift_end_at, closure_check_id) VALUES ($1, now(), now() + interval '1 hour', $2) RETURNING id`, sofia, checkCDC)
	closureTI := insertID(t, tx, `INSERT INTO shift_closures (user_id, shift_start_at, shift_end_at, closure_check_id) VALUES ($1, now(), now() + interval '2 hours', $2) RETURNING id`, tomas, checkTI)
	checks := func(who context.Context) []uuid.UUID {
		t.Helper()
		var out []shiftCheckDTO
		code, body := paReq(ck.List, who, "GET", "/api/shift-checks", "")
		data("checklists", code, body, &out)
		var ids []uuid.UUID
		for _, c := range out {
			if c.ID == checkCDC || c.ID == checkTI {
				ids = append(ids, c.ID)
			}
		}
		return ids
	}
	if got := checks(enSOC); !slices.Equal(got, []uuid.UUID{checkCDC}) {
		t.Errorf("SOC ve los checklists de CDC: %v", got)
	}
	if got := checks(enTI); !slices.Equal(got, []uuid.UUID{checkTI}) {
		t.Errorf("TI ve los suyos: %v", got)
	}
	if got := checks(auditor); len(got) != 2 {
		t.Errorf("el auditor ve todos: %v", got)
	}
	handover := func(who context.Context) uuid.UUID {
		t.Helper()
		var out struct{ PreviousClosure *shiftClosureDTO }
		code, body := paReq(ck.Handover, who, "GET", "/api/shift-checks/handover", "")
		data("relevo", code, body, &out)
		if out.PreviousClosure == nil {
			return uuid.Nil
		}
		return out.PreviousClosure.ID
	}
	if got := handover(enSOC); got != closureCDC {
		t.Errorf("el relevo de SOC es el último cierre de CDC: %v", got)
	}
	if got := handover(enTI); got != closureTI {
		t.Errorf("el relevo de TI es el suyo: %v", got)
	}
	if got := handover(sinAreas); got != uuid.Nil {
		t.Errorf("sin áreas no hay relevo: %v", got)
	}
	if code, _ := paReq(ck.ShiftStats, enSOC, "GET", "/x?workShiftId="+shiftTI.String(), ""); code != 404 {
		t.Errorf("SOC lee las cifras del turno de TI: %d", code)
	}
	if code, body := paReq(ck.ShiftStats, enTI, "GET", "/x?workShiftId="+shiftTI.String(), ""); code != 200 {
		t.Errorf("TI lee las de su turno: %d %s", code, body)
	}
	if code, body := paReq(ck.Create, enSOC, "POST", "/x", `{"checklistTemplateId":"`+tmpl.String()+`","workShiftId":"`+shiftTI.String()+`","checkType":"inicio","services":[]}`); code != 404 || !strings.Contains(body, "turno") {
		t.Errorf("SOC abre un checklist en el turno de TI: %d %s", code, body)
	}
	if code, _ := paReq(ck.Close, enSOC, "POST", "/x", `{"closureCheckId":"`+checkTI.String()+`"}`); code != 404 {
		t.Errorf("SOC cierra el turno de TI: %d", code)
	}
	if code, _ := paReq(ck.Acknowledge, enSOC, "POST", "/x", "", "id", closureTI.String()); code != 404 {
		t.Errorf("SOC confirma el relevo de TI: %d", code)
	}
	if code, body := paReq(ck.Acknowledge, enTI, "POST", "/x", "", "id", closureTI.String()); code != 200 {
		t.Errorf("TI confirma su relevo: %d %s", code, body)
	}

	// ===== Reportes enviados: el área de quien envía =====
	accOf := func(who context.Context) areaAccess {
		t.Helper()
		acc, err := loadAreaAccess(who, q)
		if err != nil {
			t.Fatal(err)
		}
		return acc
	}
	for name, c := range map[string]struct {
		who  context.Context
		want uuid.UUID
	}{"SOC envía desde SOC": {enSOC, soc}, "NOC, desde NOC": {enNOC, noc}, "TI, desde TI": {enTI, ti}, "el admin, desde SOC": {admin, soc}} {
		if got := accOf(c.who).defaultArea(soc); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	rp := &ReportsHandler{Queries: q, AuditLog: log}
	reportCDC := insertID(t, tx, `INSERT INTO report_history (kind, title, html) VALUES ('incident', 'CDC '||$1::text, '<p>a</p>') RETURNING id`, n)
	reportTI := insertID(t, tx, `INSERT INTO report_history (kind, title, html, area_id) VALUES ('incident', 'TI '||$1::text, '<p>b</p>', $2) RETURNING id`, n, ti)
	reports := func(who context.Context) []uuid.UUID {
		t.Helper()
		var out []reportHistoryDTO
		code, body := paReq(rp.History, who, "GET", "/api/reports/history", "")
		data("historial", code, body, &out)
		var ids []uuid.UUID
		for _, r := range out {
			if r.ID == reportCDC || r.ID == reportTI {
				ids = append(ids, r.ID)
			}
		}
		return ids
	}
	if got := reports(enNOC); !slices.Equal(got, []uuid.UUID{reportCDC}) {
		t.Errorf("NOC ve los reportes de CDC: %v", got)
	}
	if got := reports(enTI); !slices.Equal(got, []uuid.UUID{reportTI}) {
		t.Errorf("TI ve los suyos: %v", got)
	}
	if code, _ := paReq(rp.HistoryItem, enSOC, "GET", "/x", "", "id", reportTI.String()); code != 404 {
		t.Errorf("SOC abre un reporte de TI: %d", code)
	}
	if code, _ := paReq(rp.HistoryItem, auditor, "GET", "/x", "", "id", reportTI.String()); code != 200 {
		t.Errorf("el auditor abre cualquiera: %d", code)
	}

	// ===== Dotación: la gente del departamento; la TV, la de sus áreas =====
	dot := &DotacionHandler{Queries: q, AuditLog: log}
	people := func(who context.Context) []string {
		t.Helper()
		var out matrixDTO
		code, body := paReq(dot.Matrix, who, "GET", "/api/work-shifts/matrix", "")
		data("dotación", code, body, &out)
		var ids []string
		for _, r := range out.Rows {
			if r.UserID == sofia.String() || r.UserID == nico.String() || r.UserID == tomas.String() {
				ids = append(ids, r.UserID)
			}
		}
		slices.Sort(ids)
		return ids
	}
	sorted := func(ids ...uuid.UUID) []string {
		var out []string
		for _, id := range ids {
			out = append(out, id.String())
		}
		slices.Sort(out)
		return out
	}
	for name, c := range map[string]struct {
		who  context.Context
		want []string
	}{
		"SOC ve a CDC":      {enSOC, sorted(sofia, nico)},
		"TI ve a TI":        {enTI, sorted(tomas)},
		"sin áreas, nadie":  {sinAreas, nil},
		"el auditor, todos": {auditor, sorted(sofia, nico, tomas)},
	} {
		if got := people(c.who); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, esperaba %v", name, got, c.want)
		}
	}
	if code, _ := paReq((&PublicLinksHandler{Queries: q, AuditLog: log}).Create, admin, "POST", "/x", `{"kind":"telework","name":"TV"}`); code != 400 {
		t.Errorf("una TV de Dotación sin áreas: %d", code)
	}
	token, hash, err := newShareToken()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreatePublicLink(ctx, db.CreatePublicLinkParams{Slug: teleworkShareSlug, Name: "TV TI", TokenHash: hash, CreatedBy: sofia, AreaIds: []uuid.UUID{ti}}); err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256([]byte(token)); hex.EncodeToString(sum[:]) != hash {
		t.Fatal("hash del token")
	}
	code, body = paReq(dot.PublicTeleworkPage, ctx, "GET", "/p/telework/x", "", "token", token)
	if code != 200 || !strings.Contains(body, "to"+n) || strings.Contains(body, "so"+n) {
		t.Errorf("la TV de TI muestra solo a TI: %d", code)
	}

	// ===== Guardias: las ven todos; las ausencias, solo de sus integrantes =====
	team := insertID(t, tx, `INSERT INTO teams (name, slug, kind, audience, area_id) VALUES ('Guardia '||$1::text, 'g-'||$1::text, 'oncall', 'internal', $2) RETURNING id`, n, ti)
	insertID(t, tx, `INSERT INTO team_members (team_id, user_id) VALUES ($1, $2) RETURNING id`, team, tomas)
	cycle := insertID(t, tx, `INSERT INTO rotation_cycles (team_id, start_day_of_week, start_time_utc) VALUES ($1, 1, '12:00') RETURNING id`, team)
	for _, u := range []uuid.UUID{tomas, sofia} {
		exec(`INSERT INTO work_shift_assignments (user_id, assigned_date, condition) VALUES ($1, current_date, 'vacation')`, u)
	}
	gh := &GuardsHandler{Pool: tx, Queries: q, AuditLog: log}
	for name, who := range map[string]context.Context{"SOC": enSOC, "sin áreas": sinAreas, "TI": enTI} {
		var out struct {
			Guards   []guardDTO
			Absences []absenceDTO
		}
		code, body := paReq(gh.Timeline, who, "GET", "/api/guards", "")
		data("guardias de "+name, code, body, &out)
		if !slices.ContainsFunc(out.Guards, func(g guardDTO) bool { return g.CycleID == cycle }) {
			t.Errorf("%s no ve la guardia de TI", name)
		}
		var away []uuid.UUID
		for _, a := range out.Absences {
			if a.UserID == tomas || a.UserID == sofia {
				away = append(away, a.UserID)
			}
		}
		if !slices.Equal(away, []uuid.UUID{tomas}) {
			t.Errorf("%s: ausencias %v, esperaba solo la de la guardia", name, away)
		}
	}

	// Al final: un área inválida (400) no toca la base.
	if code, _ := paReq(rot.CreateWorkShift, admin, "POST", "/x", `{"name":"X","startTime":"09:00","endTime":"18:00","area":"zz`+n+`"}`); code != 400 {
		t.Errorf("turno con un área que no existe: %d", code)
	}
}
