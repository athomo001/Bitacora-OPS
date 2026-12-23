package main

import (
	"net/http"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/handler"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/modules"
)

// Capacidades de permission_groups usadas en las rutas (HU-PERM-1).
const (
	capDirectoryWrite  = "directory:write"
	capDirectoryDelete = "directory:delete"
	// Cambiar el cliente de un ticket registrado mal (se asigna a N2, N3… por grupo).
	capTicketsChangeClient = "tickets:change_client"
)

// Composición de middlewares por ruta — ver internal/middleware/auth.go:
// RequireNotForcedPasswordChange NO se aplica a las 4 rutas que
// spec/04-contratos-api.md permite mientras must_change_password=true.
// authed: cualquiera con sesión; auditor e invitado, solo lectura.
func (a *app) authed(h http.HandlerFunc) http.Handler {
	return a.authMW.RequireAuth(a.apiRateLimit(middleware.RequireNotForcedPasswordChange(middleware.ReadOnlyRoles(h))))
}

// selfService: lo propio de cada persona, también para el auditor.
func (a *app) selfService(h http.HandlerFunc) http.Handler {
	return a.authMW.RequireAuth(a.apiRateLimit(middleware.RequireNotForcedPasswordChange(h)))
}

func (a *app) authedAllowForced(h http.HandlerFunc) http.Handler {
	return a.authMW.RequireAuth(a.apiRateLimit(h))
}

func (a *app) admin(h http.HandlerFunc) http.Handler {
	return a.authMW.RequireAuth(a.apiRateLimit(middleware.RequireNotForcedPasswordChange(middleware.RequireRole("admin")(h))))
}

// operator: quien opera (admin o analista); no auditor ni invitado.
func (a *app) operator(h http.HandlerFunc) http.Handler {
	return a.authMW.RequireAuth(a.apiRateLimit(middleware.RequireNotForcedPasswordChange(middleware.RequireRole("admin", "user")(h))))
}

func (a *app) adminOrAuditor(h http.HandlerFunc) http.Handler {
	return a.authMW.RequireAuth(a.apiRateLimit(middleware.RequireNotForcedPasswordChange(middleware.RequireRole("admin", "auditor")(h))))
}

func (a *app) public(h http.HandlerFunc) http.Handler {
	return a.apiRateLimit(h)
}

func (a *app) ticketAuthed(h http.HandlerFunc) http.Handler {
	return a.authed(func(w http.ResponseWriter, r *http.Request) {
		a.ticketsHandler.RequireEnabled(w, r, h)
	})
}

func (a *app) ticketAdmin(h http.HandlerFunc) http.Handler {
	return a.admin(func(w http.ResponseWriter, r *http.Request) {
		a.ticketsHandler.RequireEnabled(w, r, h)
	})
}

// operational: Reportes (historial con correos a clientes y sus destinatarios).
func (a *app) operational(h http.HandlerFunc) http.Handler {
	return a.selfService(middleware.RequireOperational(a.moduleAccess)(h).ServeHTTP)
}

// logbook: la Bitácora es del Operativo de SOC/NOC, el admin y el auditor; deja
// en el contexto qué ámbitos ve cada uno (SOC: SOC y General; NOC: NOC y General).
func (a *app) logbook(h http.HandlerFunc) http.Handler {
	return a.authed(middleware.RequireOperational(a.moduleAccess)(h).ServeHTTP)
}

// operatorLogbook: lo de la Bitácora que escribe en GLPI (no auditor ni invitado).
func (a *app) operatorLogbook(h http.HandlerFunc) http.Handler {
	return a.operator(middleware.RequireOperational(a.moduleAccess)(h).ServeHTTP)
}

// ticketLogbook: acciones de la Ticketera sobre una entrada de la Bitácora.
func (a *app) ticketLogbook(h http.HandlerFunc) http.Handler {
	return a.ticketAuthed(middleware.RequireOperational(a.moduleAccess)(h).ServeHTTP)
}

func (a *app) nocAuthed(h http.HandlerFunc) http.Handler {
	return a.authMW.RequireAuth(a.apiRateLimit(middleware.RequireNotForcedPasswordChange(middleware.RequireModule(a.moduleAccess, modules.NOC)(h))))
}

func (a *app) nocAdmin(h http.HandlerFunc) http.Handler {
	return a.authMW.RequireAuth(a.apiRateLimit(middleware.RequireNotForcedPasswordChange(middleware.RequireModule(a.moduleAccess, modules.NOC)(middleware.RequireRole("admin")(h)))))
}

func (a *app) socAdmin(h http.HandlerFunc) http.Handler {
	return a.authMW.RequireAuth(a.apiRateLimit(middleware.RequireNotForcedPasswordChange(middleware.RequireModule(a.moduleAccess, modules.SOC)(middleware.RequireRole("admin")(h)))))
}

// Lecturas de catálogo que también usa la gente de un área propia (9e).
func (a *app) socOrArea(h http.HandlerFunc) http.Handler {
	return a.authMW.RequireAuth(a.apiRateLimit(middleware.RequireNotForcedPasswordChange(middleware.RequireModuleOrOwnArea(a.moduleAccess, a.moduleAccess, modules.SOC)(h))))
}

func (a *app) nocOrArea(h http.HandlerFunc) http.Handler {
	return a.authMW.RequireAuth(a.apiRateLimit(middleware.RequireNotForcedPasswordChange(middleware.RequireModuleOrOwnArea(a.moduleAccess, a.moduleAccess, modules.NOC)(h))))
}

// Permiso por capacidad de permission_groups (HU-PERM-1); admin pasa siempre.
// La capacidad no levanta el solo lectura del auditor y del invitado.
func (a *app) withCapability(capability string, h http.HandlerFunc) http.Handler {
	return a.authMW.RequireAuth(a.apiRateLimit(middleware.RequireNotForcedPasswordChange(middleware.ReadOnlyRoles(middleware.RequireCapability(a.moduleAccess, capability)(h)))))
}

// 9e: jefatura de área o admin; el handler verifica que el área sea suya.
func (a *app) areaLead(h http.HandlerFunc) http.Handler {
	return a.withCapability(handler.CapAreaLead, h)
}

func (a *app) ticketCapability(capability string, h http.HandlerFunc) http.Handler {
	return a.withCapability(capability, func(w http.ResponseWriter, r *http.Request) {
		a.ticketsHandler.RequireEnabled(w, r, h)
	})
}

// 10f: el auditor también entra, a la Calidad de todas las áreas.
func (a *app) leadOrAuditor(h http.HandlerFunc) http.Handler {
	lead := middleware.RequireCapability(a.moduleAccess, handler.CapAreaLead)(h)
	return a.authed(func(w http.ResponseWriter, r *http.Request) {
		if u, ok := middleware.UserFromContext(r.Context()); ok && u.Role == "auditor" {
			h(w, r)
			return
		}
		lead.ServeHTTP(w, r)
	})
}

// LongRunning: un directorio lento o con grupos grandes tarda más que una pantalla.
func (a *app) ldapAdmin(next http.HandlerFunc) http.Handler {
	return a.admin(a.ldapHandler.RequireSuperAdmin(middleware.LongRunning(next)))
}

// Complementos (spec/11 §5). La funcionalidad "complements" se revisa por
// request: apagarla corta la administración, el menú y la Runtime API.
func (a *app) complAdmin(h http.HandlerFunc) http.Handler {
	return a.admin(func(w http.ResponseWriter, r *http.Request) { a.complementsHandler.RequireEnabled(w, r, h) })
}

func (a *app) complAuthed(h http.HandlerFunc) http.Handler {
	return a.authed(func(w http.ResponseWriter, r *http.Request) { a.complementsHandler.RequireEnabled(w, r, h) })
}

// complOpen: abrir un complemento y que lea datos es leer, aunque sea POST: el auditor también puede.
func (a *app) complOpen(h http.HandlerFunc) http.Handler {
	return a.selfService(func(w http.ResponseWriter, r *http.Request) { a.complementsHandler.RequireEnabled(w, r, h) })
}
