//go:build integration

// Edición de entradas con evidencia, alta de usuarios, limpieza diaria y CSV
// contra la base real, dentro de una transacción que se deshace.
//
//	BITACORA_TEST_DSN="postgres://…" go test -tags=integration ./internal/handler/ -run 'TestEditar|TestAlta|TestLimpieza|TestCSV'
package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/modules"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/ratelimit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestEditarEntrada_GuardaLoAnteriorYVacia(t *testing.T) {
	tx, _ := securityTx(t)
	ctx := context.Background()
	q := db.New(tx)
	h := &EntriesHandler{Queries: q, AuditLog: audit.NewLogger(&repository.AuditStore{Queries: q}, slog.Default())}
	n := uuid.NewString()[:8]
	user := insertID(t, tx, `INSERT INTO users (username, email, password_hash) VALUES ($1, $1 || '@test.local', 'x') RETURNING id`, "ed"+n)
	org := insertID(t, tx, `INSERT INTO organizations (code, name, type) VALUES ($1, $1, 'client') RETURNING id`, "ORG"+n)
	service := insertID(t, tx, `INSERT INTO services (organization_id, code, name) VALUES ($1, $2, $2) RETURNING id`, org, "SRV"+n)
	before := "Texto original " + strings.Repeat("x", 2*audit.MaxMetadataBytes) // sobre el tope normal de la auditoría
	id := insertID(t, tx, `INSERT INTO entries (user_id, entry_type, content, tags, service_id) VALUES ($1, 'operativa', $2, '{vpn}', $3) RETURNING id`, user, before, service)
	me := middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: user, Username: "ed" + n, Role: "user"})

	if code, _ := call(h.Patch, me, `{"scope":"cualquiera"}`, "id", id.String()); code != 400 {
		t.Fatalf("ámbito inválido: %d", code)
	}
	if code, _ := call(h.Patch, me, `{"content":"Texto nuevo"}`, "id", id.String()); code != 200 {
		t.Fatalf("editar: %d", code)
	}
	if e, _ := q.GetEntry(ctx, id); !e.ServiceID.Valid || len(e.Tags) != 1 {
		t.Fatalf("lo que no viene no cambia: %+v", e)
	}
	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT metadata FROM audit_log WHERE event = 'entry.updated' AND metadata->>'entryId' = $1`, id.String()).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var meta map[string]any
	_ = json.Unmarshal(raw, &meta)
	if meta["contentBefore"] != before || meta["tagsBefore"] != nil {
		t.Fatalf("la auditoría debe guardar el texto anterior entero y solo lo que cambió: %.200s", raw)
	}
	if code, _ := call(h.Patch, me, `{"tags":[],"serviceId":null}`, "id", id.String()); code != 200 {
		t.Fatalf("vaciar: %d", code)
	}
	if e, _ := q.GetEntry(ctx, id); e.ServiceID.Valid || len(e.Tags) != 0 || e.Content != "Texto nuevo" {
		t.Fatalf("no se vació: %+v", e)
	}

	// Tope de 2 ediciones para el autor; el historial guarda lo anterior.
	if code, _ := call(h.Patch, me, `{"content":"Tercera"}`, "id", id.String()); code != 409 {
		t.Fatalf("tercera edición del autor: %d", code)
	}
	// Otro usuario no edita; el super admin sí, sin tope y marcado.
	other := insertID(t, tx, `INSERT INTO users (username, email, password_hash) VALUES ($1, $1 || '@test.local', 'x') RETURNING id`, "ot"+n)
	asOther := middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: other, Username: "ot" + n, Role: "admin"})
	if code, _ := call(h.Patch, asOther, `{"content":"Ajena"}`, "id", id.String()); code != 403 {
		t.Fatalf("admin no super sobre entrada ajena: %d", code)
	}
	asSuper := middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: other, Username: "ot" + n, Role: "admin", IsSuperAdmin: true})
	if code, _ := call(h.Patch, asSuper, `{"content":"Del super admin"}`, "id", id.String()); code != 200 {
		t.Fatalf("super admin sobre entrada ajena: %d", code)
	}
	edits, _ := q.ListEntryEdits(ctx, id)
	if len(edits) != 3 || !edits[2].BySuperAdmin || edits[0].ContentBefore != before {
		t.Fatalf("historial: %+v", edits)
	}
}

// Aislamiento de la Bitácora (spec/16 §3.7): el NOC ve NOC y General; una
// entrada SOC es para él como si no existiera, y no escribe en SOC.
func TestBitacora_CadaAmbitoVeLoSuyo(t *testing.T) {
	tx, _ := securityTx(t)
	ctx := context.Background()
	q := db.New(tx)
	h := &EntriesHandler{Queries: q, AuditLog: audit.NewLogger(&repository.AuditStore{Queries: q}, slog.Default())}
	n := uuid.NewString()[:8]
	user := insertID(t, tx, `INSERT INTO users (username, email, password_hash) VALUES ($1, $1 || '@test.local', 'x') RETURNING id`, "noc"+n)
	ids := map[string]uuid.UUID{}
	for _, scope := range []string{"soc", "noc", "general"} {
		ids[scope] = insertID(t, tx, `INSERT INTO entries (user_id, entry_type, scope, content) VALUES ($1, 'operativa', $2::entry_scope, $3) RETURNING id`, user, scope, "aislamiento "+scope+" "+n)
	}
	noc := middleware.WithModuleScope(middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: user, Username: "noc" + n, Role: "user"}), modules.ScopeNOC)

	code, data := call(h.List, noc, "")
	if code != 200 {
		t.Fatalf("listar: %d", code)
	}
	seen := map[string]bool{}
	for _, raw := range data["items"].([]any) {
		item := raw.(map[string]any)
		if item["scope"] == "soc" {
			t.Fatalf("el NOC ve una entrada SOC: %v", item["id"])
		}
		seen[item["id"].(string)] = true
	}
	if !seen[ids["noc"].String()] || !seen[ids["general"].String()] {
		t.Fatalf("faltan las entradas NOC o General: %v", seen)
	}
	if code, _ := call(h.Get, noc, "", "id", ids["soc"].String()); code != 404 {
		t.Fatalf("detalle SOC desde NOC: %d", code)
	}
	if code, _ := call(h.Get, noc, "", "id", ids["general"].String()); code != 200 {
		t.Fatalf("detalle General desde NOC: %d", code)
	}
	if code, _ := call(h.AddComment, noc, `{"comment":"x"}`, "id", ids["soc"].String()); code != 404 {
		t.Fatalf("seguimiento SOC desde NOC: %d", code)
	}
	if code, _ := call(h.Create, noc, `{"entryType":"operativa","scope":"soc","content":"x"}`); code != 403 {
		t.Fatalf("escribir en SOC desde NOC: %d", code)
	}
}

// Un servicio creado por error se borra; uno con registros, no (se desactiva).
func TestBorrarServicio_SoloSiNadaLoUsa(t *testing.T) {
	tx, log := securityTx(t)
	ctx := context.Background()
	q := db.New(tx)
	h := &EscalationHandler{Queries: q, AuditLog: log}
	n := uuid.NewString()[:8]
	user := insertID(t, tx, `INSERT INTO users (username, email, password_hash) VALUES ($1, $1 || '@test.local', 'x') RETURNING id`, "sv"+n)
	org := insertID(t, tx, `INSERT INTO organizations (code, name, type) VALUES ($1, $1, 'client') RETURNING id`, "ORG"+n)
	unused := insertID(t, tx, `INSERT INTO services (organization_id, code, name) VALUES ($1, $2, $2) RETURNING id`, org, "A"+n)
	used := insertID(t, tx, `INSERT INTO services (organization_id, code, name) VALUES ($1, $2, $2) RETURNING id`, org, "B"+n)
	insertID(t, tx, `INSERT INTO entries (user_id, entry_type, content, service_id) VALUES ($1, 'operativa', 'x', $2) RETURNING id`, user, used)
	admin := middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: user, Username: "sv" + n, Role: "admin"})

	if code, _ := call(h.DeleteService, admin, "", "id", used.String()); code != 409 {
		t.Fatalf("con una entrada: %d", code)
	}
	if code, _ := call(h.DeleteService, admin, "", "id", unused.String()); code != 204 {
		t.Fatalf("sin uso: %d", code)
	}
	if _, err := q.GetService(ctx, unused); err == nil {
		t.Fatal("el servicio sin uso sigue ahí")
	}
	if code, _ := call(h.DeleteService, admin, "", "id", unused.String()); code != 404 {
		t.Fatalf("ya borrado: %d", code)
	}
}

func TestAltaDeUsuario_ValidaYDistingueElDuplicado(t *testing.T) {
	tx, log := securityTx(t)
	h := &UsersHandler{Queries: db.New(tx), AuditLog: log}
	n := "al" + uuid.NewString()[:8]
	// Crear depende de quién llama (el admin de departamento solo crea usuarios).
	admin := middleware.WithUser(context.Background(), middleware.AuthenticatedUser{ID: uuid.New(), Username: "admin", Role: "admin"})
	body := func(email, role string) string {
		return `{"username":"` + n + `","email":"` + email + `","password":"una-clave-larga-1","role":"` + role + `"}`
	}
	for _, c := range []struct {
		email, role string
		want        int
	}{
		{n + "@test.local", "guest", 400},
		{"no-es-correo", "user", 400},
		{n + "@test.local", "user", 201},
		{n + "@test.local", "user", 409}, // al final: el duplicado aborta la transacción
	} {
		if code, _ := call(h.Create, admin, body(c.email, c.role)); code != c.want {
			t.Fatalf("%s/%s: %d, esperaba %d", c.email, c.role, code, c.want)
		}
	}
}

func TestLimpieza_SoloBorraImagenesSinUso(t *testing.T) {
	tx, _ := securityTx(t)
	ctx := context.Background()
	q := db.New(tx)
	user := insertID(t, tx, `INSERT INTO users (username, email, password_hash) VALUES ($1, $1 || '@test.local', 'x') RETURNING id`, "li"+uuid.NewString()[:8])
	image := func(age string) uuid.UUID {
		return insertID(t, tx, `INSERT INTO entry_attachments (file_name, mime_type, size_bytes, file_data, hash_sha256, created_at) VALUES ('a.png', 'image/png', 1, 'x', 'h', now() - $1::interval) RETURNING id`, age)
	}
	orphan, recent, drafted, used := image("2 days"), image("1 hour"), image("2 days"), image("2 days")
	if _, err := tx.Exec(ctx, `INSERT INTO entry_drafts (user_id, form_type, draft_key, content) VALUES ($1, 'entry', 'new', jsonb_build_object('imageUrl', $2::text))`, user, attachmentURL(drafted)); err != nil {
		t.Fatal(err)
	}
	insertID(t, tx, `INSERT INTO entries (user_id, entry_type, content, image_url) VALUES ($1, 'operativa', 'x', $2) RETURNING id`, user, attachmentURL(used))
	if err := q.DeleteStaleEntryAttachments(ctx); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[uuid.UUID]bool{orphan: false, recent: true, drafted: true, used: true} {
		if _, err := q.GetAttachment(ctx, id); (err == nil) != want {
			t.Errorf("imagen %s: existe = %v, esperaba %v", id, err == nil, want)
		}
	}
	if err := q.PurgeOldLoginRateLimits(ctx); err != nil {
		t.Fatal(err)
	}
	if err := q.PurgeExpiredDenylistedTokens(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestCSV_SaleEnLaHoraDeLaInstalacion(t *testing.T) {
	dsn := os.Getenv("BITACORA_TEST_DSN")
	if dsn == "" {
		t.Skip("BITACORA_TEST_DSN no definido")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	q := db.New(pool)
	mark := "csv" + uuid.NewString()[:8]
	if _, err := pool.Exec(ctx, `WITH u AS (INSERT INTO users (username, email, password_hash) VALUES ($1, $1 || '@test.local', 'x') RETURNING id)
		INSERT INTO entries (user_id, entry_type, content, created_at) SELECT id, 'operativa', $1, '2026-07-02T02:00:00Z' FROM u`, mark); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM entries WHERE content = $1`, mark)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE username = $1`, mark)
	}()
	h := &BackupsHandler{Pool: pool, Queries: q}
	for kind := range csvExports {
		data, err := h.buildCSV(ctx, kind)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		want := time.Date(2026, 7, 2, 2, 0, 0, 0, time.UTC).In(importLocation(ctx, q)).Format("2006-01-02 15:04:05") + "," + mark
		if kind == "entries" && !strings.Contains(string(data), want) {
			t.Errorf("falta %q", want)
		}
	}
}

// Los cambios masivos guardan en la Auditoría cómo estaba cada entrada.
func TestCambiosMasivos_GuardanLoAnterior(t *testing.T) {
	tx, _ := securityTx(t)
	ctx := context.Background()
	q := db.New(tx)
	h := &EntriesHandler{Queries: q, AuditLog: audit.NewLogger(&repository.AuditStore{Queries: q}, slog.Default())}
	n := uuid.NewString()[:8]
	user := insertID(t, tx, `INSERT INTO users (username, email, password_hash) VALUES ($1, $1 || '@test.local', 'x') RETURNING id`, "ma"+n)
	id := insertID(t, tx, `INSERT INTO entries (user_id, entry_type, content, tags, scope) VALUES ($1, 'operativa', 'x', ARRAY[$2, 'b'], 'soc') RETURNING id`, user, "a"+n)
	before := func(event string) string {
		var out string
		if err := tx.QueryRow(ctx, `SELECT metadata->>'before' FROM audit_log WHERE event = $1 AND metadata->>'before' LIKE '%' || $2 || '%'`, event, id.String()).Scan(&out); err != nil {
			t.Fatalf("%s: %v", event, err)
		}
		return out
	}
	if code, _ := call(h.RenameTag, ctx, `{"from":"a`+n+`","to":"b"}`); code != 200 {
		t.Fatalf("renombrar: %d", code)
	}
	if e, _ := q.GetEntry(ctx, id); len(e.Tags) != 1 || e.Tags[0] != "b" {
		t.Fatalf("las dos etiquetas quedan en una: %v", e.Tags)
	}
	if got := before("entries.tag.rename"); !strings.Contains(got, `["a`+n+`","b"]`) {
		t.Fatalf("renombrar: %s", got)
	}
	if code, _ := call(h.BulkPatch, ctx, `{"entryIds":["`+id.String()+`"],"scope":"noc","tags":["c`+n+`"]}`); code != 200 {
		t.Fatalf("reclasificar: %d", code)
	}
	if got := before("entry.bulk_patched"); !strings.Contains(got, `"scope":"soc","tags":["b"]`) {
		t.Fatalf("reclasificar: %s", got)
	}
	if code, _ := call(h.DeleteTag, ctx, `{"tag":"c`+n+`"}`); code != 200 {
		t.Fatalf("borrar etiqueta: %d", code)
	}
	if got := before("entries.tag.delete"); !strings.Contains(got, `["c`+n+`"]`) {
		t.Fatalf("borrar etiqueta: %s", got)
	}
}

func TestImagenes_CupoDiarioPorPersona(t *testing.T) {
	h := &EntriesHandler{ImageLimiter: ratelimit.NewAPILimiter(1, 24*time.Hour)}
	as := func(id uuid.UUID) int {
		code, _ := call(h.UploadImage, middleware.WithUser(context.Background(), middleware.AuthenticatedUser{ID: id}), `{}`)
		return code
	}
	a, b := uuid.New(), uuid.New()
	if first, second, other := as(a), as(a), as(b); first == 429 || second != 429 || other == 429 {
		t.Fatalf("cupo de 1: %d, %d y otra persona %d", first, second, other)
	}
}
