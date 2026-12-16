package middleware

import (
	"net"
	"net/http"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/google/uuid"
)

// Metadata puebla audit.RequestMeta en cada request (autenticada o no) —
// spec/07-backend-arquitectura-go.md sección 6.1. Se registra primero en la
// cadena de middlewares, antes de auth, para que hasta un intento de login
// fallido quede con contexto completo en audit_log.
func Metadata(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := r.Header.Get("X-Request-ID")
		if requestID == "" {
			requestID = uuid.NewString()
		}

		ctx := audit.WithRequestMeta(r.Context(), audit.RequestMeta{
			RequestID: requestID,
			IP:        clientIP(r),
			Method:    r.Method,
			Path:      r.URL.Path,
			UserAgent: r.UserAgent(),
		})

		w.Header().Set("X-Request-ID", requestID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// clientIP prioriza X-Forwarded-For (Caddy delante, spec/07-backend-arquitectura-go.md
// sección 3) sobre RemoteAddr, que detrás de un proxy siempre sería la IP
// del propio Caddy. Solo se le cree a un vecino de red privada: expuesta
// directo a internet, cualquiera falsearía su IP para evitar los límites.
// shortcut: un equipo de la LAN con acceso directo al puerto de la app aún
// puede falsearla; si se publica ese puerto, fijar la IP del proxy.
func clientIP(r *http.Request) string {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		peer = r.RemoteAddr
	}
	if ip := net.ParseIP(peer); ip != nil && !ip.IsPrivate() && !ip.IsLoopback() {
		return peer
	}
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		// Puede venir "cliente, proxy1, proxy2" — el primero es el real.
		for i, c := range forwarded {
			if c == ',' {
				return forwarded[:i]
			}
		}
		return forwarded
	}
	return peer
}
