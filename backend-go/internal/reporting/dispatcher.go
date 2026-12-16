package reporting

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/service/mail"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type Dispatcher struct {
	Queries   *db.Queries
	Sender    func(context.Context) (*mail.Sender, error)
	Schedules func(context.Context, *mail.Sender) error
	Brand     func(context.Context) Brand
	mu        sync.Mutex
}

// retryFor: durante este plazo desde el cierre, un fallo de correo se reintenta.
const retryFor = time.Hour

// waiting: con un intento fallido se espera cada vez más (los primeros 5
// minutos, cada minuto; después, cada 10): insistir con una contraseña de
// correo vencida puede bloquear la casilla.
func waiting(age time.Duration) bool {
	minute := int(age.Minutes())
	return minute >= 5 && minute < 60 && minute%10 != 0
}

// DispatchPending envía los reportes pendientes; force (el botón) no espera
// al próximo reintento.
func (d *Dispatcher) DispatchPending(ctx context.Context, force bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	closures, err := d.Queries.ListPendingShiftClosures(ctx)
	if err != nil {
		return err
	}
	for _, closure := range closures {
		age := time.Since(closure.CreatedAt.Time)
		if !force && closure.SentError.Valid && waiting(age) {
			continue
		}
		onMailError := "pending"
		if age >= retryFor {
			onMailError = "failed"
		}
		// Destinatarios del TURNO (work_shifts.email_recipients), no todos los
		// usuarios activos: el reporte de un turno NOC no le llega a toda la empresa.
		shift, shiftErr := d.Queries.GetWorkShiftForCheck(ctx, closure.ClosureCheckID)
		if shiftErr != nil {
			_ = d.mark(ctx, closure.ID, "failed", "no se pudo cargar el turno del cierre")
			continue
		}
		recipients := Recipients(shift.EmailRecipients)
		if len(recipients) == 0 {
			_ = d.mark(ctx, closure.ID, "failed", "el turno "+shift.Name+" no tiene destinatarios de correo configurados")
			continue
		}
		sender, senderErr := d.Sender(ctx)
		if senderErr != nil {
			_ = d.mark(ctx, closure.ID, onMailError, senderErr.Error())
			continue
		}
		var brand Brand
		if d.Brand != nil {
			brand = d.Brand(ctx)
		}
		report, buildErr := BuildShiftMail(ctx, d.Queries, closure, shift, brand)
		if buildErr != nil {
			_ = d.mark(ctx, closure.ID, "failed", buildErr.Error())
			continue
		}
		if sendErr := sender.SendHTML(recipients, nil, report.Subject, report.HTML); sendErr != nil {
			_ = d.mark(ctx, closure.ID, onMailError, sendErr.Error())
			continue
		}
		if err := mail.MarkSent(ctx, func(ctx context.Context) error { return d.mark(ctx, closure.ID, "success", "") }); err != nil {
			// Sin poder marcar, seguir enviando solo suma duplicados.
			return fmt.Errorf("el reporte %s salió pero no se pudo marcar (puede repetirse): %w", closure.ID, err)
		}
	}
	if d.Schedules != nil {
		if sender, senderErr := d.Sender(ctx); senderErr == nil {
			return d.Schedules(ctx, sender)
		}
	}
	return nil
}

func (d *Dispatcher) mark(ctx context.Context, id uuid.UUID, status, reason string) error {
	return d.Queries.MarkShiftClosureSent(ctx, db.MarkShiftClosureSentParams{ID: id, SentVia: "email", SentStatus: status, SentError: pgtype.Text{String: reason, Valid: reason != ""}})
}
