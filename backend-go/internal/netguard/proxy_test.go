package netguard

import "testing"

// Con HTTPS_PROXY puesto, Control solo vería la IP del proxy (S-45).
func TestTransportIgnoraProxyDelEntorno(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://proxy.invalid:3128")
	if Transport().Proxy != nil {
		t.Fatal("el transporte no debe usar proxy")
	}
}
