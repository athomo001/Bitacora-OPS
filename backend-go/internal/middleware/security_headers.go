package middleware

import (
	"net/http"
	"strings"
)

// SecurityHeaders pone las cabeceras de seguridad en todas las respuestas. Un
// handler con una política más estricta (archivos subidos) la reemplaza.
// frameOrigin es el origen aislado de los complementos, lo único externo que
// la app embebe. La sesión vive en localStorage: sin scripts en línea ni de
// otros sitios, un HTML que se cuele no puede leerla.
func SecurityHeaders(publicBaseURL, frameOrigin string) func(http.Handler) http.Handler {
	csp := strings.Join([]string{
		"default-src 'self'",
		"script-src 'self'",
		// Angular y los correos de muestra llevan estilos en línea.
		"style-src 'self' 'unsafe-inline'",
		"font-src 'self' data:",
		// Logos, avatares y mosaicos del mapa pueden venir de una URL externa.
		"img-src 'self' data: blob: http: https:",
		"connect-src 'self'",
		"frame-src " + strings.TrimSpace("'self' "+frameOrigin),
		"frame-ancestors 'self'",
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
	}, "; ")
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Security-Policy", csp)
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "SAMEORIGIN")
			h.Set("Referrer-Policy", "same-origin")
			if strings.HasPrefix(publicBaseURL, "https://") {
				h.Set("Strict-Transport-Security", "max-age=31536000")
			}
			next.ServeHTTP(w, r)
		})
	}
}
