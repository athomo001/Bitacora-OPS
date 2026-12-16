package web

import (
	"net/http/httptest"
	"testing"
)

func TestHandlerRutasYCache(t *testing.T) {
	h, err := Handler()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		path, cache string
		status      int
	}{
		{"/api/no-existe", "", 404},
		{"/", "no-cache", 200},
		{"/entries", "no-cache", 200},
		{"/main-ABCD1234.js", "no-cache", 200}, // no existe: es la página, no se guarda un año
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", c.path, nil))
		if w.Code != c.status || w.Header().Get("Cache-Control") != c.cache {
			t.Errorf("%s: %d %q", c.path, w.Code, w.Header().Get("Cache-Control"))
		}
	}
	for name, want := range map[string]bool{"/main-ABCD1234.js": true, "/media/inter-0A1B2C3D.woff2": true, "/favicon.ico": false, "/assets/login-fondo.png": false} {
		if hashedFile.MatchString(name) != want {
			t.Errorf("%s: con hash = %v", name, !want)
		}
	}
}
