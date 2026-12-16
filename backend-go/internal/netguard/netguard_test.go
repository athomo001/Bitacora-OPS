package netguard

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestBlocked(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1": true, "::1": true, "0.0.0.0": true, "::ffff:127.0.0.1": true,
		"169.254.169.254": true, "::ffff:169.254.169.254": true, "fe80::1%eth0": true, "fd00:ec2::254": true, "100.100.100.200": true,
		"10.0.0.5": false, "172.18.0.3": false, "192.168.1.10": false, "8.8.8.8": false, "fd12::1": false,
	} {
		if got := blocked(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s: bloqueada = %v, se esperaba %v", addr, got, want)
		}
	}
}

// También con un nombre: «localhost» se revisa ya resuelto.
func TestTransportBloqueaLaPropiaMaquina(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	client := &http.Client{Transport: Transport()}
	if resp, err := client.Get(srv.URL); err == nil {
		resp.Body.Close()
		t.Fatal("se conectó a esta misma máquina")
	}
	AllowLoopback = true
	defer func() { AllowLoopback = false }()
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("en desarrollo sí se puede: %v", err)
	}
	resp.Body.Close()
}
