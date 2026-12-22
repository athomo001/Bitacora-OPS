package main

import (
	"net/http"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
)

// Clientes, territorio, directorio, equipos, inventario y Gestión.
func (a *app) clientsRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/organizations/import/template", a.admin(a.bulkImport.OrganizationsTemplate))
	mux.Handle("GET /api/organizations/export", a.admin(middleware.LongRunning(a.bulkImport.OrganizationsExport)))
	mux.Handle("POST /api/organizations/import", a.admin(middleware.LongRunning(a.bulkImport.Organizations)))
	mux.Handle("GET /api/management/meta", a.authed(a.managementHandler.Meta))
	mux.Handle("PUT /api/management/settings", a.admin(a.managementHandler.UpdateSettings))
	mux.Handle("GET /api/management/clients", a.authed(a.managementHandler.Clients))
	mux.Handle("GET /api/management/clients/{id}", a.authed(a.managementHandler.Client))
	mux.Handle("GET /api/management/clients/{id}/notes", a.authed(a.managementHandler.ClientNotes))
	mux.Handle("POST /api/management/clients/{id}/notes", a.authed(a.managementHandler.CreateClientNote))
	mux.Handle("PUT /api/management/notes/{id}", a.authed(a.managementHandler.UpdateClientNote))
	mux.Handle("POST /api/management/notes/{id}/pin", a.authed(a.managementHandler.PinClientNote))
	mux.Handle("DELETE /api/management/notes/{id}", a.authed(a.managementHandler.DeleteClientNote))
	mux.Handle("PUT /api/management/clients/{id}", a.authed(a.managementHandler.UpdateClient))
	mux.Handle("GET /api/management/clients/{id}/summary", a.authed(a.managementHandler.Summary))
	mux.Handle("POST /api/management/clients/{id}/summary/send", a.authed(middleware.LongRunning(a.managementHandler.SendSummary)))
	mux.Handle("GET /api/management/indicators", a.authed(a.managementHandler.Indicators))
	mux.Handle("GET /api/management/tickets/{id}/actions", a.authed(a.managementHandler.TicketActions))
	mux.Handle("GET /api/goals", a.authed(a.managementHandler.Goals))
	mux.Handle("POST /api/goals", a.authed(a.managementHandler.CreateGoal))
	mux.Handle("GET /api/goals/{id}", a.authed(a.managementHandler.Goal))
	mux.Handle("PUT /api/goals/{id}", a.authed(a.managementHandler.UpdateGoal))
	mux.Handle("DELETE /api/goals/{id}", a.authed(a.managementHandler.DeleteGoal))
	mux.Handle("POST /api/goals/{id}/milestones", a.authed(a.managementHandler.AddMilestone))
	mux.Handle("PUT /api/goals/{id}/milestones/{mid}", a.authed(a.managementHandler.UpdateMilestone))
	mux.Handle("DELETE /api/goals/{id}/milestones/{mid}", a.authed(a.managementHandler.DeleteMilestone))
	mux.Handle("POST /api/goals/{id}/milestones/{mid}/done", a.authed(a.managementHandler.MarkMilestone))
	mux.Handle("POST /api/goals/{id}/{action}", a.authed(a.managementHandler.GoalAction))
	mux.Handle("PUT /api/goal-rules/{userId}", a.authed(a.managementHandler.PersonRule))
	mux.Handle("GET /api/playbooks", a.authed(a.managementHandler.Playbooks))
	mux.Handle("POST /api/playbooks", a.authed(a.managementHandler.SavePlaybook))
	mux.Handle("PUT /api/playbooks/{id}", a.authed(a.managementHandler.SavePlaybook))
	mux.Handle("DELETE /api/playbooks/{id}", a.authed(a.managementHandler.DeletePlaybook))
	mux.Handle("POST /api/playbooks/{id}/apply", a.authed(a.managementHandler.ApplyPlaybook))

	// Territorio país-agnóstico (Fase 5). Las etiquetas no son del módulo
	// NOC en el contrato (el wizard las pide antes de que exista territorio);
	// las unidades sí.
	mux.Handle("GET /api/config/territorial-labels", a.authed(a.configHandler.GetTerritorialLabels))
	mux.Handle("PATCH /api/config/territorial-labels", a.admin(a.configHandler.PatchTerritorialLabels))
	mux.Handle("GET /api/territorial-units", a.nocOrArea(a.territorialUnitsHandler.List))
	mux.Handle("POST /api/territorial-units", a.nocAdmin(a.territorialUnitsHandler.Create))
	mux.Handle("PATCH /api/territorial-units/{id}", a.nocAdmin(a.territorialUnitsHandler.Patch))
	mux.Handle("POST /api/territorial-units/import", a.nocAdmin(middleware.LongRunning(a.territorialUnitsHandler.Import)))
	mux.Handle("POST /api/territorial-units/bulk-active", a.nocAdmin(a.territorialUnitsHandler.BulkActive))
	mux.Handle("GET /api/territorial-units/import/template", a.nocAuthed(a.territorialUnitsHandler.ImportTemplate))

	// Mapa (#24): localidades y sectores a revisar; el fondo lo elige el admin.
	mux.Handle("GET /api/map/points", a.nocAuthed(a.mapHandler.Points))
	mux.Handle("GET /api/map/units/{id}", a.nocAuthed(a.mapHandler.Unit))
	mux.Handle("GET /api/map/assets", a.nocAuthed(a.mapHandler.Assets))
	mux.Handle("GET /api/config/map-tiles", a.nocAuthed(a.mapHandler.GetTiles))
	mux.Handle("PUT /api/config/map-tiles", a.nocAdmin(a.mapHandler.PutTiles))

	// Inventario (spec/16 §4.2, 9.2): por área; el handler decide quién ve, edita y da de baja.
	mux.Handle("GET /api/inventory", a.authed(a.inventoryHandler.List))
	mux.Handle("GET /api/inventory/meta", a.authed(a.inventoryHandler.Meta))
	mux.Handle("GET /api/inventory/requests", a.authed(a.inventoryHandler.Requests))
	mux.Handle("POST /api/inventory/requests/{id}/decide", a.authed(a.inventoryHandler.Decide))
	mux.Handle("GET /api/inventory/import/template", a.authed(a.inventoryHandler.Template))
	mux.Handle("POST /api/inventory/import", a.authed(middleware.LongRunning(a.inventoryHandler.Import)))
	mux.Handle("GET /api/inventory/export", a.authed(middleware.LongRunning(a.inventoryHandler.Export)))
	mux.Handle("PUT /api/inventory/kinds/{code}", a.admin(a.inventoryHandler.PutKind))
	mux.Handle("PUT /api/inventory/responsibility-types/{code}", a.admin(a.inventoryHandler.PutResponsibilityType))
	mux.Handle("GET /api/inventory/groups", a.authed(a.inventoryHandler.Groups))
	mux.Handle("POST /api/inventory/groups", a.authed(a.inventoryHandler.CreateGroup))
	mux.Handle("PUT /api/inventory/groups/{id}", a.authed(a.inventoryHandler.UpdateGroup))
	mux.Handle("DELETE /api/inventory/groups/{id}", a.authed(a.inventoryHandler.DeleteGroup))
	mux.Handle("POST /api/inventory", a.authed(a.inventoryHandler.Create))
	mux.Handle("GET /api/inventory/{id}", a.authed(a.inventoryHandler.Get))
	mux.Handle("PUT /api/inventory/{id}", a.authed(a.inventoryHandler.Update))
	mux.Handle("DELETE /api/inventory/{id}", a.authed(a.inventoryHandler.Delete))
	mux.Handle("POST /api/inventory/{id}/events", a.authed(a.inventoryHandler.AddEvent))
	mux.Handle("POST /api/inventory/{id}/active", a.authed(a.inventoryHandler.SetActive))
	mux.Handle("POST /api/inventory/{id}/requests", a.authed(a.inventoryHandler.Request))

	// Organizaciones y catálogo de tecnologías (Fase 6) — núcleo compartido SOC/NOC.
	mux.Handle("GET /api/organizations", a.authed(a.organizationsHandler.List))
	mux.Handle("POST /api/organizations", a.admin(a.organizationsHandler.Create))
	mux.Handle("PATCH /api/organizations/{id}", a.admin(a.organizationsHandler.Patch))
	mux.Handle("DELETE /api/organizations/{id}", a.admin(a.organizationsHandler.Delete))
	mux.Handle("GET /api/organizations/{id}/dependents", a.admin(a.organizationsHandler.Dependents))
	mux.Handle("GET /api/organization-types", a.authed(a.organizationsHandler.ListTypes))
	mux.Handle("POST /api/organization-types", a.admin(a.organizationsHandler.CreateType))
	mux.Handle("PATCH /api/organization-types/{code}", a.admin(a.organizationsHandler.PatchType))
	mux.Handle("DELETE /api/organization-types/{code}", a.admin(a.organizationsHandler.DeleteType))
	mux.Handle("GET /api/log-sources", a.authed(a.organizationsHandler.ListLogSources))
	mux.Handle("POST /api/log-sources", a.admin(a.organizationsHandler.CreateLogSource))
	mux.Handle("PATCH /api/log-sources/{id}", a.admin(a.organizationsHandler.PatchLogSource))
	mux.Handle("DELETE /api/log-sources/{id}", a.admin(a.organizationsHandler.DeleteLogSource))

	// Directorio Global (Fase 6, HU-DIR-1/2): leer = cualquier sesión;
	// escribir = capacidad directory:write; borrar = directory:delete.
	mux.Handle("GET /api/directory", a.authed(a.directoryHandler.List))
	mux.Handle("GET /api/directory/search", a.authed(a.directoryHandler.Search))
	mux.Handle("GET /api/directory/export", a.withCapability(capDirectoryWrite, middleware.LongRunning(a.directoryHandler.Export)))
	mux.Handle("GET /api/directory/{id}", a.authed(a.directoryHandler.Get))
	mux.Handle("POST /api/directory", a.withCapability(capDirectoryWrite, a.directoryHandler.Create))
	mux.Handle("PUT /api/directory/{id}", a.withCapability(capDirectoryWrite, a.directoryHandler.Update))
	mux.Handle("DELETE /api/directory/{id}", a.withCapability(capDirectoryDelete, a.directoryHandler.Delete))
	mux.Handle("POST /api/directory/bulk-delete", a.withCapability(capDirectoryDelete, a.directoryHandler.BulkDelete))
	mux.Handle("POST /api/directory/bulk-update", a.withCapability(capDirectoryWrite, a.directoryHandler.BulkUpdate))
	mux.Handle("POST /api/directory/import-csv", a.withCapability(capDirectoryWrite, middleware.LongRunning(a.directoryHandler.ImportCSV)))
	mux.Handle("POST /api/directory/merge-duplicates", a.admin(a.directoryHandler.MergeDuplicates))
	mux.Handle("GET /api/contacts/{id}/channels", a.authed(a.directoryHandler.ListContactChannels))
	mux.Handle("POST /api/contacts/{id}/channels", a.withCapability(capDirectoryWrite, a.directoryHandler.AddContactChannel))
	mux.Handle("DELETE /api/contacts/{id}/channels/{channelId}", a.withCapability(capDirectoryWrite, a.directoryHandler.DeleteContactChannel))
	mux.Handle("GET /api/users/{id}/channels", a.authed(a.directoryHandler.ListUserChannels))
	mux.Handle("POST /api/users/{id}/channels", a.admin(a.directoryHandler.AddUserChannel))
	mux.Handle("DELETE /api/users/{id}/channels/{channelId}", a.admin(a.directoryHandler.DeleteUserChannel))

	// Equipos (Fase 6). Activos y cobertura territorial son del módulo NOC.
	mux.Handle("GET /api/team-groups", a.authed(a.teamsHandler.ListGroups))
	mux.Handle("POST /api/team-groups", a.admin(a.teamsHandler.CreateGroup))
	mux.Handle("GET /api/teams", a.authed(a.teamsHandler.List))
	mux.Handle("GET /api/teams/{id}", a.authed(a.teamsHandler.Get))
	mux.Handle("POST /api/teams", a.admin(a.teamsHandler.Create))
	mux.Handle("PATCH /api/teams/{id}", a.admin(a.teamsHandler.Patch))
	mux.Handle("POST /api/teams/bulk", a.admin(a.teamsHandler.Bulk))
	mux.Handle("POST /api/teams/{id}/members", a.admin(a.teamsHandler.AddMember))
	mux.Handle("DELETE /api/teams/{id}/members/{memberId}", a.admin(a.teamsHandler.RemoveMember))
	mux.Handle("GET /api/teams/{id}/coverage", a.nocAuthed(a.teamsHandler.ListCoverage))
	mux.Handle("POST /api/teams/{id}/coverage", a.nocAdmin(a.teamsHandler.AddCoverage))
	mux.Handle("DELETE /api/teams/{id}/coverage/{territorialUnitId}", a.nocAdmin(a.teamsHandler.RemoveCoverage))
	mux.Handle("GET /api/assets", a.nocOrArea(a.teamsHandler.ListAssets))
	mux.Handle("POST /api/assets", a.nocAdmin(a.teamsHandler.CreateAsset))
	mux.Handle("PATCH /api/assets/{id}", a.nocAdmin(a.teamsHandler.PatchAsset))

	// Motor de escalamiento (Fase 7). resolve/actions/notify/policies aplican el
	// gate de módulo según el scope del request (serviceId = SOC, assetId /
	// territorialUnitId = NOC), dentro del handler.
	mux.Handle("GET /api/services", a.socOrArea(a.escalationHandler.ListServices))
	mux.Handle("POST /api/services", a.socAdmin(a.escalationHandler.CreateService))
	mux.Handle("GET /api/client-alerts", a.admin(a.reportsHandler.ListClientAlerts))
	mux.Handle("GET /api/client-alerts/active", a.authed(a.reportsHandler.ActiveClientAlerts))
	mux.Handle("POST /api/client-alerts/{id}/ack", a.authed(a.reportsHandler.AckClientAlert))
	mux.Handle("POST /api/client-alerts", a.admin(a.reportsHandler.CreateClientAlert))
	mux.Handle("PUT /api/client-alerts/{id}", a.admin(a.reportsHandler.UpdateClientAlert))
	mux.Handle("DELETE /api/client-alerts/{id}", a.admin(a.reportsHandler.DeleteClientAlert))
}
