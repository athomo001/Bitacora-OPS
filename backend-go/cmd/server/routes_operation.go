package main

import (
	"net/http"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
)

// Escalamiento, turnos, guardias, checklists, Agenda y avisos.
func (a *app) operationRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/maintenance-windows/import/template", a.operator(a.bulkImport.WindowsTemplate))
	mux.Handle("POST /api/maintenance-windows/import", a.operator(middleware.LongRunning(a.bulkImport.Windows)))

	// Agenda (spec/16 §4.3, 9.3): tareas y recurrentes en días hábiles. Todos
	// los perfiles; el handler decide qué ve y a quién asigna cada uno.
	mux.Handle("GET /api/agenda/meta", a.authed(a.agendaHandler.Meta))
	mux.Handle("GET /api/agenda/mine", a.authed(a.agendaHandler.Mine))
	mux.Handle("GET /api/agenda/calendar", a.authed(a.agendaHandler.Calendar))
	mux.Handle("GET /api/agenda/managed", a.authed(a.agendaHandler.Managed))
	mux.Handle("GET /api/agenda/handover", a.authed(a.agendaHandler.HandoverInfo))
	mux.Handle("POST /api/agenda/preview", a.authed(a.agendaHandler.Preview))
	mux.Handle("POST /api/agenda/tasks", a.authed(a.agendaHandler.CreateTask))
	mux.Handle("GET /api/agenda/tasks/{id}", a.authed(a.agendaHandler.GetTask))
	mux.Handle("PUT /api/agenda/tasks/{id}", a.authed(a.agendaHandler.UpdateTask))
	mux.Handle("DELETE /api/agenda/tasks/{id}", a.authed(a.agendaHandler.DeleteTask))

	// Flujos entre áreas (spec/16 §6.1, 9.7): pasos en orden, cada uno de un área.
	mux.Handle("GET /api/agenda/flows", a.authed(a.agendaHandler.Flows))
	mux.Handle("POST /api/agenda/flows", a.authed(a.agendaHandler.CreateFlow))
	mux.Handle("PUT /api/agenda/flows/{id}", a.authed(a.agendaHandler.UpdateFlow))
	mux.Handle("DELETE /api/agenda/flows/{id}", a.authed(a.agendaHandler.DeleteFlow))
	mux.Handle("POST /api/agenda/occurrences/{id}/take", a.authed(a.agendaHandler.Take))
	mux.Handle("POST /api/agenda/occurrences/{id}/release", a.authed(a.agendaHandler.Release))
	mux.Handle("POST /api/agenda/occurrences/{id}/handover", a.authed(a.agendaHandler.Handover))
	mux.Handle("PUT /api/agenda/occurrences/{id}/steps", a.authed(a.agendaHandler.Steps))
	mux.Handle("POST /api/agenda/occurrences/{id}/done", a.authed(a.agendaHandler.Done))
	mux.Handle("POST /api/agenda/occurrences/{id}/skip", a.authed(a.agendaHandler.Skip))
	mux.Handle("POST /api/agenda/occurrences/{id}/reopen", a.authed(a.agendaHandler.Reopen))

	// Notificaciones (spec/16 §4.5, 9.5): la campana, las preferencias de cada
	// persona y lo que fija el admin.
	mux.Handle("GET /api/notifications", a.authed(a.notificationsHandler.List))
	mux.Handle("POST /api/notifications/read", a.selfService(a.notificationsHandler.Read))
	mux.Handle("GET /api/notifications/prefs", a.authed(a.notificationsHandler.GetPrefs))
	mux.Handle("PUT /api/notifications/prefs", a.selfService(a.notificationsHandler.PutPrefs))
	mux.Handle("GET /api/notifications/settings", a.admin(a.notificationsHandler.Settings))
	mux.Handle("PUT /api/notifications/settings", a.admin(a.notificationsHandler.PutSettings))

	// Avisos con acuse de lectura (§4.5.1): los envía el admin, la jefatura o
	// quien tiene el permiso notices:send; el handler lo revisa.
	mux.Handle("GET /api/notices/meta", a.authed(a.notificationsHandler.NoticesMeta))
	mux.Handle("GET /api/notices/pending", a.authed(a.notificationsHandler.Pending))
	mux.Handle("POST /api/notices/{id}/read", a.selfService(a.notificationsHandler.ReadNotice))
	mux.Handle("POST /api/notices", a.authed(a.notificationsHandler.CreateNotice))
	mux.Handle("GET /api/notices/sent", a.authed(a.notificationsHandler.Sent))
	mux.Handle("GET /api/notices/{id}/recipients", a.authed(a.notificationsHandler.Recipients))
	mux.Handle("POST /api/notices/{id}/remind", a.authed(a.notificationsHandler.Remind))

	// Administración → Agenda: horario hábil y feriados.
	mux.Handle("GET /api/agenda/settings", a.admin(a.agendaHandler.Settings))
	mux.Handle("PUT /api/agenda/settings", a.admin(a.agendaHandler.PutSettings))
	mux.Handle("PUT /api/agenda/holidays", a.admin(a.agendaHandler.PutHoliday))
	mux.Handle("DELETE /api/agenda/holidays/{date}", a.admin(a.agendaHandler.DeleteHoliday))
	mux.Handle("POST /api/agenda/holidays/import", a.admin(middleware.LongRunning(a.agendaHandler.ImportHolidays)))
	mux.Handle("GET /api/escalation/resolve", a.authed(a.escalationHandler.Resolve))
	mux.Handle("POST /api/escalation/actions", a.authed(a.escalationHandler.RecordAction))
	mux.Handle("GET /api/escalation/actions", a.authed(a.escalationHandler.ListActions))
	mux.Handle("POST /api/escalation/notify", a.authed(middleware.LongRunning(a.escalationHandler.Notify)))
	mux.Handle("GET /api/escalation/policies", a.authed(a.escalationHandler.ListPolicies))
	// Políticas y llamados: el handler exige jefatura del área, N2 o más en ella, o admin.
	mux.Handle("POST /api/escalation/policies", a.operator(a.escalationHandler.CreatePolicy))
	mux.Handle("DELETE /api/escalation/policies/{id}", a.operator(a.escalationHandler.DeletePolicy))
	mux.Handle("PATCH /api/escalation/policies/{id}", a.operator(a.escalationHandler.PatchPolicy))
	mux.Handle("GET /api/escalation/incidents", a.authed(a.escalationHandler.ListIncidents))
	mux.Handle("POST /api/escalation/incidents", a.authed(a.escalationHandler.CreateIncident))
	mux.Handle("PATCH /api/escalation/incidents/{id}", a.authed(a.escalationHandler.PatchIncident))
	mux.Handle("GET /api/escalation/incidents/{id}/notes", a.authed(a.escalationHandler.ListIncidentNotes))
	mux.Handle("POST /api/escalation/incidents/{id}/notes", a.authed(a.escalationHandler.AddIncidentNote))
	mux.Handle("GET /api/escalation/pools", a.authed(a.escalationHandler.ListPools))
	mux.Handle("POST /api/escalation/pools", a.admin(a.escalationHandler.CreatePool))
	mux.Handle("PATCH /api/escalation/pools/{id}", a.admin(a.escalationHandler.PatchPool))
	mux.Handle("DELETE /api/escalation/pools/{id}", a.admin(a.escalationHandler.DeletePool))
	mux.Handle("GET /api/escalation/pools/{id}/members", a.authed(a.escalationHandler.ListPoolMembers))
	mux.Handle("PUT /api/escalation/pools/{id}/members", a.admin(a.escalationHandler.PutPoolMembers))
	mux.Handle("POST /api/escalation/policies/{id}/steps", a.operator(a.escalationHandler.AddStep))
	mux.Handle("DELETE /api/escalation/policies/{id}/steps/{stepOrder}", a.operator(a.escalationHandler.DeleteStep))
	mux.Handle("PUT /api/escalation/policies/{id}/steps/{stepId}", a.operator(a.escalationHandler.UpdateStep))
	mux.Handle("POST /api/escalation/policies/{id}/steps/reorder", a.operator(a.escalationHandler.ReorderSteps))
	mux.Handle("GET /api/maintenance-windows", a.authed(a.escalationHandler.ListWindows))
	mux.Handle("GET /api/maintenance-windows/overview", a.authed(a.escalationHandler.Overview))
	mux.Handle("POST /api/maintenance-windows/{id}/close", a.operator(a.escalationHandler.CloseWindow))

	// Las mantenciones también las programa el analista (comentario del dueño #16).
	mux.Handle("POST /api/maintenance-windows", a.operator(a.escalationHandler.CreateWindow))
	mux.Handle("DELETE /api/maintenance-windows/{id}", a.operator(a.escalationHandler.DeleteWindow))

	// Ventanas que se repiten (spec/16 §6.1, 9.7). En feriado las aplica la jefatura o el admin (lo revisa el handler).
	mux.Handle("GET /api/maintenance-windows/series", a.authed(a.escalationHandler.ListSeries))
	mux.Handle("POST /api/maintenance-windows/series/preview", a.authed(a.escalationHandler.PreviewSeries))
	mux.Handle("POST /api/maintenance-windows/series", a.operator(a.escalationHandler.CreateSeries))
	mux.Handle("PUT /api/maintenance-windows/series/{id}", a.operator(a.escalationHandler.UpdateSeries))
	mux.Handle("DELETE /api/maintenance-windows/series/{id}", a.operator(a.escalationHandler.DeleteSeries))
	mux.Handle("POST /api/maintenance-windows/series-windows/{id}/{action}", a.operator(a.escalationHandler.SetSeriesWindow))

	// RACI por cliente (paridad con el legacy; pendiente 10 → falta para el corte).
	mux.Handle("GET /api/raci", a.authed(a.escalationHandler.ListRaci))
	mux.Handle("POST /api/raci", a.admin(a.escalationHandler.CreateRaci))
	mux.Handle("PUT /api/raci/{id}", a.admin(a.escalationHandler.UpdateRaci))
	mux.Handle("DELETE /api/raci/{id}", a.admin(a.escalationHandler.DeleteRaci))
	mux.Handle("POST /api/raci/people", a.admin(a.escalationHandler.RaciPerson))

	// Turnos y rotación de guardia (Fase 8, HU-4/HU-5) — núcleo siempre
	// activo, sin gate SOC/NOC. GET/POST/PATCH de rotation-slots no estaban
	// en el contrato original (faltaba forma de armar/pausar el rol semanal,
	// ver spec/04-contratos-api.md sección "Turnos") — agregados en esta fase.
	mux.Handle("GET /api/rotation-cycles", a.authed(a.rotationHandler.ListCycles))
	mux.Handle("POST /api/rotation-cycles", a.admin(a.rotationHandler.CreateCycle))
	mux.Handle("GET /api/rotation-slots/current", a.authed(a.rotationHandler.CurrentSlot))
	mux.Handle("GET /api/rotation-slots", a.authed(a.rotationHandler.ListSlots))
	mux.Handle("POST /api/rotation-slots", a.admin(a.rotationHandler.CreateSlot))
	mux.Handle("PATCH /api/rotation-slots/{id}", a.admin(a.rotationHandler.PatchSlot))
	mux.Handle("POST /api/rotation-overrides", a.areaLead(a.rotationHandler.CreateOverride))
	mux.Handle("PUT /api/rotation-overrides/{id}", a.areaLead(a.rotationHandler.UpdateOverride))
	mux.Handle("DELETE /api/rotation-overrides/{id}", a.areaLead(a.rotationHandler.DeleteOverride))
	mux.Handle("GET /api/guards", a.authed(a.guardsHandler.Timeline))
	mux.Handle("PATCH /api/guards/{cycleId}", a.areaLead(a.guardsHandler.UpdateGuard))
	mux.Handle("POST /api/guards/slots", a.areaLead(a.guardsHandler.CreateSlot))
	mux.Handle("PUT /api/guards/slots/{id}", a.areaLead(a.guardsHandler.UpdateSlot))
	mux.Handle("DELETE /api/guards/slots/{id}", a.areaLead(a.guardsHandler.DeleteSlot))
	mux.Handle("POST /api/guards/rotation", a.areaLead(a.guardsHandler.GenerateRotation))
	mux.Handle("POST /api/guards", a.areaLead(a.guardsHandler.CreateGuard))
	mux.Handle("POST /api/guards/{cycleId}/members", a.areaLead(a.guardsHandler.AddMember))
	mux.Handle("DELETE /api/guards/{cycleId}/members/{memberId}", a.areaLead(a.guardsHandler.RemoveMember))
	mux.Handle("GET /api/guards/import/template", a.admin(a.guardsHandler.Template))
	mux.Handle("POST /api/guards/import", a.admin(middleware.LongRunning(a.guardsHandler.Import)))
	mux.Handle("GET /api/work-shifts", a.authed(a.rotationHandler.ListWorkShifts))
	mux.Handle("GET /api/work-shifts/{id}/members", a.admin(a.workShiftMembersHandler.List))
	mux.Handle("PUT /api/work-shifts/{id}/members/{userId}", a.admin(a.workShiftMembersHandler.Put))
	mux.Handle("DELETE /api/work-shifts/{id}/members/{userId}", a.admin(a.workShiftMembersHandler.Delete))
	mux.Handle("POST /api/work-shifts", a.admin(a.rotationHandler.CreateWorkShift))
	mux.Handle("PATCH /api/work-shifts/{id}", a.admin(a.rotationHandler.PatchWorkShift))
	mux.Handle("PUT /api/work-shifts/reorder", a.admin(a.rotationHandler.ReorderWorkShifts))

	// Checklists y cierre de turno (Fase 11).
	mux.Handle("GET /api/checklist-templates/active", a.authed(a.checklistsHandler.ActiveTemplates))
	mux.Handle("GET /api/checklist-templates", a.admin(a.checklistsHandler.ListTemplates))
	mux.Handle("POST /api/checklist-templates", a.admin(a.checklistsHandler.CreateTemplate))
	mux.Handle("PUT /api/checklist-templates/{id}", a.admin(a.checklistsHandler.UpdateTemplate))
	mux.Handle("DELETE /api/checklist-templates/{id}", a.admin(a.checklistsHandler.DeleteTemplate))
	mux.Handle("GET /api/config/checklist", a.admin(a.checklistsHandler.GetChecklistConfig))
	mux.Handle("PUT /api/config/checklist", a.admin(a.checklistsHandler.PutChecklistConfig))
	mux.Handle("GET /api/shift-checks", a.authed(a.checklistsHandler.List))
	mux.Handle("POST /api/shift-checks", a.authed(a.checklistsHandler.Create))
	mux.Handle("POST /api/shift-checks/abandoned", a.authed(a.checklistsHandler.Abandoned))
	mux.Handle("POST /api/shift-checks/close", a.authed(a.checklistsHandler.Close))
	mux.Handle("GET /api/shift-checks/handover", a.authed(a.checklistsHandler.Handover))
	mux.Handle("GET /api/shift-checks/stats", a.authed(a.checklistsHandler.ShiftStats))
	mux.Handle("DELETE /api/shift-checks/{id}", a.admin(a.checklistsHandler.DeleteCheck))
	mux.Handle("POST /api/shift-checks/closures/{id}/acknowledge", a.authed(a.checklistsHandler.Acknowledge))

	// Dotación, teletrabajo y pantalla TV (Fase 8, HU-4b/HU-5b) — núcleo
	// siempre activo.
	mux.Handle("GET /api/work-shifts/matrix", a.authed(a.dotacionHandler.Matrix))
	mux.Handle("POST /api/work-shifts/assignments", a.admin(a.dotacionHandler.CreateAssignment))
	mux.Handle("GET /api/work-shifts/notification-schedules", a.admin(a.dotacionHandler.ListNotificationSchedules))
	mux.Handle("POST /api/work-shifts/notification-schedules", a.admin(a.dotacionHandler.CreateNotificationSchedule))
	mux.Handle("PATCH /api/work-shifts/notification-schedules/{id}", a.admin(a.dotacionHandler.PatchNotificationSchedule))
	mux.Handle("POST /api/work-shifts/notification-schedules/{id}/test", a.admin(middleware.LongRunning(a.dotacionHandler.TestNotificationSchedule)))

	// Recordatorios de turno por correo (spec/12-pendientes.md §2.3b).
	mux.Handle("GET /api/shift-reminders", a.admin(a.shiftRemindersHandler.List))
	mux.Handle("POST /api/shift-reminders", a.admin(a.shiftRemindersHandler.Create))
	mux.Handle("PATCH /api/shift-reminders/{id}", a.admin(a.shiftRemindersHandler.Patch))
	mux.Handle("DELETE /api/shift-reminders/{id}", a.admin(a.shiftRemindersHandler.Delete))
	mux.Handle("POST /api/shift-reminders/{id}/test", a.admin(middleware.LongRunning(a.shiftRemindersHandler.Test)))

	// Página pública sin login para la TV de sala (HU-4b) — primer endpoint
	// HTML del backend, fuera del envoltorio {data} y sin auth a propósito.
	mux.Handle("GET /p/telework/{token}", a.public(a.dotacionHandler.PublicTeleworkPage))
	mux.Handle("GET /api/users/me/calendar", a.authed(a.calendarFeedHandler.Mine))
	mux.Handle("POST /api/users/me/calendar", a.selfService(a.calendarFeedHandler.Create))
	mux.Handle("PUT /api/users/me/calendar", a.selfService(a.calendarFeedHandler.Update))
	mux.Handle("DELETE /api/users/me/calendar", a.selfService(a.calendarFeedHandler.Delete))
	mux.HandleFunc("GET /cal/{file}", a.calendarFeedHandler.Feed)
}
