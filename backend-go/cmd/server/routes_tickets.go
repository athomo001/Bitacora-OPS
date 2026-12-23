package main

import (
	"net/http"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
)

// Bitácora, Ticketera, notas y reportes.
func (a *app) ticketsRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/entries/import/template", a.admin(a.bulkImport.EntriesTemplate))
	mux.Handle("POST /api/entries/import", a.admin(middleware.LongRunning(a.bulkImport.Entries)))

	// Bitácora (Fase 9, HU-7 y siguientes) — núcleo siempre activo; solo para el
	// Operativo de SOC/NOC, y cada uno ve su ámbito y General (spec/16 §3.7).
	mux.Handle("GET /api/entries", a.logbook(a.entriesHandler.List))
	mux.Handle("POST /api/entries", a.logbook(a.entriesHandler.Create))
	mux.Handle("GET /api/entries/export", a.logbook(middleware.LongRunning(a.entriesHandler.Export)))
	mux.Handle("GET /api/entries/authors", a.logbook(a.entriesHandler.Authors))

	// Etiquetas (paridad con el legacy): sugerencias para todos; uso, renombrar y borrar, el admin.
	mux.Handle("GET /api/entries/tags", a.logbook(a.entriesHandler.SuggestTags))
	mux.Handle("GET /api/admin/entry-tags", a.admin(a.entriesHandler.TagStats))
	mux.Handle("POST /api/admin/entry-tags/rename", a.admin(a.entriesHandler.RenameTag))
	mux.Handle("POST /api/admin/entry-tags/delete", a.admin(a.entriesHandler.DeleteTag))
	mux.Handle("POST /api/entries/upload-image", a.logbook(middleware.LongRunning(a.entriesHandler.UploadImage)))
	mux.Handle("PATCH /api/entries/bulk", a.admin(a.entriesHandler.BulkPatch))
	mux.Handle("GET /api/entries/{id}", a.logbook(a.entriesHandler.Get))
	mux.Handle("PATCH /api/entries/{id}", a.logbook(a.entriesHandler.Patch))
	mux.Handle("DELETE /api/entries/{id}", a.logbook(a.entriesHandler.Delete))
	mux.Handle("POST /api/entries/{id}/comments", a.logbook(a.entriesHandler.AddComment))
	mux.Handle("PUT /api/entries/{id}/follow-up", a.logbook(a.entriesHandler.SetFollowUp))
	mux.Handle("GET /api/entries/{id}/glpi-create", a.operatorLogbook(a.entriesHandler.GlpiCreatePreview))
	mux.Handle("POST /api/entries/{id}/glpi-create", a.operatorLogbook(a.entriesHandler.CreateInGlpi))
	mux.Handle("PUT /api/entries/{id}/glpi-ticket", a.logbook(a.entriesHandler.SetGlpiTicket))
	mux.Handle("GET /api/attachments/{id}", a.logbook(a.entriesHandler.ServeAttachment))

	// Ticketera nativa ITIL (Fase 10). El feature gate se evalúa por request:
	// apagar native_tickets revoca inmediatamente todas las rutas privadas.
	mux.Handle("GET /api/tickets", a.ticketAuthed(a.ticketsHandler.List))
	mux.Handle("POST /api/tickets", a.ticketAuthed(a.ticketsHandler.Create))
	mux.Handle("GET /api/tickets/assignees", a.ticketAuthed(a.ticketsHandler.Assignees))
	mux.Handle("GET /api/tickets/scope", a.ticketAuthed(a.ticketsHandler.Scope))
	mux.Handle("GET /api/tickets/{id}", a.ticketAuthed(a.ticketsHandler.Get))
	mux.Handle("PATCH /api/tickets/{id}", a.ticketAuthed(a.ticketsHandler.Patch))
	mux.Handle("DELETE /api/tickets/{id}", a.ticketAdmin(a.ticketsHandler.Delete))
	mux.Handle("POST /api/tickets/merge", a.ticketAuthed(a.ticketsHandler.Merge))
	mux.Handle("PUT /api/tickets/{id}/parent", a.ticketAuthed(a.ticketsHandler.SetParent))
	mux.Handle("PUT /api/tickets/{id}/client", a.ticketCapability(capTicketsChangeClient, a.ticketsHandler.ChangeClient))
	mux.Handle("PUT /api/tickets/{id}/place", a.ticketAuthed(a.ticketsHandler.SetPlace))
	mux.Handle("PUT /api/tickets/{id}/area", a.ticketAuthed(a.ticketsHandler.Derive))
	mux.Handle("POST /api/tickets/{id}/resolvers", a.ticketAuthed(a.ticketsHandler.AddResolver))
	mux.Handle("POST /api/tickets/{id}/images", a.ticketAuthed(middleware.LongRunning(a.ticketsHandler.UploadImage)))
	mux.Handle("GET /api/tickets/{id}/images/{imageId}", a.ticketAuthed(a.ticketsHandler.ServeImage))
	mux.Handle("DELETE /api/tickets/{id}/images/{imageId}", a.ticketAuthed(a.ticketsHandler.DeletePendingImage))
	mux.Handle("DELETE /api/tickets/{id}/resolvers/{userId}", a.ticketAuthed(a.ticketsHandler.RemoveResolver))
	mux.Handle("POST /api/tickets/{id}/comments", a.ticketAuthed(a.ticketsHandler.AddComment))
	mux.Handle("GET /api/tickets/{id}/glpi-copy", a.ticketAuthed(a.ticketsHandler.GlpiCopyPreview))
	mux.Handle("POST /api/tickets/{id}/glpi-copy", a.ticketAuthed(a.ticketsHandler.CreateGlpiCopy))
	mux.Handle("GET /api/tickets/{id}/tasks", a.ticketAuthed(a.ticketsHandler.ListTasks))
	mux.Handle("POST /api/tickets/{id}/tasks", a.ticketAuthed(a.ticketsHandler.AddTask))
	mux.Handle("PATCH /api/tickets/{id}/tasks/{taskId}", a.ticketAuthed(a.ticketsHandler.PatchTask))
	mux.Handle("POST /api/entries/{id}/ticket-link", a.ticketLogbook(a.ticketsHandler.LinkEntry))
	mux.Handle("DELETE /api/entries/{id}/ticket-link", a.ticketLogbook(a.ticketsHandler.UnlinkEntry))
	mux.Handle("POST /api/entries/{id}/convert-to-ticket", a.ticketLogbook(a.ticketsHandler.ConvertEntry))
	mux.Handle("POST /api/entries/{id}/resolve", a.ticketLogbook(a.ticketsHandler.ResolveEntry))
	mux.Handle("POST /api/tickets/{id}/public-pin", a.ticketAuthed(a.ticketsHandler.RegeneratePublicPin))
	mux.Handle("GET /api/tickets/{id}/mails", a.ticketAuthed(a.ticketsHandler.Mails))
	mux.Handle("PUT /api/tickets/{id}/notify", a.ticketAuthed(a.ticketsHandler.SetNotify))
	mux.Handle("POST /api/tickets/{id}/mails/{mailId}/retry", a.ticketAuthed(a.ticketsHandler.RetryMail))
	mux.Handle("GET /api/config/tickets", a.ticketAdmin(a.ticketSettingsHandler.GetConfig))
	mux.Handle("PUT /api/config/tickets", a.ticketAdmin(a.ticketSettingsHandler.UpdateConfig))
	mux.Handle("POST /api/config/tickets/mail-test", a.ticketAdmin(middleware.LongRunning(a.ticketSettingsHandler.SendTest)))
	mux.Handle("GET /api/config/ticket-series", a.ticketAdmin(a.ticketSeriesHandler.List))
	mux.Handle("POST /api/config/ticket-series", a.ticketAdmin(a.ticketSeriesHandler.Create))
	mux.Handle("PUT /api/config/ticket-series/areas", a.ticketAdmin(a.ticketSeriesHandler.Assign))
	mux.Handle("PUT /api/config/ticket-series/{id}", a.ticketAdmin(a.ticketSeriesHandler.Update))
	mux.Handle("DELETE /api/config/ticket-series/{id}", a.ticketAdmin(a.ticketSeriesHandler.Delete))

	// Datos del seguimiento público. La URL que recibe el cliente es
	// /p/tickets/{token}, pero esa la sirve la SPA (catch-all de abajo): si el
	// JSON viviera en la misma ruta, el navegador mostraría JSON crudo y la
	// página de Angular nunca cargaría.
	mux.Handle("GET /api/public/tickets/{token}", a.public(a.ticketsHandler.Public))
	mux.Handle("GET /api/public/tickets/{token}/images/{imageId}", a.public(a.ticketsHandler.PublicImage))

	// Notas Operativas (Fase 9): pizarrón admin + libreta personal.
	mux.Handle("GET /api/notes/admin", a.authed(a.notesHandler.GetAdmin))
	// El pizarrón de cada departamento: el admin o el admin del departamento.
	mux.Handle("PUT /api/notes/admin", a.operator(a.notesHandler.PutAdmin))
	mux.Handle("GET /api/notes/personal", a.authed(a.notesHandler.GetPersonal))
	mux.Handle("PUT /api/notes/personal", a.selfService(a.notesHandler.PutPersonal))

	// Borradores (Autosave, HU-7d) y notificación de despliegue por SSE.
	mux.Handle("POST /api/drafts/sync", a.selfService(a.draftsHandler.Sync))
	mux.Handle("GET /api/drafts", a.authed(a.draftsHandler.List))
	mux.Handle("DELETE /api/drafts/{id}", a.selfService(a.draftsHandler.Delete))
	mux.Handle("GET /api/reports/shift/recent", a.admin(a.checklistsHandler.RecentReports))
	mux.Handle("POST /api/reports/{kind}/preview", a.operational(a.reportsHandler.Preview))
	mux.Handle("POST /api/reports/{kind}/send", a.operator(middleware.LongRunning(a.reportsHandler.Send)))
	mux.Handle("GET /api/reports/recipients", a.operational(a.reportsHandler.Recipients))
	mux.Handle("GET /api/reports/history", a.operational(a.reportsHandler.History))
	mux.Handle("GET /api/reports/history/{id}", a.operational(a.reportsHandler.HistoryItem))
	mux.Handle("DELETE /api/reports/history/{id}", a.admin(a.reportsHandler.DeleteHistory))
	mux.Handle("GET /api/report-operation-types", a.authed(a.reportsHandler.ListOperationTypes))
	mux.Handle("POST /api/report-operation-types", a.admin(a.reportsHandler.CreateOperationType))
	mux.Handle("PUT /api/report-operation-types/{id}", a.admin(a.reportsHandler.UpdateOperationType))
	mux.Handle("DELETE /api/report-operation-types/{id}", a.admin(a.reportsHandler.DeleteOperationType))
	mux.Handle("GET /api/report-events", a.authed(a.reportsHandler.SuggestReportEvents))
	mux.Handle("GET /api/report-events/all", a.admin(a.reportsHandler.ListReportEvents))
	mux.Handle("POST /api/report-events", a.admin(a.reportsHandler.CreateReportEvent))
	mux.Handle("POST /api/report-events/import", a.admin(middleware.LongRunning(a.reportsHandler.ImportReportEvents)))
	mux.Handle("PUT /api/report-events/{id}", a.admin(a.reportsHandler.UpdateReportEvent))
	mux.Handle("DELETE /api/report-events/{id}", a.admin(a.reportsHandler.DeleteReportEvent))
	mux.Handle("POST /api/reports/shift/dispatch", a.admin(middleware.LongRunning(func(w http.ResponseWriter, r *http.Request) {
		if err := a.dispatchReports(true)(r.Context()); err != nil {
			a.auditLog.Log(r.Context(), "report.shift.dispatch", audit.LevelError, audit.Failure(err.Error()), nil)
			http.Error(w, "no se pudieron procesar los reportes pendientes", http.StatusInternalServerError)
			return
		}
		a.auditLog.Log(r.Context(), "report.shift.dispatch", audit.LevelInfo, audit.Success(), nil)
		w.WriteHeader(http.StatusNoContent)
	})))
}
