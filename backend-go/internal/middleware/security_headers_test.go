package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
)

func TestSecurityHeaders(t *testing.T) {
	get := func(base string) http.Header {
		w := httptest.NewRecorder()
		middleware.SecurityHeaders(base, "http://127.0.0.1:8082")(http.NotFoundHandler()).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		return w.Header()
	}
	h := get("https://bitacora.local")
	csp := h.Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self';") || !strings.Contains(csp, "frame-src 'self' http://127.0.0.1:8082;") {
		t.Errorf("CSP: %s", csp)
	}
	if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Strict-Transport-Security") == "" {
		t.Errorf("faltan cabeceras: %v", h)
	}
	if get("http://localhost").Get("Strict-Transport-Security") != "" {
		t.Error("sin HTTPS no va HSTS")
	}
}
