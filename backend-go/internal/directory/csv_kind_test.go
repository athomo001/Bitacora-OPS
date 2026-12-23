package directory

import "testing"

// La columna Tipo del legacy: "List"/"Lista" es una lista de correo; lo demás
// (el legacy escribía "External") o sin columna, una persona.
func TestParseCSV_Tipo(t *testing.T) {
	rows, errs := ParseCSV("Nombre,Tipo\nSoporte,List\nMesa,lista\nAna,External\nBeto,\n")
	if len(errs) != 0 || len(rows) != 4 {
		t.Fatalf("%d filas, errores %v", len(rows), errs)
	}
	for i, want := range []bool{true, true, false, false} {
		if rows[i].List != want {
			t.Errorf("%s: lista=%v, esperaba %v", rows[i].Name, rows[i].List, want)
		}
	}
	if rows, _ := ParseCSV("Nombre\nAna\n"); rows[0].List {
		t.Error("sin columna Tipo es una persona")
	}
}
