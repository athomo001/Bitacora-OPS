// Package pdfdoc arma PDFs sobrios (A4) con fpdf, que es Go puro: portada,
// índice, texto, cifras, tablas y gráficos simples. Usa las fuentes base del
// PDF: sirven el español (tildes y ñ) pero no símbolos fuera de Latin-1.
package pdfdoc

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/go-pdf/fpdf"
)

type RGB [3]int

var (
	ink    = RGB{28, 33, 43}
	muted  = RGB{110, 118, 130}
	rule   = RGB{214, 218, 224}
	accent = RGB{30, 64, 120}
	// Serie de gráficos: un azul de marca y grises azulados; el rojo es solo para lo que está mal.
	Series = []RGB{{30, 64, 120}, {120, 144, 180}, {196, 205, 218}}
	Alert  = RGB{176, 52, 52}
)

type Doc struct {
	p       *fpdf.Fpdf
	tr      func(string) string
	toc     []tocEntry
	tocPage int
	logo    []byte
	logoFmt string
}

type tocEntry struct {
	title string
	page  int
}

func New(title, footer string) *Doc {
	p := fpdf.New("P", "mm", "A4", "")
	p.SetMargins(18, 18, 18)
	p.SetAutoPageBreak(true, 20)
	d := &Doc{p: p, tr: p.UnicodeTranslatorFromDescriptor("")}
	p.SetTitle(d.tr(title), false)
	p.AliasNbPages("")
	p.SetFooterFunc(func() {
		if p.PageNo() == 1 {
			return
		}
		p.SetDrawColor(rule[0], rule[1], rule[2])
		p.Line(18, 284, 192, 284)
		p.SetY(-12)
		p.SetFont("Helvetica", "", 8)
		d.color(muted)
		p.CellFormat(120, 5, d.tr(footer), "", 0, "L", false, 0, "")
		p.CellFormat(0, 5, d.tr(fmt.Sprintf("%d / {nb}", p.PageNo())), "", 0, "R", false, 0, "")
	})
	p.AddPage()
	return d
}

func (d *Doc) color(c RGB) { d.p.SetTextColor(c[0], c[1], c[2]) }

// WithLogo pone el logo de la organización en la portada. Solo PNG, JPEG y GIF;
// con cualquier otro formato (SVG, WebP) la portada sale sin logo.
func (d *Doc) WithLogo(data []byte, mime string) {
	switch mime {
	case "image/png":
		d.logoFmt = "PNG"
	case "image/jpeg":
		d.logoFmt = "JPG"
	case "image/gif":
		d.logoFmt = "GIF"
	default:
		return
	}
	d.logo = data
}

func (d *Doc) drawLogo(x, y, maxW, maxH float64) bool {
	if len(d.logo) == 0 {
		return false
	}
	info := d.p.RegisterImageOptionsReader("logo", fpdf.ImageOptions{ImageType: d.logoFmt}, bytes.NewReader(d.logo))
	if d.p.Err() || info == nil || info.Width() == 0 || info.Height() == 0 {
		d.p.ClearError()
		return false
	}
	w, h := maxW, maxW*info.Height()/info.Width()
	if h > maxH {
		w, h = maxH*info.Width()/info.Height(), maxH
	}
	d.p.ImageOptions("logo", x, y, w, h, false, fpdf.ImageOptions{ImageType: d.logoFmt}, 0, "")
	return true
}

// Cover: portada tipográfica (sin cajas de color) y reserva el índice en la página 2.
func (d *Doc) Cover(org, title, subtitle string, lines []string, classification string) {
	p := d.p
	p.SetFillColor(accent[0], accent[1], accent[2])
	p.Rect(18, 40, 2, 62, "F")
	p.SetXY(26, 38)
	p.SetFont("Helvetica", "B", 10)
	d.color(accent)
	if !d.drawLogo(26, 22, 70, 22) {
		p.CellFormat(0, 6, d.tr(strings.ToUpper(org)), "", 1, "L", false, 0, "")
	}
	p.SetXY(26, 52)
	p.SetFont("Helvetica", "B", 30)
	d.color(ink)
	p.MultiCell(160, 13, d.tr(title), "", "L", false)
	p.SetX(26)
	p.SetFont("Helvetica", "", 16)
	d.color(muted)
	p.MultiCell(160, 8, d.tr(subtitle), "", "L", false)
	p.SetXY(26, 150)
	p.SetFont("Helvetica", "", 11)
	for _, l := range lines {
		k, v, _ := strings.Cut(l, "|")
		p.SetX(26)
		d.color(muted)
		p.CellFormat(36, 7, d.tr(k), "", 0, "L", false, 0, "")
		d.color(ink)
		p.CellFormat(0, 7, d.tr(v), "", 1, "L", false, 0, "")
	}
	p.SetXY(18, 270)
	p.SetFont("Helvetica", "I", 8.5)
	d.color(muted)
	p.MultiCell(174, 4.5, d.tr(classification), "", "L", false)
	p.AddPage()
	d.tocPage = p.PageNo()
}

// Finish llena el índice con las secciones y sus páginas y devuelve el PDF.
func (d *Doc) Finish() ([]byte, error) {
	if d.tocPage > 0 {
		last := d.p.PageNo()
		d.p.SetPage(d.tocPage)
		d.p.SetXY(18, 22)
		d.p.SetFont("Helvetica", "B", 20)
		d.color(ink)
		d.p.CellFormat(0, 10, d.tr("Contenido"), "", 1, "L", false, 0, "")
		d.p.Ln(6)
		d.p.SetFont("Helvetica", "", 11.5)
		d.p.SetDrawColor(rule[0], rule[1], rule[2])
		for _, e := range d.toc {
			d.p.SetX(18)
			d.p.CellFormat(150, 9, d.tr(e.title), "B", 0, "L", false, 0, "")
			d.p.CellFormat(24, 9, fmt.Sprint(e.page), "B", 1, "R", false, 0, "")
		}
		d.p.SetPage(last)
	}
	var b bytes.Buffer
	if err := d.p.Output(&b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Section abre una sección en página nueva (y la anota en el índice).
func (d *Doc) Section(title string) {
	d.p.AddPage()
	d.toc = append(d.toc, tocEntry{title, d.p.PageNo()})
	d.p.SetFont("Helvetica", "B", 19)
	d.color(ink)
	d.p.CellFormat(0, 10, d.tr(title), "", 1, "L", false, 0, "")
	d.p.SetFillColor(accent[0], accent[1], accent[2])
	d.p.Rect(18, d.p.GetY()+1, 14, 0.9, "F")
	d.p.Ln(7)
}

func (d *Doc) room(h float64) {
	if d.p.GetY()+h > 276 {
		d.p.AddPage()
	}
}

func (d *Doc) Sub(text string) {
	d.room(16)
	d.p.Ln(2)
	d.p.SetFont("Helvetica", "B", 11.5)
	d.color(ink)
	d.p.CellFormat(0, 7, d.tr(text), "", 1, "L", false, 0, "")
}

func (d *Doc) Text(text string) {
	d.p.SetFont("Helvetica", "", 10.5)
	d.color(ink)
	d.p.MultiCell(0, 5.6, d.tr(text), "", "L", false)
	d.p.Ln(1.5)
}

func (d *Doc) Muted(text string) {
	d.p.SetFont("Helvetica", "", 9)
	d.color(muted)
	d.p.MultiCell(0, 4.6, d.tr(text), "", "L", false)
	d.p.Ln(1.5)
}

func (d *Doc) Bullets(items []string) {
	d.p.SetFont("Helvetica", "", 10.5)
	d.color(ink)
	for _, it := range items {
		if strings.TrimSpace(it) == "" {
			continue
		}
		d.room(12)
		y := d.p.GetY()
		d.p.SetFillColor(accent[0], accent[1], accent[2])
		d.p.Rect(20, y+2.2, 1.4, 1.4, "F")
		d.p.SetX(25)
		d.p.MultiCell(167, 5.6, d.tr(it), "", "L", false)
		d.p.Ln(0.8)
	}
	d.p.Ln(1)
}

// Finding: hallazgo numerado: titular en negrita y el análisis debajo.
func (d *Doc) Finding(n int, headline, body string) {
	d.room(26)
	y := d.p.GetY()
	d.p.SetFont("Helvetica", "B", 16)
	d.color(accent)
	d.p.SetXY(18, y)
	d.p.CellFormat(10, 8, fmt.Sprint(n), "", 0, "L", false, 0, "")
	d.p.SetXY(28, y+0.5)
	d.p.SetFont("Helvetica", "B", 11)
	d.color(ink)
	d.p.MultiCell(164, 6, d.tr(headline), "", "L", false)
	d.p.SetX(28)
	d.p.SetFont("Helvetica", "", 10)
	d.color(muted)
	d.p.MultiCell(164, 5.2, d.tr(body), "", "L", false)
	d.p.Ln(3.5)
}

// Note: aviso con una barra lateral, sin relleno de color.
func (d *Doc) Note(text string) {
	d.room(16)
	y := d.p.GetY()
	d.p.SetFont("Helvetica", "", 9.5)
	d.color(ink)
	d.p.SetX(24)
	d.p.MultiCell(168, 5, d.tr(text), "", "L", false)
	h := d.p.GetY() - y
	d.p.SetFillColor(Alert[0], Alert[1], Alert[2])
	d.p.Rect(18, y, 1.2, h, "F")
	d.p.Ln(3)
}

// Stat: una cifra grande con su etiqueta y la comparación.
type Stat struct{ Value, Label, Delta string }

// Stats: fila de cifras separadas por líneas finas, sin tarjetas.
func (d *Doc) Stats(stats []Stat) {
	const perRow = 3
	w := 174.0 / perRow
	for i := 0; i < len(stats); i += perRow {
		d.room(30)
		y := d.p.GetY()
		d.p.SetDrawColor(rule[0], rule[1], rule[2])
		d.p.Line(18, y, 192, y)
		for j := 0; j < perRow && i+j < len(stats); j++ {
			s, x := stats[i+j], 18+float64(j)*w
			if j > 0 {
				d.p.Line(x, y+3, x, y+25)
			}
			d.p.SetXY(x+(map[bool]float64{true: 4, false: 0}[j > 0]), y+3)
			d.p.SetFont("Helvetica", "B", 22)
			d.color(ink)
			d.p.CellFormat(w-4, 10, d.tr(s.Value), "", 1, "L", false, 0, "")
			d.p.SetX(x + (map[bool]float64{true: 4, false: 0}[j > 0]))
			d.p.SetFont("Helvetica", "", 9)
			d.color(muted)
			d.p.CellFormat(w-4, 5, d.tr(s.Label), "", 1, "L", false, 0, "")
			d.p.SetX(x + (map[bool]float64{true: 4, false: 0}[j > 0]))
			d.p.SetFont("Helvetica", "", 8.5)
			d.p.CellFormat(w-4, 5, d.tr(s.Delta), "", 0, "L", false, 0, "")
		}
		d.p.SetY(y + 28)
	}
	d.p.Line(18, d.p.GetY(), 192, d.p.GetY())
	d.p.Ln(5)
}

// Table: la primera columna a la izquierda, las demás a la derecha; widths suman 174.
func (d *Doc) Table(head []string, widths []float64, rows [][]string) {
	line := func(cells []string, bold bool) {
		d.room(8)
		style := ""
		if bold {
			style = "B"
		}
		d.p.SetFont("Helvetica", style, 9)
		for i, c := range cells {
			al := "R"
			if i == 0 {
				al = "L"
			}
			d.p.CellFormat(widths[i], 7, d.tr(c), "B", 0, al, false, 0, "")
		}
		d.p.Ln(-1)
	}
	d.p.SetDrawColor(rule[0], rule[1], rule[2])
	d.color(muted)
	line(head, true)
	d.color(ink)
	for _, r := range rows {
		line(r, false)
	}
	d.p.Ln(3)
}

// StackedBars: barras apiladas por categoría (meses), con leyenda y el total encima.
// values[serie][categoría].
func (d *Doc) StackedBars(title string, cats, series []string, values [][]int) {
	const h, w = 52.0, 174.0
	d.room(h + 24)
	d.Sub(title)
	x0, y0 := 18.0, d.p.GetY()+2
	maxTotal := 1
	totals := make([]int, len(cats))
	for c := range cats {
		for s := range series {
			totals[c] += values[s][c]
		}
		maxTotal = max(maxTotal, totals[c])
	}
	slot := w / float64(len(cats))
	bw := min(slot*0.6, 22)
	for c, label := range cats {
		x := x0 + slot*float64(c) + (slot-bw)/2
		base := y0 + h
		for s := range series {
			bh := h * float64(values[s][c]) / float64(maxTotal)
			col := Series[s%len(Series)]
			d.p.SetFillColor(col[0], col[1], col[2])
			if bh > 0 {
				d.p.Rect(x, base-bh, bw, bh, "F")
			}
			base -= bh
		}
		d.p.SetFont("Helvetica", "B", 8.5)
		d.color(ink)
		d.p.SetXY(x-4, base-5)
		d.p.CellFormat(bw+8, 4, fmt.Sprint(totals[c]), "", 0, "C", false, 0, "")
		d.p.SetFont("Helvetica", "", 8)
		d.color(muted)
		d.p.SetXY(x-4, y0+h+1.5)
		d.p.CellFormat(bw+8, 4, d.tr(label), "", 0, "C", false, 0, "")
	}
	d.p.SetDrawColor(rule[0], rule[1], rule[2])
	d.p.Line(x0, y0+h, x0+w, y0+h)
	d.legend(y0+h+8, series)
	d.p.SetY(y0 + h + 15)
}

func (d *Doc) legend(y float64, names []string) {
	x := 18.0
	d.p.SetFont("Helvetica", "", 8.5)
	for i, n := range names {
		col := Series[i%len(Series)]
		d.p.SetFillColor(col[0], col[1], col[2])
		d.p.Rect(x, y+1, 3, 3, "F")
		d.color(muted)
		d.p.SetXY(x+4.5, y)
		wd := d.p.GetStringWidth(d.tr(n)) + 4
		d.p.CellFormat(wd, 5, d.tr(n), "", 0, "L", false, 0, "")
		x += wd + 12
	}
}

// Bar: una barra horizontal por fila (tema, valor); el valor se escribe al final.
type Bar struct {
	Label string
	Value float64
	Text  string
	Alert bool
}

func (d *Doc) HBars(title string, bars []Bar) {
	if len(bars) == 0 {
		return
	}
	d.room(float64(len(bars))*8 + 16)
	d.Sub(title)
	maxV := 0.0
	for _, b := range bars {
		maxV = max(maxV, b.Value)
	}
	if maxV == 0 {
		maxV = 1
	}
	const labelW, barW = 58.0, 80.0
	for _, b := range bars {
		y := d.p.GetY()
		d.p.SetFont("Helvetica", "", 9.5)
		d.color(ink)
		d.p.SetXY(18, y)
		d.p.CellFormat(labelW, 7, d.tr(b.Label), "", 0, "L", false, 0, "")
		col := Series[0]
		if b.Alert {
			col = Alert
		}
		d.p.SetFillColor(col[0], col[1], col[2])
		d.p.Rect(18+labelW, y+1.6, max(barW*b.Value/maxV, 0.6), 3.8, "F")
		d.p.SetXY(18+labelW+barW+2, y)
		d.color(muted)
		d.p.CellFormat(0, 7, d.tr(b.Text), "", 1, "L", false, 0, "")
	}
	d.p.Ln(3)
}

// Line: serie de porcentajes (0-100) por categoría, con valores sobre cada punto.
// Los puntos con valor negativo (sin datos) se saltan.
func (d *Doc) Line(title string, cats []string, vals []int) {
	const h, w = 42.0, 174.0
	d.room(h + 22)
	d.Sub(title)
	x0, y0 := 18.0, d.p.GetY()+6
	d.p.SetDrawColor(rule[0], rule[1], rule[2])
	for _, g := range []int{0, 50, 100} {
		y := y0 + h - h*float64(g)/100
		d.p.Line(x0+8, y, x0+w, y)
		d.p.SetFont("Helvetica", "", 7.5)
		d.color(muted)
		d.p.SetXY(x0-2, y-2)
		d.p.CellFormat(9, 4, fmt.Sprintf("%d%%", g), "", 0, "R", false, 0, "")
	}
	slot := (w - 8) / float64(len(cats))
	px, py := -1.0, -1.0
	for i, v := range vals {
		x := x0 + 8 + slot*float64(i) + slot/2
		d.p.SetFont("Helvetica", "", 8)
		d.color(muted)
		d.p.SetXY(x-9, y0+h+1.5)
		d.p.CellFormat(18, 4, d.tr(cats[i]), "", 0, "C", false, 0, "")
		if v < 0 {
			px = -1
			continue
		}
		y := y0 + h - h*float64(v)/100
		if px >= 0 {
			d.p.SetDrawColor(accent[0], accent[1], accent[2])
			d.p.SetLineWidth(0.6)
			d.p.Line(px, py, x, y)
			d.p.SetLineWidth(0.2)
		}
		d.p.SetFillColor(accent[0], accent[1], accent[2])
		d.p.Circle(x, y, 1.2, "F")
		d.p.SetFont("Helvetica", "B", 8)
		d.color(ink)
		d.p.SetXY(x-8, y-6)
		d.p.CellFormat(16, 4, fmt.Sprintf("%d%%", v), "", 0, "C", false, 0, "")
		px, py = x, y
	}
	d.p.SetY(y0 + h + 9)
}

// Caption: explica un gráfico: cómo se lee (how) y qué muestra en este período (reading).
func (d *Doc) Caption(how, reading string) {
	d.room(20)
	d.p.SetFont("Helvetica", "B", 9)
	d.color(muted)
	d.p.CellFormat(0, 5, d.tr("Cómo leerlo"), "", 1, "L", false, 0, "")
	d.p.SetFont("Helvetica", "", 9)
	d.p.MultiCell(0, 4.6, d.tr(how), "", "L", false)
	if reading != "" {
		d.p.Ln(1)
		d.p.SetFont("Helvetica", "B", 9)
		d.color(ink)
		d.p.CellFormat(0, 5, d.tr("Qué muestra en este período"), "", 1, "L", false, 0, "")
		d.p.SetFont("Helvetica", "", 9)
		d.p.MultiCell(0, 4.6, d.tr(reading), "", "L", false)
	}
	d.p.Ln(5)
}
