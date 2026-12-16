package main

import (
	"io"
	"log/slog"
	"testing"
)

func TestRateLimitDisabled(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cases := []struct {
		env, baseURL string
		want         bool
	}{
		{"", "http://127.0.0.1:8081", false},
		{"false", "http://localhost", false},
		{"true", "http://127.0.0.1:8081", true},
		{"1", "http://localhost", true},
		{"TRUE", "http://[::1]:8081", true},
		{"true", "https://bitacora.ejemplo.cl", false},
		{"true", "http://10.0.0.5", false},
		{"true", "http://localhost.evil.com", false},
	}
	for _, c := range cases {
		t.Setenv("RATE_LIMIT_DISABLED", c.env)
		if got := rateLimitDisabled(c.baseURL, logger); got != c.want {
			t.Errorf("RATE_LIMIT_DISABLED=%q con %s: got %v, want %v", c.env, c.baseURL, got, c.want)
		}
	}
}

func TestRejectExampleSecrets(t *testing.T) {
	for name, example := range exampleSecrets {
		for k := range exampleSecrets {
			t.Setenv(k, "valor-propio")
		}
		if err := rejectExampleSecrets("https://bitacora.ejemplo.cl"); err != nil {
			t.Fatalf("con secretos propios debe arrancar: %v", err)
		}
		t.Setenv(name, "x"+example+"x")
		if rejectExampleSecrets("https://bitacora.ejemplo.cl") == nil {
			t.Errorf("%s de ejemplo debería impedir el arranque", name)
		}
		if err := rejectExampleSecrets("http://127.0.0.1:8081"); err != nil {
			t.Errorf("en local se permite: %v", err)
		}
	}
}
