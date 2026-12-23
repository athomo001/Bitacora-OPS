//go:build integration

// Admin de departamento y pizarrón por departamento (spec/16 §3.7.2 y §3.7.6,
// fase 6): el admin de un departamento lista, crea y edita la gente con rol
// usuario de sus áreas (y la que no tiene área), sus grupos y su ubicación;
// lo demás de la persona se mantiene. Cada departamento tiene su pizarrón.
// Por perfil, en una transacción que se deshace.
//
//	BITACORA_TEST_DSN="postgres://…" go test -tags=integration ./internal/handler/ -run TestAdminDepartamento
package handler

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
)

func TestAdminDepartamento(t *testing.T) {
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

	// CDC (SOC y NOC) y TI; la admin de TI está en TI.
	soc, noc := uuid.MustParse(areaSOCID), uuid.MustParse(areaNOCID)
	cdcName, tiName := "CDC "+n, "TI "+n
	cdc := insertID(t, tx, `INSERT INTO departments (name) VALUES ($1) RETURNING id`, cdcName)
	dti := insertID(t, tx, `INSERT INTO departments (name) VALUES ($1) RETURNING id`, tiName)
	exec(`UPDATE areas SET department_id = $1, active = true WHERE id IN ($2, $3)`, cdc, soc, noc)
	tiCode := "ti" + n
	ti := insertID(t, tx, `INSERT INTO areas (code, name, department_id) VALUES ($1, 'TI '||$1, $2) RETURNING id`, tiCode, dti)
	group := func(code string, area uuid.UUID) uuid.UUID {
		g := insertID(t, tx, `INSERT INTO permission_groups (code, name, capabilities, profile) VALUES ($1, $1, '{}', 'resolutor') RETURNING id`, code+n)
		insertID(t, tx, `INSERT INTO permission_group_areas (permission_group_id, area_id) VALUES ($1, $2) RETURNING area_id`, g, area)
		return g
	}
	gSOC, gTI := group("gso", soc), group("gti", ti)
	user := func(name string, groups ...uuid.UUID) uuid.UUID {
		u := insertID(t, tx, `INSERT INTO users (username, email, password_hash) VALUES ($1, $1 || '@test.local', 'x') RETURNING id`, name+n)
		for _, g := range groups {
			insertID(t, tx, `INSERT INTO user_permission_groups (user_id, permission_group_id) VALUES ($1, $2) RETURNING user_id`, u, g)
		}
		return u
	}
	as := func(id uuid.UUID, role string) context.Context {
		return middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: id, Username: "u", Role: role})
	}
	ada, sofia, tomas, mixta, nadie := user("ad", gTI), user("so", gSOC), user("to", gTI), user("mx", gSOC, gTI), user("na")
	exec(`INSERT INTO department_admins (department_id, user_id) VALUES ($1, $2)`, dti, ada)
	adminTI, enSOC, enTI := as(ada, "user"), as(sofia, "user"), as(tomas, "user")
	admin, auditor := as(uuid.New(), "admin"), as(uuid.New(), "auditor")
	areasOf := func(id uuid.UUID) []string {
		t.Helper()
		codes, err := q.ListUserAreaCodes(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(codes)
		return codes
	}

	users := &UsersHandler{Pool: tx, Queries: q, AuditLog: log}
	groups := &PermissionGroupsHandler{Queries: q, AuditLog: log}
	place := &PlacementHandler{Pool: tx, Queries: q, AuditLog: log}
	areas := &AreasHandler{Pool: tx, Queries: q, AuditLog: log}
	depts := &DepartmentsHandler{Pool: tx, Queries: q, AuditLog: log}
	notes := &NotesHandler{Queries: q, AuditLog: log}

	// ===== Quién es admin de departamento =====
	if _, body := paReq(groups.MyCapabilities, adminTI, "GET", "/api/users/me/capabilities", ""); !strings.Contains(body, `"departmentAdmin":true`) {
		t.Errorf("la admin de TI se sabe admin de departamento: %s", body)
	}
	if _, body := paReq(groups.MyCapabilities, enTI, "GET", "/api/users/me/capabilities", ""); !strings.Contains(body, `"departmentAdmin":false`) {
		t.Errorf("Tomás no es admin de departamento: %s", body)
	}

	// ===== Usuarios: la gente de sus áreas y la que no tiene área =====
	code, body := paReq(users.List, adminTI, "GET", "/api/users", "")
	if code != 200 || !strings.Contains(body, `"to`+n+`"`) || !strings.Contains(body, `"mx`+n+`"`) || !strings.Contains(body, `"na`+n+`"`) || strings.Contains(body, `"so`+n+`"`) {
		t.Errorf("la admin de TI ve a TI y a quien no tiene área, no a SOC: %d %s", code, body)
	}
	for name, who := range map[string]context.Context{"Tomás": enTI, "auditor": auditor, "SOC": enSOC} {
		paWant(t, name+" lista usuarios", func() int { c, _ := paReq(users.List, who, "GET", "/api/users", ""); return c }(), 403)
	}
	if code, body := paReq(users.List, admin, "GET", "/api/users", ""); code != 200 || !strings.Contains(body, `"so`+n+`"`) {
		t.Errorf("el admin ve a todos: %d %s", code, body)
	}
	if code, body := paReq(areas.List, adminTI, "GET", "/api/areas", ""); code != 200 || !strings.Contains(body, `"`+tiCode+`"`) || strings.Contains(body, `"soc"`) {
		t.Errorf("la admin de TI ve solo las áreas de TI: %d %s", code, body)
	}
	paWant(t, "niveles", func() int { c, _ := paReq(areas.ListLevels, adminTI, "GET", "/api/levels", ""); return c }(), 200)

	newUser := func(role string) string {
		return `{"username":"nu` + role + n + `","email":"nu` + role + n + `@test.local","password":"una-clave-de-12-o-mas","role":"` + role + `"}`
	}
	paWant(t, "crea un admin", func() int { c, _ := paReq(users.Create, adminTI, "POST", "/api/users", newUser("admin")); return c }(), 403)
	paWant(t, "crea un usuario", func() int { c, _ := paReq(users.Create, adminTI, "POST", "/api/users", newUser("user")); return c }(), 201)

	paWant(t, "edita a SOC", func() int {
		c, _ := paReq(users.Patch, adminTI, "PATCH", "/api/users/x", `{"cargoLabel":"N1"}`, "id", sofia.String())
		return c
	}(), 404)
	paWant(t, "edita a TI", func() int {
		c, _ := paReq(users.Patch, adminTI, "PATCH", "/api/users/x", `{"cargoLabel":"N1"}`, "id", tomas.String())
		return c
	}(), 200)
	paWant(t, "da rol auditor", func() int {
		c, _ := paReq(users.Patch, adminTI, "PATCH", "/api/users/x", `{"role":"auditor"}`, "id", tomas.String())
		return c
	}(), 403)

	// ===== Grupos: de sus áreas y sin permisos compartidos =====
	paWant(t, "grupo de SOC", func() int {
		c, _ := paReq(groups.Create, adminTI, "POST", "/api/permission-groups", `{"code":"x`+n+`","name":"X","areas":["soc"]}`)
		return c
	}(), 403)
	paWant(t, "grupo CSM", func() int {
		c, _ := paReq(groups.Create, adminTI, "POST", "/api/permission-groups", `{"code":"x`+n+`","name":"X","areas":["`+tiCode+`"],"capabilities":["csm"]}`)
		return c
	}(), 403)
	code, body = paReq(groups.Create, adminTI, "POST", "/api/permission-groups", `{"code":"n2`+n+`","name":"TI N2","areas":["`+tiCode+`"],"capabilities":["area:lead"]}`)
	var created struct{ Data permissionGroupDTO }
	if code != 201 || json.Unmarshal([]byte(body), &created) != nil {
		t.Fatalf("la admin de TI crea un grupo de TI: %d %s", code, body)
	}
	gN2 := created.Data.ID
	if _, body := paReq(groups.List, adminTI, "GET", "/api/permission-groups", ""); !strings.Contains(body, `"n2`+n+`"`) || strings.Contains(body, `"gso`+n+`"`) {
		t.Errorf("la admin de TI ve los grupos de TI: %s", body)
	}
	paWant(t, "edita un grupo de SOC", func() int {
		c, _ := paReq(groups.Patch, adminTI, "PATCH", "/api/permission-groups/x", `{"name":"Y"}`, "id", gSOC.String())
		return c
	}(), 404)
	paWant(t, "lleva su grupo a SOC", func() int {
		c, _ := paReq(groups.Patch, adminTI, "PATCH", "/api/permission-groups/x", `{"areas":["soc"]}`, "id", gN2.String())
		return c
	}(), 403)
	paWant(t, "renombra su grupo", func() int {
		c, _ := paReq(groups.Patch, adminTI, "PATCH", "/api/permission-groups/x", `{"name":"TI Nivel 2"}`, "id", gN2.String())
		return c
	}(), 200)

	// ===== Grupos de una persona: los de otro departamento se mantienen =====
	paWant(t, "le da un grupo de SOC", func() int {
		c, _ := paReq(groups.ReplaceUserGroups, adminTI, "PUT", "/x", `{"permissionGroupIds":["`+gSOC.String()+`"]}`, "id", mixta.String())
		return c
	}(), 403)
	code, body = paReq(groups.ReplaceUserGroups, adminTI, "PUT", "/x", `{"permissionGroupIds":["`+gN2.String()+`"]}`, "id", mixta.String())
	if code != 200 || strings.Contains(body, `"gso`+n+`"`) {
		t.Errorf("cambia los grupos de TI de la persona mixta (sin mostrar los de SOC): %d %s", code, body)
	}
	if got := areasOf(mixta); !slices.Equal(got, []string{"soc", tiCode}) {
		t.Errorf("la persona mixta sigue en SOC y queda en TI: %v", got)
	}
	if _, body := paReq(groups.ListUserGroups, adminTI, "GET", "/x", "", "id", mixta.String()); strings.Contains(body, `"gso`+n+`"`) || !strings.Contains(body, `"n2`+n+`"`) {
		t.Errorf("la admin de TI ve solo los grupos de TI de la persona: %s", body)
	}

	// ===== Ubicación: sus áreas; lo demás de la persona se mantiene =====
	if code, body := paReq(place.Get, adminTI, "GET", "/x", "", "id", mixta.String()); code != 200 || strings.Contains(body, `"soc"`) || !strings.Contains(body, tiCode) {
		t.Errorf("la admin de TI ve la ubicación en TI: %d %s", code, body)
	}
	paWant(t, "ubica a SOC", func() int {
		c, _ := paReq(place.Put, adminTI, "PUT", "/x", `{"areas":[],"extras":[]}`, "id", sofia.String())
		return c
	}(), 404)
	paWant(t, "pone a alguien en SOC", func() int {
		c, _ := paReq(place.Put, adminTI, "PUT", "/x", `{"areas":[{"code":"soc","levelId":"","lead":false}],"extras":[]}`, "id", nadie.String())
		return c
	}(), 403)
	paWant(t, "ubica a quien no tiene área", func() int {
		c, _ := paReq(place.Put, adminTI, "PUT", "/x", `{"areas":[{"code":"`+tiCode+`","levelId":"","lead":false}],"extras":[]}`, "id", nadie.String())
		return c
	}(), 200)
	if got := areasOf(nadie); !slices.Equal(got, []string{tiCode}) {
		t.Errorf("queda en TI: %v", got)
	}
	paWant(t, "saca de TI a la persona mixta", func() int {
		c, _ := paReq(place.Put, adminTI, "PUT", "/x", `{"areas":[],"extras":[]}`, "id", mixta.String())
		return c
	}(), 200)
	if got := areasOf(mixta); !slices.Equal(got, []string{"soc"}) {
		t.Errorf("la persona mixta sigue en SOC: %v", got)
	}

	// ===== Pizarrón por departamento =====
	board := func(c context.Context, url string) boardDTO {
		t.Helper()
		code, body := paReq(notes.GetAdmin, c, "GET", url, "")
		var out struct{ Data boardDTO }
		if code != 200 || json.Unmarshal([]byte(body), &out) != nil {
			t.Fatalf("pizarrón: %d %s", code, body)
		}
		return out.Data
	}
	if b := board(enSOC, "/api/notes/admin"); b.DepartmentName != cdcName || b.CanEdit {
		t.Errorf("SOC ve el de CDC y no lo edita: %+v", b)
	}
	if b := board(adminTI, "/api/notes/admin"); b.DepartmentName != tiName || !b.CanEdit {
		t.Errorf("la admin de TI edita el de TI: %+v", b)
	}
	paWant(t, "SOC escribe", func() int {
		c, _ := paReq(notes.PutAdmin, enSOC, "PUT", "/api/notes/admin", `{"content":"x","departmentId":"`+cdc.String()+`"}`)
		return c
	}(), 403)
	paWant(t, "la admin de TI escribe en CDC", func() int {
		c, _ := paReq(notes.PutAdmin, adminTI, "PUT", "/api/notes/admin", `{"content":"x","departmentId":"`+cdc.String()+`"}`)
		return c
	}(), 403)
	paWant(t, "la admin de TI escribe el general", func() int {
		c, _ := paReq(notes.PutAdmin, adminTI, "PUT", "/api/notes/admin", `{"content":"x"}`)
		return c
	}(), 403)
	paWant(t, "la admin de TI escribe en TI", func() int {
		c, _ := paReq(notes.PutAdmin, adminTI, "PUT", "/api/notes/admin", `{"content":"cambio de ventana `+n+`","departmentId":"`+dti.String()+`"}`)
		return c
	}(), 200)
	if b := board(enTI, "/api/notes/admin"); !strings.Contains(b.Content, n) || b.CanEdit {
		t.Errorf("Tomás lee el de TI: %+v", b)
	}
	if b := board(enSOC, "/api/notes/admin"); strings.Contains(b.Content, n) {
		t.Errorf("SOC no ve el de TI: %+v", b)
	}
	if b := board(admin, "/api/notes/admin?department="+dti.String()); !strings.Contains(b.Content, n) || !b.CanEdit || len(b.Departments) < 2 {
		t.Errorf("el admin elige el de TI: %+v", b)
	}
	if b := board(auditor, "/api/notes/admin?department="+dti.String()); !strings.Contains(b.Content, n) || b.CanEdit {
		t.Errorf("el auditor lee el de TI: %+v", b)
	}
	// (nadie ya quedó en TI: otra persona sin áreas)
	if b := board(as(user("sa"), "user"), "/api/notes/admin"); b.DepartmentID != nil || b.CanEdit || strings.Contains(b.Content, n) {
		t.Errorf("sin departamento, el general en solo lectura: %+v", b)
	}

	// ===== Departamentos: el admin elige a los admins =====
	if code, body := paReq(depts.List, admin, "GET", "/api/departments", ""); code != 200 || !strings.Contains(body, `"admins":[{"id":"`+ada.String()) {
		t.Errorf("la lista muestra a la admin de TI: %d %s", code, body)
	}
	paWant(t, "admin de departamento con rol auditor", func() int {
		aud := user("au")
		exec(`UPDATE users SET role = 'auditor' WHERE id = $1`, aud)
		c, _ := paReq(depts.SetAdmins, admin, "PUT", "/x", `{"userIds":["`+aud.String()+`"]}`, "id", dti.String())
		return c
	}(), 400)
	paWant(t, "cambia la admin de TI", func() int {
		c, _ := paReq(depts.SetAdmins, admin, "PUT", "/x", `{"userIds":["`+tomas.String()+`"]}`, "id", dti.String())
		return c
	}(), 200)
	paWant(t, "la anterior ya no administra", func() int { c, _ := paReq(users.List, adminTI, "GET", "/api/users", ""); return c }(), 403)
	paWant(t, "Tomás administra", func() int { c, _ := paReq(users.List, enTI, "GET", "/api/users", ""); return c }(), 200)
}
