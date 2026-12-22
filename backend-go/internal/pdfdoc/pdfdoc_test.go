package pdfdoc

import (
	"bytes"
	"testing"
)

func TestDoc_GeneraUnPDFConTodosLosBloques(t *testing.T) {
	d := New("Informe", "Pie")
	d.Cover("Org", "Informe de gestión", "Año 2026", []string{"Período|2026"}, "Confidencial")
	d.Section("Resumen")
	d.Stats([]Stat{{"92%", "Tareas a tiempo", "+3 pts"}, {"10", "Tickets", ""}})
	d.Finding(1, "Titular", "Análisis con ñ y tildes")
	d.StackedBars("Entradas", []string{"jul", "ago"}, []string{"A", "B"}, [][]int{{3, 4}, {1, 0}})
	d.Line("A tiempo", []string{"jul", "ago", "sep"}, []int{80, -1, 90})
	d.HBars("Temas", []Bar{{"uno", 3, "3 (50%)", false}, {"dos", 1, "1", true}})
	d.Table([]string{"Nombre", "Total"}, []float64{120, 54}, [][]string{{"Ana", "3"}})
	d.Bullets([]string{"uno"})
	d.Note("aviso")
	out, err := d.Finish()
	if err != nil || !bytes.HasPrefix(out, []byte("%PDF-")) || len(out) < 1500 {
		t.Fatalf("PDF inválido: %v (%d bytes)", err, len(out))
	}
}
