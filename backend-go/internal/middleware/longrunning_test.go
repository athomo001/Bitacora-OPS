package middleware_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
)

func TestLongRunning_SobreviveAlPlazoDelServidor(t *testing.T) {
	slow := func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(400 * time.Millisecond):
			_, _ = io.WriteString(w, "listo")
		}
	}
	get := func(h http.HandlerFunc) string {
		srv := httptest.NewUnstartedServer(h)
		srv.Config.ReadTimeout, srv.Config.WriteTimeout = 100*time.Millisecond, 100*time.Millisecond
		srv.Start()
		defer srv.Close()
		resp, err := http.Get(srv.URL)
		if err != nil {
			return ""
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return string(body)
	}
	if got := get(slow); got == "listo" {
		t.Fatal("sin LongRunning el plazo del servidor debería cortar la respuesta")
	}
	if got := get(middleware.LongRunning(slow)); got != "listo" {
		t.Fatalf("con LongRunning la respuesta llegó cortada: %q", got)
	}
}
