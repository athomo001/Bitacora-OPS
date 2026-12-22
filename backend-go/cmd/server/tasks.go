package main

import (
	"context"
	"errors"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/forward"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/handler"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/scheduler"
)

// startTasks arranca lo que corre solo, cada cierto tiempo.
func (a *app) startTasks(ctx context.Context) {
	// Una tarea que empieza a fallar avisa en la campana a los admins (el mismo error repetido, no).
	scheduler.OnFailure(func(name, message string) {
		go func() {
			nctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			admins, err := a.queries.ListAdminUserIDs(nctx)
			if err != nil || len(admins) == 0 {
				return
			}
			a.notifier.Send(nctx, admins, handler.NotifMsg{Kind: handler.NotifTaskFailed, Title: "Falló una tarea automática: " + name,
				Body: message, Link: "/admin?section=tasks", GroupKey: "task." + name})
		}()
	})
	go scheduler.Run(ctx, a.logger, "reportDispatcher.DispatchPending", time.Minute, a.dispatchReports(false))
	// Recordatorios de turno: revisa cada minuto cuáles tocan (un envío por bloque u hora).
	go scheduler.Run(ctx, a.logger, "shiftRemindersHandler.DispatchDue", time.Minute, a.shiftRemindersHandler.DispatchDue)
	// Agenda: genera las ocurrencias que faltan y aplica las ausencias de Dotación.
	go scheduler.Run(ctx, a.logger, "agendaHandler.Generate", 10*time.Minute, a.agendaHandler.Generate)
	// Notificaciones: avisos de la Agenda, resumen diario, ventanas que
	// empiezan o terminan, avisos con acuse programados y limpieza de la campana.
	go scheduler.Run(ctx, a.logger, "agendaHandler.Alerts", 5*time.Minute, a.tasks.Only("agendaHandler.Alerts", a.agendaHandler.Alerts))
	go scheduler.Run(ctx, a.logger, "agendaHandler.Digest", time.Minute, a.agendaHandler.Digest)
	go scheduler.Run(ctx, a.logger, "managementHandler.SyncTick", time.Minute, a.tasks.Only("managementHandler.SyncTick", a.managementHandler.SyncTick))
	go scheduler.Run(ctx, a.logger, "managementHandler.GoalAlerts", 5*time.Minute, a.tasks.Only("managementHandler.GoalAlerts", a.managementHandler.GoalAlerts))
	go scheduler.Run(ctx, a.logger, "notifier.Windows", time.Minute, a.tasks.Only("notifier.Windows", a.notifier.Windows))
	// Ventanas que se repiten: crea las de los próximos 60 días.
	go scheduler.Run(ctx, a.logger, "escalationHandler.GenerateSeries", time.Hour, a.escalationHandler.GenerateSeries)
	// Resumen mensual: congela el mes anterior el primer día hábil.
	go scheduler.Run(ctx, a.logger, "teamHandler.FreezeMonthly", time.Hour, a.teamHandler.FreezeMonthly)
	go scheduler.Run(ctx, a.logger, "notificationsHandler.PublishDue", time.Minute, a.tasks.Only("notificationsHandler.PublishDue", a.notificationsHandler.PublishDue))
	go scheduler.Run(ctx, a.logger, "notifier.Purge", time.Hour, a.notifier.Purge)
	// Lo que solo crece: sesiones cerradas ya vencidas, IP viejas, imágenes sin entrada y corridas de GLPI o recordatorios de más de 90 días.
	go scheduler.Run(ctx, a.logger, "limpieza diaria", 24*time.Hour, func(ctx context.Context) error {
		return errors.Join(a.queries.PurgeExpiredDenylistedTokens(ctx), a.queries.PurgeOldLoginRateLimits(ctx), a.queries.DeleteStaleEntryAttachments(ctx), a.queries.PurgeOldRunLogs(ctx))
	})
	go scheduler.Run(ctx, a.logger, "retentionHandler.Purge", 24*time.Hour, a.tasks.Only("retentionHandler.Purge", a.retentionHandler.Purge))
	forwardWorker := &forward.Worker{Queries: a.queries, Crypto: a.cryptoBox, Logger: a.logger, Owner: forward.Owner(a.hostname), Hostname: a.hostname,
		Alert: func(ctx context.Context, down bool, d db.ForwardDestination, detail string) {
			admins, err := a.queries.ListAdminUserIDs(ctx)
			if err != nil || len(admins) == 0 {
				return
			}
			title, body := "El SIEM «"+d.Name+"» volvió a recibir eventos", "Los que esperaban en la cola salen en orden."
			if down {
				title, body = "No se pueden enviar eventos a «"+d.Name+"»", detail+" Los eventos esperan en la cola hasta 7 días."
			}
			a.notifier.Send(ctx, admins, handler.NotifMsg{Kind: handler.NotifForwardDown, Title: title, Body: body,
				Link: "/admin?section=integrations", GroupKey: "forward." + d.ID.String()})
		}}
	go scheduler.Run(ctx, a.logger, "forwardWorker.Tick", 5*time.Second, forwardWorker.Tick)
	go scheduler.Run(ctx, a.logger, "integrationsAPI.Purge", time.Hour, a.integrationsAPI.Purge)
	go scheduler.Run(ctx, a.logger, "ldapHandler.SyncTick", time.Hour, a.tasks.Only("ldapHandler.SyncTick", a.ldapHandler.SyncTick))
	// GLPI: la importación automática (cada noche a las 02:00 o cada 6 horas).
	go scheduler.Run(ctx, a.logger, "glpiHandler.AutoTick", time.Minute, a.tasks.Only("glpiHandler.AutoTick", a.glpiHandler.AutoTick))
	go scheduler.Run(ctx, a.logger, "glpiHandler.TicketsAutoTick", time.Minute, a.tasks.Only("glpiHandler.TicketsAutoTick", a.glpiHandler.TicketsAutoTick))
	go scheduler.Run(ctx, a.logger, "glpiHandler.WriteTick", 30*time.Second, a.glpiHandler.WriteTick)
	go scheduler.Run(ctx, a.logger, "shiftAlertsHandler.Tick", 5*time.Minute, a.tasks.Only("shiftAlertsHandler.Tick", a.shiftAlertsHandler.Tick))
	go scheduler.Run(ctx, a.logger, "birthdaysHandler.DispatchDue", time.Minute, a.tasks.Only("birthdaysHandler.DispatchDue", a.birthdaysHandler.DispatchDue))
	// Avisos por correo de la Ticketera: SLA y cola, cada 30 s (spec/15 §7).
	go scheduler.Run(ctx, a.logger, "ticketMailer.Dispatch", 30*time.Second, a.tasks.Only("ticketMailer.Dispatch", a.ticketMailer.Dispatch))
	// Salud de los complementos servicio y limpieza de subidas vencidas.
	go scheduler.Run(ctx, a.logger, "complementsHandler.ProbeAll", 30*time.Second, a.complementsHandler.ProbeAll)
	// Tareas programadas de los complementos (10i).
	go scheduler.Run(ctx, a.logger, "complementsHandler.RunSchedules", 30*time.Second, a.complementsHandler.RunSchedules)
	// Respaldos automáticos: revisa cada minuto si toca la copia programada.
	go scheduler.Run(ctx, a.logger, "backupService.RunScheduled", time.Minute, a.tasks.Only("backupService.RunScheduled", func(ctx context.Context) error { return a.backupService.RunScheduled(ctx, false) }))
}
