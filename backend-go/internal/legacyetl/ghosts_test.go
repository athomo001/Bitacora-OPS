package legacyetl

import "testing"

func TestGhostEmail(t *testing.T) {
	for in, want := range map[string]string{
		"Ana.Perez":  "ana.perez@usuario-eliminado.invalid",
		"ex usuario": "ex-usuario@usuario-eliminado.invalid",
		"  Ñandú ":   "and@usuario-eliminado.invalid",
		"!!!":        "usuario@usuario-eliminado.invalid",
	} {
		if got := ghostEmail(in); got != want {
			t.Errorf("ghostEmail(%q) = %q, esperaba %q", in, got, want)
		}
	}
}
