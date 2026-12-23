package middleware

import (
	"net/http"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/modules"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
)

// ReadOnly: el auditor y el invitado leen, no operan.
func (u AuthenticatedUser) ReadOnly() bool { return u.Role == "auditor" || u.Role == "guest" }

// ReadOnlyRoles deja al auditor y al invitado solo leer. Las rutas propias de
// cada persona (su perfil, sus avisos, sus notas) no pasan por acá.
func ReadOnlyRoles(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := UserFromContext(r.Context())
		if ok && user.ReadOnly() && r.Method != http.MethodGet && r.Method != http.MethodHead {
			problemdetails.Write(w, r, http.StatusForbidden, "read-only-role", "tu rol es solo de lectura")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireOperational: perfil Operativo de SOC o NOC (la regla con que el menú
// muestra Reportes y la Bitácora, spec/16 §3.2), el administrador o el
// auditor. Deja en el contexto el alcance (ModuleScopeFromContext) para que el
// handler filtre por ámbito: el admin y el auditor, ScopeBoth.
func RequireOperational(access ModuleAccess) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, ok := UserFromContext(r.Context())
			if !ok {
				problemdetails.Write(w, r, http.StatusUnauthorized, "missing-token", "no autenticado")
				return
			}
			scope := modules.ScopeBoth
			if user.Role != "admin" && user.Role != "auditor" {
				flags, err := access.InstanceFlags(r.Context())
				var codes []string
				if err == nil {
					codes, err = access.UserModuleAreaCodes(r.Context(), user.ID)
				}
				if err != nil {
					problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo leer el alcance del usuario")
					return
				}
				if scope = modules.EffectiveScope(flags, codes); scope == modules.ScopeNone {
					problemdetails.Write(w, r, http.StatusForbidden, "module-not-in-scope", "esta sección es del perfil Operativo de SOC o NOC")
					return
				}
			}
			next.ServeHTTP(w, r.WithContext(WithModuleScope(r.Context(), scope)))
		})
	}
}
