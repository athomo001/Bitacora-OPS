package handler

import (
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestValidEntryType(t *testing.T) {
	for _, tp := range []string{"operativa", "incidente", "ofensa"} {
		if !validEntryType(tp) {
			t.Fatalf("%q debería ser un entryType válido", tp)
		}
	}
	if validEntryType("checklist") {
		t.Fatal("'checklist' es un valor del ENUM reservado para el auto-inyectado de la Fase 11, no para POST /api/entries manual")
	}
	if validEntryType("inventado") {
		t.Fatal("un valor fuera del ENUM no debería validar")
	}
}

func TestAttachmentURL_RoundTrip(t *testing.T) {
	id := uuid.New()
	url := attachmentURL(id)
	got, ok := attachmentIDFromURL(url)
	if !ok || got != id {
		t.Fatalf("round-trip falló: url=%q got=%v ok=%v", url, got, ok)
	}
}

func TestAttachmentIDFromURL_RejectsGarbage(t *testing.T) {
	cases := []string{"", "/api/attachments/no-es-un-uuid", "https://evil.example/api/attachments/" + uuid.New().String(), "/api/entries/" + uuid.New().String()}
	for _, c := range cases {
		if _, ok := attachmentIDFromURL(c); ok {
			t.Fatalf("%q no debería resolver a un id válido", c)
		}
	}
}

func TestParseEntryFilters_ToDateIsInclusiveOfWholeDay(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/entries?from=2026-09-01&to=2026-09-05", nil)
	f, err := parseEntryFilters(req, time.UTC)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if !f.FromDate.Valid || f.FromDate.Time.Format("2006-01-02") != "2026-09-01" {
		t.Fatalf("from mal parseado: %+v", f.FromDate)
	}
	// "to" debe cubrir el día 05 completo: el límite exclusivo real es el 06.
	if !f.ToDate.Valid || f.ToDate.Time.Format("2006-01-02") != "2026-09-06" {
		t.Fatalf("to debería ajustarse a medianoche del día siguiente, got %+v", f.ToDate)
	}
}

func TestParseEntryFilters_UsaElDiaDeLaInstalacion(t *testing.T) {
	loc := time.FixedZone("Chile", -3*3600)
	f, err := parseEntryFilters(httptest.NewRequest("GET", "/api/entries?from=2026-09-01&to=2026-09-01", nil), loc)
	if err != nil {
		t.Fatal(err)
	}
	night := time.Date(2026, 9, 1, 22, 0, 0, 0, loc) // en UTC ya es el día 2
	if night.Before(f.FromDate.Time) || !night.Before(f.ToDate.Time) {
		t.Fatalf("la entrada de las 22:00 quedó fuera de su día: %v a %v", f.FromDate.Time, f.ToDate.Time)
	}
}

func TestCSVCellsNeutralizaFormulas(t *testing.T) {
	in := []string{"=HYPERLINK(1)", "@x", "+56 9 1234 5678", "-33.4489", "texto", ""}
	want := []string{"'=HYPERLINK(1)", "'@x", "+56 9 1234 5678", "-33.4489", "texto", ""}
	for i, got := range csvCells(in) {
		if got != want[i] {
			t.Errorf("%q → %q, se esperaba %q", in[i], got, want[i])
		}
	}
}

func TestParseEntryFilters_InvalidDateIsRejected(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/entries?from=no-es-una-fecha", nil)
	if _, err := parseEntryFilters(req, time.UTC); err == nil {
		t.Fatal("una fecha mal formada debería devolver error, no ignorarse en silencio")
	}
}

func TestParseEntryFilters_QAcceptsLooseOperatorCharacters(t *testing.T) {
	// HU-7: 'q' se resuelve con websearch_to_tsquery, no debe rechazarse acá
	// (la validación de sintaxis de tsquery ocurre en Postgres, y
	// websearch_to_tsquery nunca lanza error de sintaxis) — este test solo
	// confirma que el parseo de filtros no le pone restricciones propias.
	params := url.Values{"q": {`"firewall &"`}}
	req := httptest.NewRequest("GET", "/api/entries?"+params.Encode(), nil)
	f, err := parseEntryFilters(req, time.UTC)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if !f.Q.Valid {
		t.Fatal("q con caracteres de operador sueltos debería seguir pasando tal cual a la capa de datos")
	}
}
