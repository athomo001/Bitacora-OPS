package handler

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestAggregateReport_SumaMesesYPromediaCalidad(t *testing.T) {
	ana := uuid.New()
	mk := func(tasks, onTime, q int) monthlyDataDTO {
		p := monthlyPersonDTO{ID: ana, Name: "Ana", Tasks: tasks, OnTime: onTime, DoneLate: tasks - onTime, Entries: 10, Quality: q}
		return monthlyDataDTO{People: []monthlyPersonDTO{p}, Total: p}
	}
	got := aggregateReport([]monthlyDataDTO{mk(10, 9, 80), mk(10, 7, -1), mk(10, 8, 90)})
	if got.Totals.Tasks != 30 || got.Totals.onTimePct() != 80 || got.Totals.Entries != 30 {
		t.Fatalf("totales: %+v", got.Totals)
	}
	if got.Totals.Quality != 85 || len(got.People) != 1 || got.People[0].Quality != 85 {
		t.Fatalf("calidad: %+v %+v", got.Totals, got.People)
	}
}

func TestBuildFindings_AnalizaYAvisa(t *testing.T) {
	mix := func(op, of int) map[string]map[string]int {
		return map[string]map[string]int{"2026-07": {"operativa": op, "ofensa": of}}
	}
	cur := reportExtras{Mix: mix(60, 40), Checks: map[string][2]int{"2026-07": {10, 4}}, Tags: []countOf{{"alfa", 30}, {"beta", 10}}, RedServices: []countOf{{"Zabbix", 5}}}
	prv := reportExtras{Mix: mix(120, 30), Checks: map[string][2]int{"2026-06": {10, 1}}}
	for h := 0; h < 24; h++ {
		cur.Load[6][h] = 2 // todo en domingo: fuera de horario
	}
	in := insightInput{Months: []string{"2026-07"}, CurX: cur, PrvX: prv, Bitacora: true,
		Cur: reportData{Totals: reportTotals{Tasks: 10, OnTime: 7, DoneLate: 3}}, Prev: reportData{Totals: reportTotals{Tasks: 10, OnTime: 9, DoneLate: 1}}}
	findings, attention := buildFindings(in)
	text := ""
	for _, f := range findings {
		text += f.Headline + " " + f.Body + "\n"
	}
	for _, want := range []string{"100 entradas", "un 33% menos", "«alfa»", "Zabbix", "4 de 10 chequeos", "domingo", "70%"} {
		if !strings.Contains(text, want) {
			t.Errorf("falta %q en:\n%s", want, text)
		}
	}
	joined := strings.Join(attention, "\n")
	for _, want := range []string{"cayó un 33%", "subieron 30 puntos", "fuera del horario hábil", "bajo el 85%"} {
		if !strings.Contains(joined, want) {
			t.Errorf("falta alerta %q en:\n%s", want, joined)
		}
	}
	if len(in.Months) == 1 && monthLabel("2026-07") != "jul 26" {
		t.Error("monthLabel")
	}
}
