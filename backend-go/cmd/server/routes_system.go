package main

import (
	"net/http"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/handler"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/ratelimit"
)

// Salud, marca, auditoría, respaldos y configuración general.
func (a *app) systemRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health/live", a.health.Live)
	mux.HandleFunc("GET /api/health/ready", a.health.Ready)
	mux.Handle("GET /api/stream/events", a.authed(a.sse.Stream))
	mux.Handle("GET /api/branding", a.public(a.brandingHandler.Get))
	mux.Handle("GET /api/branding/logo", a.public(a.brandingHandler.Logo))
	mux.Handle("GET /api/branding/logo-dark", a.public(a.brandingHandler.LogoDark))
	mux.Handle("GET /api/branding/favicon", a.public(a.brandingHandler.Favicon))
	mux.Handle("GET /api/branding/font", a.public(a.brandingHandler.Font))
	sponsorHandler := &handler.SponsorHandler{Queries: a.queries}
	mux.Handle("GET /api/sponsor", a.public(sponsorHandler.Status))
	mux.Handle("GET /api/sponsor/instance", a.admin(sponsorHandler.Instance))
	mux.Handle("PATCH /api/branding", a.admin(a.brandingHandler.Patch))
	mux.Handle("PUT /api/branding/logo", a.admin(a.brandingHandler.PutLogo))
	mux.Handle("DELETE /api/branding/logo", a.admin(a.brandingHandler.DeleteLogo))
	mux.Handle("PUT /api/branding/logo-dark", a.admin(a.brandingHandler.PutLogoDark))
	mux.Handle("DELETE /api/branding/logo-dark", a.admin(a.brandingHandler.DeleteLogoDark))
	mux.Handle("PUT /api/branding/favicon", a.admin(a.brandingHandler.PutFavicon))
	mux.Handle("DELETE /api/branding/favicon", a.admin(a.brandingHandler.DeleteFavicon))
	mux.Handle("PUT /api/branding/font", a.admin(a.brandingHandler.PutFont))
	mux.Handle("DELETE /api/branding/font", a.admin(a.brandingHandler.DeleteFont))

	// Válvula de emergencia — secreto compartido, no JWT (ver handler).
	// Con limitador propio: el general no sirve, porque es justo el que esta válvula destraba.
	resetLimiter := ratelimit.NewAPILimiter(10, 15*time.Minute)
	mux.Handle("POST /api/system/rate-limit-reset", middleware.APIRateLimit(resetLimiter, resetLimiter)(http.HandlerFunc(a.systemHandler.RateLimitReset)))

	// Auditoría
	mux.Handle("GET /api/audit-logs", a.adminOrAuditor(a.auditLogHandler.List))
	mux.Handle("GET /api/audit-logs/export", a.adminOrAuditor(middleware.LongRunning(a.auditLogHandler.Export)))
	mux.Handle("GET /api/audit-logs/events", a.adminOrAuditor(a.auditLogHandler.Events))
	mux.Handle("GET /api/backups/history", a.admin(a.backupsHandler.History))
	mux.Handle("POST /api/backups/create", a.admin(middleware.LongRunning(a.backupsHandler.Create)))
	mux.Handle("POST /api/backups/export-delta", a.operator(middleware.LongRunning(a.backupsHandler.ExportDelta)))
	mux.Handle("POST /api/backups/import-delta", a.admin(middleware.LongRunning(a.backupsHandler.ImportDelta)))
	mux.Handle("GET /api/backups/{id}/download", a.admin(middleware.LongRunning(a.backupsHandler.Download)))
	mux.Handle("POST /api/backups/{id}/validate", a.admin(middleware.LongRunning(a.backupsHandler.Validate)))
	mux.Handle("DELETE /api/backups/{id}", a.admin(a.backupsHandler.Delete))
	mux.Handle("POST /api/backups/{id}/restore", a.admin(middleware.LongRunning(a.backupsHandler.Restore)))
	mux.Handle("POST /api/backups/upload", a.admin(middleware.LongRunning(a.backupsHandler.Upload)))
	mux.Handle("GET /api/backups/config", a.admin(a.backupsHandler.GetConfig))
	mux.Handle("PUT /api/backups/config", a.admin(a.backupsHandler.UpdateConfig))
	mux.Handle("POST /api/backups/config/run", a.admin(middleware.LongRunning(a.backupsHandler.RunNow)))
	mux.Handle("GET /api/backups/export", a.admin(middleware.LongRunning(a.backupsHandler.Export)))
	mux.Handle("POST /api/backups/purge", a.admin(middleware.LongRunning(a.backupsHandler.Purge)))
	// Cuánto se guardan la Auditoría, las entradas y los tickets.
	mux.Handle("GET /api/config/retention", a.admin(a.retentionHandler.Get))
	mux.Handle("PUT /api/config/retention", a.admin(a.retentionHandler.Update))
	mux.Handle("GET /api/config/tasks", a.admin(handler.TasksStatus))

	// Setup modular post-bootstrap y gobernanza de features (Fase 5)
	mux.Handle("PATCH /api/config/modules", a.admin(a.configHandler.PatchModules))
	mux.Handle("GET /api/system-features", a.authed(a.systemFeaturesHandler.List))
	mux.Handle("PATCH /api/system-features/{code}", a.admin(a.systemFeaturesHandler.Patch))

	// Correo SMTP (gap de la Fase 4 construido en la Fase 7: notify lo necesita).
	mux.Handle("GET /api/config/smtp", a.admin(a.smtpConfigHandler.Get))
	mux.Handle("PUT /api/config/smtp", a.admin(a.smtpConfigHandler.Put))
	mux.Handle("PUT /api/config/smtp/enabled", a.admin(a.smtpConfigHandler.PutEnabled))
	mux.Handle("POST /api/config/smtp/test-send", a.admin(middleware.LongRunning(a.smtpConfigHandler.TestSend)))
	mux.Handle("POST /api/deployments/notify", a.admin(a.draftsHandler.NotifyDeployment))
	mux.Handle("GET /api/config/birthday-emails", a.admin(a.birthdaysHandler.GetConfig))
	mux.Handle("PUT /api/config/birthday-emails", a.admin(a.birthdaysHandler.UpdateConfig))
	mux.Handle("POST /api/config/birthday-emails/test", a.admin(middleware.LongRunning(a.birthdaysHandler.SendTest)))
	mux.Handle("GET /api/config/birthday-emails/image", a.public(a.birthdaysHandler.Image))
	mux.Handle("PUT /api/config/birthday-emails/image", a.admin(a.birthdaysHandler.PutImage))
	mux.Handle("DELETE /api/config/birthday-emails/image", a.admin(a.birthdaysHandler.DeleteImage))
	mux.Handle("GET /api/config/shift-alerts", a.admin(a.shiftAlertsHandler.GetConfig))
	mux.Handle("PUT /api/config/shift-alerts", a.admin(a.shiftAlertsHandler.UpdateConfig))
	mux.Handle("GET /api/config/smtp/samples", a.admin(a.mailSamplesHandler.ListSamples))
	mux.Handle("POST /api/config/smtp/samples/{n}", a.admin(middleware.LongRunning(a.mailSamplesHandler.SendSample)))
}
