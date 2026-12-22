package handler

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/crypto"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/forward"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/glpi"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/jackc/pgx/v5/pgtype"
)

// Importación de equipos desde GLPI (spec/16 §5.1, 9.6; diseño aprobado por
// el dueño 2026-10-15). Va detrás de system_features.glpi_sync y la ve solo
// el admin (Administración → GLPI). Reglas del dueño:
//   - Se traen computadores y equipos de red; cada equipo guarda su ID de
//     GLPI y al reimportar se actualiza, nunca se duplica.
//   - GLPI manda en sus campos (nombre, serie, modelo, SO, CPU, RAM, disco,
//     IP, cliente por entidad, localidad por ubicación) cuando trae el dato;
//     lo propio de la Bitácora (área, responsables, rack, otros datos,
//     historial) no se toca. Lo creado en la app no se toca.
//   - Lo borrado o en la papelera de GLPI pasa a inactivo, nunca se borra;
//     si vuelve, se reactiva solo.
//   - Seguro: una corrida incompleta no da de baja nada, y la automática no
//     aplica bajas si «desaparece» más del 10 % de lo importado.

const glpiFeature = "glpi_sync"

// GlpiHandler atiende /api/glpi/*: la importación de equipos (aquí) y los
// tickets de GLPI en la Ticketera (glpi_tickets.go), con sus corridas automáticas.
type GlpiHandler struct {
	Queries   *db.Queries
	Crypto    *crypto.Box
	AuditLog  *audit.Logger
	Notify    *Notifier
	Inventory *InventoryHandler
	Now       func() time.Time
	// Open abre la sesión con GLPI (en las pruebas, un GLPI falso).
	Open func(context.Context, glpi.Config) (*glpi.Session, error)
	// Hub avisa por SSE que llegaron tickets de GLPI (la Ticketera se refresca).
	Hub eventPublisher
	// Forward manda al SIEM los tickets de GLPI que llegaron o cambiaron (spec/19).
	Forward *forward.Emitter
	// SyncWait: «Sincronizar ahora» espera a que termine (en las pruebas).
	SyncWait bool

	running        sync.Mutex
	ticketsRunning sync.Mutex
}

func (h *GlpiHandler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// RequireEnabled corta con 403 si la funcionalidad está apagada: la sección
// desaparece del menú y la API no responde (se evalúa por request).
func (h *GlpiHandler) RequireEnabled(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !featureEnabled(r.Context(), h.Queries, glpiFeature) {
			problemdetails.Write(w, r, http.StatusForbidden, "module-disabled", "la sincronización con GLPI está apagada (Administración → Funcionalidades)")
			return
		}
		next(w, r)
	}
}

// ===== Importación automática =====

// AutoTick corre cada minuto: si toca, importa sin revisión. Si falla o el
// seguro retiene bajas, avisa en la campana a los administradores (una vez
// al día).
func (h *GlpiHandler) AutoTick(ctx context.Context) error {
	if !featureEnabled(ctx, h.Queries, glpiFeature) {
		return nil
	}
	cfg, err := h.Queries.GetGlpiConfig(ctx)
	if err != nil || cfg.AutoMode == "off" {
		return err
	}
	next := h.nextAuto(ctx, cfg)
	if next == nil || h.now().Before(*next) {
		return nil
	}
	// Se marca antes de correr: si falla, se reintenta en el próximo turno,
	// no cada minuto.
	if err := h.Queries.MarkGlpiAutoRun(ctx, pgtype.Timestamptz{Time: h.now(), Valid: true}); err != nil {
		return err
	}
	run, err := h.run(ctx, cfg, "auto")
	if errors.Is(err, errGlpiBusy) {
		return nil
	}
	if run != nil && (!run.OK || run.HeldBack > 0) {
		h.notifyAdmins(ctx, cfg, run)
	}
	return nil
}

func (h *GlpiHandler) notifyAdmins(ctx context.Context, cfg db.GlpiConfig, run *glpiRunDTO) {
	local := h.now().In(h.location(ctx))
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	if cfg.LastFailureNotifiedOn.Valid && cfg.LastFailureNotifiedOn.Time.Equal(today) {
		return
	}
	admins, err := h.Queries.ListAdminUserIDs(ctx)
	if err != nil || len(admins) == 0 {
		return
	}
	title := "La importación desde GLPI falló"
	if run.OK && run.HeldBack > 0 {
		title = "Importación desde GLPI: bajas retenidas"
	}
	h.Notify.Send(ctx, admins, NotifMsg{Kind: NotifGlpiImport, Title: title, Body: run.Message, Link: "/admin?section=glpi", GroupKey: "glpi.import"})
	logged("MarkGlpiFailureNotified", h.Queries.MarkGlpiFailureNotified(ctx, pgtype.Date{Time: today, Valid: true}))
}
