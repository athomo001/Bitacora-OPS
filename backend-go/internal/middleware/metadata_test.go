package middleware

import (
	"net/http/httptest"
	"testing"
)

func TestClientIPSoloLeCreeAlProxy(t *testing.T) {
	for _, c := range []struct{ peer, forwarded, want string }{
		{"172.18.0.4:51000", "200.1.2.3", "200.1.2.3"},
		{"172.18.0.4:51000", "200.1.2.3, 10.0.0.1", "200.1.2.3"},
		{"[::1]:51000", "200.1.2.3", "200.1.2.3"},
		{"200.9.9.9:51000", "1.1.1.1", "200.9.9.9"},
		{"127.0.0.1:51000", "", "127.0.0.1"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.peer
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-For", c.forwarded)
		}
		if got := clientIP(r); got != c.want {
			t.Errorf("%s (%q): %s, esperaba %s", c.peer, c.forwarded, got, c.want)
		}
	}
}
