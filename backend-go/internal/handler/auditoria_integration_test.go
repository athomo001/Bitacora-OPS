//go:build integration

// Arreglos de la auditoría del 2026-12-17 (spec/12-pendientes.md, S-34 a S-40
// y E-41) contra la base real, dentro de una transacción que se deshace. S-36
// está en area_ops_integration_test.go.
//
//	BITACORA_TEST_DSN="postgres://…" go test -tags=integration ./internal/handler/ -run TestAuditoria
package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/google/uuid"
)

// S-34: forzar el cambio de contraseña a todos cierra también las sesiones.
func TestAuditoria_ForzarCambioCierraSesiones(t *testing.T) {
	tx, _ := securityTx(t)
	ctx := context.Background()
	n := uuid.NewString()[:8]
	id := insertID(t, tx, `INSERT INTO users (username, email, password_hash, sessions_valid_from) VALUES ($1, $1 || '@test.local', 'x', now() - interval '1 day') RETURNING id`, "fr"+n)
	if _, err := db.New(tx).ForceResetAllActivePasswords(ctx); err != nil {
		t.Fatal(err)
	}
	var closed bool
	if err := tx.QueryRow(ctx, `SELECT must_change_password AND sessions_valid_from >= now() FROM users WHERE id = $1`, id).Scan(&closed); err != nil || !closed {
		t.Fatalf("las sesiones de antes debían quedar inválidas: %v %v", closed, err)
	}
}

// S-35: un enlace público de otro tipo no abre la dotación de teletrabajo.
func TestAuditoria_TeletrabajoSoloConSuEnlace(t *testing.T) {
	tx, _ := securityTx(t)
	ctx := context.Background()
	n := uuid.NewString()[:8]
	admin := insertID(t, tx, `INSERT INTO users (username, email, password_hash, role) VALUES ($1, $1 || '@test.local', 'x', 'admin') RETURNING id`, "tw"+n)
	org := insertID(t, tx, `INSERT INTO organizations (name, code) VALUES ('Nexo '||$1::text, 'nx'||$1::text) RETURNING id`, n)
	link := func(slug string) string {
		token := strings.Repeat(n[:4], 16) // 64 caracteres hex
		token = token[:62] + map[string]string{"telework": "01", "client": "02"}[slug]
		sum := sha256.Sum256([]byte(token))
		var client any
		if slug == "client" {
			client = org
		}
		insertID(t, tx, `INSERT INTO public_share_links (slug, token_hash, created_by, organization_id) VALUES ($1, $2, $3, $4) RETURNING id`, slug, hex.EncodeToString(sum[:]), admin, client)
		return token
	}
	h := &DotacionHandler{Queries: db.New(tx)}
	if code, _ := call(h.PublicTeleworkPage, ctx, "", "token", link("client")); code != 404 {
		t.Fatalf("un enlace de cliente abrió la dotación: %d", code)
	}
	if code, _ := call(h.PublicTeleworkPage, ctx, "", "token", link("telework")); code != 200 {
		t.Fatalf("el enlace de teletrabajo debe abrir: %d", code)
	}
}

// S-37: una CSM con alcance no se pone a cargo de un cliente que no ve.
func TestAuditoria_CSMLimitadaNoSeAsignaClientesAjenos(t *testing.T) {
	tx, log := securityTx(t)
	ctx := context.Background()
	n := uuid.NewString()[:8]
	area := insertID(t, tx, `INSERT INTO areas (code, name, default_profile) VALUES ('csm'||$1::text, 'CSM '||$1::text, 'gestion') RETURNING id`, n)
	g := insertID(t, tx, `INSERT INTO permission_groups (code, name, capabilities, profile) VALUES ('g'||$1::text, 'g'||$1::text, '{}', 'gestion') RETURNING id`, n)
	insertID(t, tx, `INSERT INTO permission_group_areas (permission_group_id, area_id) VALUES ($1, $2) RETURNING area_id`, g, area)
	lucia := insertID(t, tx, `INSERT INTO users (username, email, password_hash) VALUES ('l'||$1::text, $1::text || '@test.local', 'x') RETURNING id`, n)
	insertID(t, tx, `INSERT INTO user_permission_groups (user_id, permission_group_id) VALUES ($1, $2) RETURNING user_id`, lucia, g)
	insertID(t, tx, `INSERT INTO management_scopes (user_id, area_id) VALUES ($1, $2) RETURNING user_id`, lucia, area)
	ajeno := insertID(t, tx, `INSERT INTO organizations (name, code) VALUES ('Globex '||$1::text, 'gx'||$1::text) RETURNING id`, n)

	h := &ManagementHandler{Queries: db.New(tx), Pool: tx, AuditLog: log}
	as := middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: lucia, Username: "l", Role: "user"})
	if code, _ := call(h.UpdateClient, as, `{"csmUserId":"`+lucia.String()+`"}`, "id", ajeno.String()); code != 404 {
		t.Fatalf("se puso a cargo de un cliente que no ve: %d", code)
	}
	var csm *uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT csm_user_id FROM organizations WHERE id = $1`, ajeno).Scan(&csm); err != nil || csm != nil {
		t.Fatalf("el cliente no debía cambiar: %v %v", csm, err)
	}
}

// S-38: no se cuelga un ticket de un padre de un área que no ves.
func TestAuditoria_PadreDeOtraArea(t *testing.T) {
	tx, log := securityTx(t)
	ctx := context.Background()
	n := uuid.NewString()[:8]
	infra := insertID(t, tx, `INSERT INTO areas (code, name) VALUES ('infra'||$1::text, 'Infra '||$1::text) RETURNING id`, n)
	ti := insertID(t, tx, `INSERT INTO areas (code, name) VALUES ('ti'||$1::text, 'TI '||$1::text) RETURNING id`, n)
	g := insertID(t, tx, `INSERT INTO permission_groups (code, name, capabilities, profile) VALUES ('g'||$1::text, 'g'||$1::text, '{}', 'resolutor') RETURNING id`, n)
	insertID(t, tx, `INSERT INTO permission_group_areas (permission_group_id, area_id) VALUES ($1, $2) RETURNING area_id`, g, ti)
	pedro := insertID(t, tx, `INSERT INTO users (username, email, password_hash) VALUES ('p'||$1::text, $1::text || '@test.local', 'x') RETURNING id`, n)
	insertID(t, tx, `INSERT INTO user_permission_groups (user_id, permission_group_id) VALUES ($1, $2) RETURNING user_id`, pedro, g)
	org := insertID(t, tx, `INSERT INTO organizations (name, code) VALUES ('Orion '||$1::text, $1::text) RETURNING id`, n)
	ticket := func(num string, area uuid.UUID) uuid.UUID {
		return insertID(t, tx, `INSERT INTO tickets (ticket_number, client_id, title, description, status, area_id, requested_area_id) VALUES ($1, $2, 'x', 'x', 'in_progress', $3, $3) RETURNING id`, num, org, area)
	}
	mio := ticket("TKT-"+n+"-1", ti)
	ajeno := ticket("TKT-"+n+"-2", infra)

	h := &TicketsHandler{Pool: tx, Queries: db.New(tx), AuditLog: log}
	as := middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: pedro, Username: "p", Role: "user"})
	if code, _ := call(h.SetParent, as, `{"parentNumber":"TKT-`+n+`-2"}`, "id", mio.String()); code != 404 {
		t.Fatalf("colgó su ticket de uno de otra área: %d", code)
	}
	var notes int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM ticket_comments WHERE ticket_id = $1`, ajeno).Scan(&notes); err != nil || notes != 0 {
		t.Fatalf("no debía escribir en el ticket ajeno: %d %v", notes, err)
	}
}

// E-41: el borrado por antigüedad salta las entradas que cita un escalamiento
// (antes fallaba el lote entero) y borrarla a mano responde 409.
func TestAuditoria_BorradoSaltaEntradasDeEscalamiento(t *testing.T) {
	tx, log := securityTx(t)
	ctx := context.Background()
	n := uuid.NewString()[:8]
	user := insertID(t, tx, `INSERT INTO users (username, email, password_hash, role) VALUES ($1, $1 || '@test.local', 'x', 'admin') RETURNING id`, "e"+n)
	old := time.Now().AddDate(-10, 0, 0)
	entry := func() uuid.UUID {
		return insertID(t, tx, `INSERT INTO entries (user_id, content, entry_type, scope, created_at) VALUES ($1, 'x', 'operativa', 'general', $2) RETURNING id`, user, old)
	}
	citada, suelta := entry(), entry()
	insertID(t, tx, `INSERT INTO escalation_action_logs (entry_id, step_order, channel_type, result, operator_id) VALUES ($1, 1, 'call', 'answered', $2) RETURNING id`, citada, user)

	q := db.New(tx)
	if _, err := q.PurgeOldEntries(ctx, 3); err != nil {
		t.Fatalf("el borrado no debe fallar por una entrada citada: %v", err)
	}
	var left []uuid.UUID
	rows, _ := tx.Query(ctx, `SELECT id FROM entries WHERE id = ANY($1)`, []uuid.UUID{citada, suelta})
	for rows.Next() {
		var id uuid.UUID
		_ = rows.Scan(&id)
		left = append(left, id)
	}
	rows.Close()
	if len(left) != 1 || left[0] != citada {
		t.Fatalf("debía quedar solo la citada: %v", left)
	}

	h := &EntriesHandler{Queries: q, AuditLog: log}
	as := middleware.WithUser(ctx, middleware.AuthenticatedUser{ID: user, Username: "e", Role: "admin"})
	if code, _ := call(h.Delete, as, "", "id", citada.String()); code != 409 {
		t.Fatalf("borrar a mano una entrada citada: %d", code)
	}
}

// E-46: si no sale ningún saludo (correo caído) el día no se marca y se
// reintenta; cuando sale, sí.
func TestAuditoria_CumpleanosSinCorreoNoSeMarca(t *testing.T) {
	tx, log := securityTx(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	exec(`INSERT INTO smtp_config (id, host, port, username, password_encrypted, from_address, require_tls)
		VALUES (true, '127.0.0.1', 1, NULL, NULL, 'bitacora@test.local', false)
		ON CONFLICT (id) DO UPDATE SET host = EXCLUDED.host, port = 1, username = NULL, password_encrypted = NULL,
		from_address = EXCLUDED.from_address, require_tls = false, enabled = true`)
	exec(`UPDATE app_config SET birthday_emails_enabled = true, birthday_emails_time = '00:00', birthday_emails_cc = '', birthday_emails_last_date = NULL`)
	h := &BirthdaysHandler{Queries: db.New(tx), AuditLog: log}
	today := h.now(ctx)
	insertID(t, tx, `INSERT INTO users (username, email, password_hash, birthday) VALUES ($1, $1 || '@test.local', 'x', $2) RETURNING id`, "cumple"+uuid.NewString()[:8], today.AddDate(-30, 0, 0))
	marked := func() bool {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT birthday_emails_last_date IS NOT NULL FROM app_config`).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if err := h.DispatchDue(ctx); err != nil || marked() {
		t.Fatalf("con el correo caído no se marca el día: %v", err)
	}
	exec(`UPDATE smtp_config SET port = 11025`)
	if err := h.DispatchDue(ctx); err != nil || !marked() {
		t.Fatalf("con el correo de vuelta se envía y se marca: %v", err)
	}
}

// E-46: los cumpleaños usan la zona de la instalación (la de la Agenda), no una fija.
func TestAuditoria_CumpleanosUsaLaZonaDeLaInstalacion(t *testing.T) {
	tx, log := securityTx(t)
	ctx := context.Background()
	if _, err := tx.Exec(ctx, `UPDATE agenda_settings SET timezone = 'Pacific/Auckland'`); err != nil {
		t.Fatal(err)
	}
	h := &BirthdaysHandler{Queries: db.New(tx), AuditLog: log}
	if got := h.now(ctx).Location().String(); got != "Pacific/Auckland" {
		t.Fatalf("zona = %q, esperaba Pacific/Auckland", got)
	}
}
