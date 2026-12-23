package main

import (
	"net/http"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/handler"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
)

// Ingreso, personas, áreas, permisos y directorio del dominio.
func (a *app) usersRoutes(mux *http.ServeMux) {
	// Setup (Fase 4 tarea 0 — ver nota en spec/02-alcance-y-roadmap.md)
	mux.Handle("GET /api/setup/status", a.public(a.setupHandler.Status))
	mux.Handle("POST /api/setup/bootstrap", a.public(a.setupHandler.Bootstrap))

	// Auth
	mux.Handle("POST /api/auth/login", a.public(a.authHandler.Login))
	mux.Handle("POST /api/auth/mfa/authenticate", a.public(a.authHandler.MFAAuthenticate))
	mux.Handle("POST /api/auth/mfa/setup", a.selfService(a.authHandler.MFASetup))
	mux.Handle("POST /api/auth/mfa/verify", a.selfService(a.authHandler.MFAVerify))
	mux.Handle("POST /api/auth/mfa/disable", a.selfService(a.authHandler.MFADisable))
	mux.Handle("GET /api/auth/password-policy", a.public(a.passwordPolicyHandler.Get))
	mux.Handle("PUT /api/config/password-policy", a.admin(a.passwordPolicyHandler.Update))
	mux.Handle("POST /api/auth/logout", a.authedAllowForced(a.authHandler.Logout))
	mux.Handle("POST /api/auth/forgot-password", a.public(a.authHandler.ForgotPassword))
	mux.Handle("POST /api/auth/reset-password", a.public(a.authHandler.ResetPassword))
	mux.Handle("GET /api/users/me", a.authedAllowForced(a.authHandler.Me))
	mux.Handle("PATCH /api/users/me", a.authedAllowForced(a.authHandler.UpdateMyProfile))
	mux.Handle("PUT /api/users/me/password", a.authedAllowForced(a.authHandler.ChangeMyPassword))
	mux.Handle("GET /api/users/me/capabilities", a.authed(a.permissionGroupsHandler.MyCapabilities))

	// Usuarios (admin). Listar, crear, editar, sus grupos y su ubicación también
	// el admin de departamento, con la gente de sus áreas (el handler revisa).
	mux.Handle("GET /api/users", a.operator(a.usersHandler.List))
	mux.Handle("GET /api/users/cargos", a.operator(a.usersHandler.Cargos))
	mux.Handle("POST /api/users", a.operator(a.usersHandler.Create))
	mux.Handle("PATCH /api/users/{id}", a.operator(a.usersHandler.Patch))
	mux.Handle("DELETE /api/users/{id}", a.admin(a.usersHandler.Delete))
	mux.Handle("POST /api/users/{id}/anonymize", a.admin(a.usersHandler.Anonymize))
	mux.Handle("GET /api/users/{id}/links", a.admin(a.usersHandler.Links))
	mux.Handle("POST /api/users/force-reset-all", a.admin(middleware.LongRunning(a.usersHandler.ForceResetAll)))
	mux.Handle("GET /api/users/import/template", a.admin(a.bulkImport.UsersTemplate))
	mux.Handle("GET /api/users/export", a.admin(middleware.LongRunning(a.bulkImport.UsersExport)))
	mux.Handle("POST /api/users/import", a.admin(middleware.LongRunning(a.bulkImport.Users)))
	mux.Handle("GET /api/users/{id}/permission-groups", a.operator(a.permissionGroupsHandler.ListUserGroups))
	mux.Handle("PUT /api/users/{id}/permission-groups", a.operator(a.permissionGroupsHandler.ReplaceUserGroups))
	mux.Handle("GET /api/users/{id}/placement", a.operator(a.placementHandler.Get))
	mux.Handle("PUT /api/users/{id}/placement", a.operator(a.placementHandler.Put))

	// Ficha del área: la gente de un área (Áreas y niveles → un área → Personas).
	mux.Handle("GET /api/areas/{code}/people", a.admin(a.placementHandler.AreaPeople))
	mux.Handle("POST /api/areas/{code}/people", a.admin(a.placementHandler.CreateAreaPerson))

	// Grupos de permisos
	mux.Handle("GET /api/permission-groups", a.authed(a.permissionGroupsHandler.List))
	mux.Handle("POST /api/permission-groups", a.operator(a.permissionGroupsHandler.Create))
	mux.Handle("GET /api/areas", a.operator(a.areasHandler.List))
	mux.Handle("GET /api/departments", a.admin(a.departmentsHandler.List))
	mux.Handle("POST /api/departments", a.admin(a.departmentsHandler.Create))
	mux.Handle("PATCH /api/departments/{id}", a.admin(a.departmentsHandler.Patch))
	mux.Handle("PUT /api/departments/{id}/leads", a.admin(a.departmentsHandler.SetLeads))
	mux.Handle("PUT /api/departments/{id}/admins", a.admin(a.departmentsHandler.SetAdmins))
	mux.Handle("DELETE /api/departments/{id}", a.admin(a.departmentsHandler.Delete))
	mux.Handle("GET /api/departments/csm-people", a.admin(a.departmentsHandler.CSMPeople))
	mux.Handle("PUT /api/departments/csm-all", a.admin(a.departmentsHandler.SetCSMAll))
	mux.Handle("PUT /api/departments/{id}/csms", a.admin(a.departmentsHandler.SetCSMs))
	mux.Handle("POST /api/areas", a.admin(a.areasHandler.Create))
	mux.Handle("PATCH /api/areas/{code}", a.admin(a.areasHandler.Patch))

	// Borrar un área vacía, o unirla a otra (todo pasa al destino) para dejarla vacía.
	mux.Handle("GET /api/areas/{code}/usage", a.admin(a.areasHandler.Usage))
	mux.Handle("DELETE /api/areas/{code}", a.admin(a.areasHandler.Delete))
	mux.Handle("POST /api/areas/{code}/merge", a.admin(a.areasHandler.Merge))
	mux.Handle("GET /api/levels", a.operator(a.areasHandler.ListLevels))
	mux.Handle("POST /api/levels", a.admin(a.areasHandler.CreateLevel))
	mux.Handle("PUT /api/levels/order", a.admin(a.areasHandler.OrderLevels))
	mux.Handle("PATCH /api/levels/{id}", a.admin(a.areasHandler.RenameLevel))
	mux.Handle("GET /api/team/areas", a.leadOrAuditor(a.teamHandler.Areas))
	mux.Handle("GET /api/team/quality", a.leadOrAuditor(a.teamHandler.Quality))
	mux.Handle("GET /api/team/activity", a.leadOrAuditor(a.teamHandler.Activity))

	// Departamentos que dirige (o, el auditor, los que tienen Calidad): Mi equipo del departamento.
	mux.Handle("GET /api/team/departments", a.leadOrAuditor(a.teamHandler.Departments))
	mux.Handle("GET /api/team", a.withCapability(handler.CapAreaLead, a.teamHandler.Get))
	mux.Handle("GET /api/team/people/{id}/tickets", a.withCapability(handler.CapAreaLead, a.teamHandler.PersonTickets))
	mux.Handle("POST /api/team/people", a.withCapability(handler.CapAreaLead, a.teamHandler.CreatePerson))
	mux.Handle("PUT /api/team/people/{id}/group", a.withCapability(handler.CapAreaLead, a.teamHandler.SetGroup))

	// Agregar a alguien que ya tiene cuenta y sacarlo del área (no da de baja la cuenta).
	mux.Handle("GET /api/team/candidates", a.withCapability(handler.CapAreaLead, a.teamHandler.Candidates))
	mux.Handle("POST /api/team/people/{id}/join", a.withCapability(handler.CapAreaLead, a.teamHandler.Join))
	mux.Handle("DELETE /api/team/people/{id}", a.withCapability(handler.CapAreaLead, a.teamHandler.Leave))

	// Resumen mensual (spec/16 §6.1, 9.7): se revisa en la app; la jefatura lo envía o lo descarga.
	mux.Handle("GET /api/team/monthly", a.withCapability(handler.CapAreaLead, a.teamHandler.Monthly))
	mux.Handle("POST /api/team/report", a.withCapability(handler.CapAreaLead, middleware.LongRunning(a.teamHandler.Report)))
	mux.Handle("POST /api/team/monthly/send", a.withCapability(handler.CapAreaLead, middleware.LongRunning(a.teamHandler.SendMonthly)))
	mux.Handle("PATCH /api/permission-groups/{id}", a.operator(a.permissionGroupsHandler.Patch))
	mux.Handle("GET /api/ldap/config", a.admin(a.ldapHandler.RequireSuperAdmin(a.ldapHandler.GetConfig)))
	mux.Handle("GET /api/ldap/password", a.admin(a.ldapHandler.RequireSuperAdmin(a.ldapHandler.Password)))
	mux.Handle("PUT /api/ldap/config", a.ldapAdmin(a.ldapHandler.PutConfig))
	mux.Handle("PUT /api/ldap/options", a.ldapAdmin(a.ldapHandler.SetOptions))
	mux.Handle("POST /api/ldap/test", a.ldapAdmin(a.ldapHandler.Test))
	mux.Handle("POST /api/ldap/test-user", a.ldapAdmin(a.ldapHandler.TestUser))
	mux.Handle("GET /api/ldap/groups", a.ldapAdmin(a.ldapHandler.Groups))
	mux.Handle("GET /api/ldap/rules", a.ldapAdmin(a.ldapHandler.Rules))
	mux.Handle("POST /api/ldap/rules", a.ldapAdmin(a.ldapHandler.CreateRule))
	mux.Handle("POST /api/ldap/rules/preview", a.ldapAdmin(a.ldapHandler.PreviewRule))
	mux.Handle("DELETE /api/ldap/rules/{id}", a.ldapAdmin(a.ldapHandler.DeleteRule))
	mux.Handle("GET /api/ldap/sync", a.ldapAdmin(a.ldapHandler.SyncPreview))
	mux.Handle("POST /api/ldap/sync", a.ldapAdmin(a.ldapHandler.SyncNow))

	// Por ubicar: también la jefatura del departamento (el handler revisa de cuál).
	mux.Handle("GET /api/ldap/pending", a.authed(a.ldapHandler.Pending))
	mux.Handle("PUT /api/ldap/pending/{id}", a.authed(a.ldapHandler.Place))
}
