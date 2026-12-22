package handler

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/athomo001/Bitacora-OPS/backend-go/internal/audit"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/branding"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/middleware"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/pdfdoc"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/problemdetails"
	"github.com/athomo001/Bitacora-OPS/backend-go/internal/repository/db"
)

// Informe gerencial (spec 08 §7): PDF de un área o departamento para un
// período (mes, semestre o año) sobre los resúmenes mensuales de Mi equipo,
// contra el período anterior de la misma duración.

var reportPeriodMonths = map[string]int{"month": 1, "semester": 6, "year": 12}

type reportTotals struct {
	Tasks, OnTime, DoneLate, OpenLate, Tickets, TicketsSLA, Entries int
	// Quality: promedio de los meses evaluados; -1 = sin evaluar.
	Quality int
}

type reportPerson struct {
	Name, Level string
	reportTotals
}

type reportData struct {
	Totals reportTotals
	Months []monthlyDataDTO
	People []reportPerson
}

func (t reportTotals) onTimePct() int {
	if den := t.OnTime + t.DoneLate + t.OpenLate; den > 0 {
		return t.OnTime * 100 / den
	}
	return -1
}

func (t reportTotals) slaPct() int {
	if t.Tickets > 0 {
		return t.TicketsSLA * 100 / t.Tickets
	}
	return -1
}

func addPerson(t *reportTotals, p monthlyPersonDTO, qSum, qN *int) {
	t.Tasks += p.Tasks
	t.OnTime += p.OnTime
	t.DoneLate += p.DoneLate
	t.OpenLate += p.OpenLate
	t.Tickets += p.Tickets
	t.TicketsSLA += p.TicketsSLA
	t.Entries += p.Entries
	if p.Quality >= 0 {
		*qSum += p.Quality
		*qN++
	}
}

func avgQuality(sum, n int) int {
	if n == 0 {
		return -1
	}
	return (sum*2 + n) / (2 * n)
}

// aggregateReport suma los meses del período: total del período y por persona.
func aggregateReport(months []monthlyDataDTO) reportData {
	out := reportData{Months: months}
	var qSum, qN int
	people := map[uuid.UUID]*reportPerson{}
	sums := map[uuid.UUID][2]int{}
	var order []uuid.UUID
	for _, m := range months {
		addPerson(&out.Totals, m.Total, &qSum, &qN)
		for _, p := range m.People {
			rp, ok := people[p.ID]
			if !ok {
				rp = &reportPerson{Name: p.Name, Level: p.Level}
				people[p.ID] = rp
				order = append(order, p.ID)
			}
			s := sums[p.ID]
			addPerson(&rp.reportTotals, p, &s[0], &s[1])
			sums[p.ID] = s
		}
	}
	out.Totals.Quality = avgQuality(qSum, qN)
	for _, id := range order {
		p := people[id]
		p.Quality = avgQuality(sums[id][0], sums[id][1])
		out.People = append(out.People, *p)
	}
	return out
}

func pct(v int) string {
	if v < 0 {
		return "-"
	}
	return fmt.Sprintf("%d%%", v)
}

// delta: la diferencia contra el período anterior, en lenguaje corto.
func delta(cur, prev int, unit string) string {
	switch {
	case cur < 0 || prev < 0:
		return "sin período anterior"
	case cur == prev:
		return "igual que el anterior"
	}
	return fmt.Sprintf("%+d%s vs. anterior", cur-prev, unit)
}

func deltaCount(cur, prev int) string {
	if prev == 0 {
		return "sin período anterior"
	}
	return fmt.Sprintf("%+d%% vs. anterior", (cur-prev)*100/prev)
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

type mgmtReportRequest struct {
	Area       string `json:"area"`
	Department string `json:"department"`
	Period     string `json:"period"` // month | semester | year
	To         string `json:"to"`     // último mes incluido, YYYY-MM
	// Lo que escribe quien lo genera.
	Achievements []string `json:"achievements"`
	Risks        []string `json:"risks"`
	NextSteps    []string `json:"nextSteps"`
	// Secciones que se quitan: "people", "months".
	Skip []string `json:"skip"`
}

// Report: POST /api/team/report → application/pdf.
func (h *TeamHandler) Report(w http.ResponseWriter, r *http.Request) {
	var req mgmtReportRequest
	if err := decodeJSON(w, r, &req); err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "JSON inválido")
		return
	}
	n, ok := reportPeriodMonths[req.Period]
	if !ok {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "period: month, semester o year")
		return
	}
	for _, l := range [][]string{req.Achievements, req.Risks, req.NextSteps} {
		if len(l) > 10 {
			problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "hasta 10 puntos por sección")
			return
		}
		for _, s := range l {
			if len(s) > 400 {
				problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", "cada punto admite hasta 400 caracteres")
				return
			}
		}
	}
	scope, ok := h.monthlyScopeOf(w, r, req.Area, req.Department)
	if !ok {
		return
	}
	last, err := h.parseMonth(req.To)
	if err != nil {
		problemdetails.Write(w, r, http.StatusBadRequest, "invalid-payload", err.Error())
		return
	}
	ctx := r.Context()
	load := func(from time.Time) ([]monthlyDataDTO, error) {
		var out []monthlyDataDTO
		for i := 0; i < n; i++ {
			d, _, err := h.monthlyOf(ctx, scope, from.AddDate(0, i, 0))
			if err != nil {
				return nil, err
			}
			out = append(out, d)
		}
		return out, nil
	}
	first := last.AddDate(0, -(n - 1), 0)
	curMonths, err := load(first)
	var prevMonths []monthlyDataDTO
	if err == nil {
		prevMonths, err = load(first.AddDate(0, -n, 0))
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo calcular el informe")
		return
	}
	cur, prev := aggregateReport(curMonths), aggregateReport(prevMonths)

	// Entradas y chequeos de la gente del área en el período y en el anterior.
	loc := teamLocation()
	ids := map[uuid.UUID]bool{}
	for _, ms := range [][]monthlyDataDTO{curMonths, prevMonths} {
		for _, m := range ms {
			for _, p := range m.People {
				ids[p.ID] = true
			}
		}
	}
	start := func(m time.Time) time.Time { return time.Date(m.Year(), m.Month(), 1, 0, 0, 0, 0, loc) }
	// Con una sola área operativa, quienes registraron sin pertenecer a ningún área (admins que
	// operaron, personas que ya salieron) también son de ese equipo.
	if scope.bitacora && h.soleOperativeArea(ctx) {
		for _, win := range [][2]time.Time{{start(first), start(last).AddDate(0, 1, 0)}, {start(first.AddDate(0, -n, 0)), start(first)}} {
			rows, err := h.Queries.ReportUnassignedAuthors(ctx, db.ReportUnassignedAuthorsParams{FromAt: pgTime(win[0]), ToAt: pgTime(win[1])})
			if err != nil {
				problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo calcular el informe")
				return
			}
			for _, u := range rows {
				ids[u.ID] = true
				if win[0].Equal(start(first)) {
					cur.People = append(cur.People, reportPerson{Name: u.Name, Level: "Sin área", reportTotals: reportTotals{Entries: int(u.Entries), Quality: -1}})
					cur.Totals.Entries += int(u.Entries)
				}
			}
		}
	}
	userIDs := make([]uuid.UUID, 0, len(ids))
	for id := range ids {
		userIDs = append(userIDs, id)
	}
	curX, err := h.reportExtras(ctx, userIDs, start(first), start(last).AddDate(0, 1, 0), loc, scope.bitacora)
	var prvX reportExtras
	if err == nil {
		prvX, err = h.reportExtras(ctx, userIDs, start(first.AddDate(0, -n, 0)), start(first), loc, scope.bitacora)
	}
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo calcular el informe")
		return
	}
	months := make([]string, 0, n)
	for _, m := range curMonths {
		months = append(months, m.Month)
	}
	in := insightInput{Months: months, Cur: cur, Prev: prev, CurX: curX, PrvX: prvX, Bitacora: scope.bitacora}
	findings, attention := buildFindings(in)

	name := curMonths[0].AreaName
	org := branding.Title(ctx, h.Queries)
	kind := map[string]string{"month": "mensual", "semester": "semestral", "year": "anual"}[req.Period]
	periodLabel := monthLabel(months[0]) + " a " + monthLabel(months[n-1])
	if n == 1 {
		periodLabel = monthLabel(months[0])
	}
	author := ""
	if u, ok := middleware.UserFromContext(ctx); ok {
		author = u.Username
	}
	d := pdfdoc.New("Informe de gestión - "+name, org+" · Informe de gestión · "+periodLabel)
	if b := branding.Load(ctx, h.Queries, true); len(b.Logo) > 0 {
		d.WithLogo(b.Logo, b.LogoType)
	}
	d.Cover(org, "Informe de gestión", name, []string{
		"Tipo|Informe " + kind,
		"Período|" + periodLabel,
		"Emitido|" + h.now().Format("02/01/2006"),
		"Elaborado por|" + author,
	}, "Documento confidencial de uso interno. Contiene información de desempeño del equipo.")

	// --- Resumen ejecutivo
	d.Section("Resumen ejecutivo")
	if rt, err := h.Queries.GetRetention(ctx); err == nil && rt.EntriesRetentionYears.Valid && scope.bitacora {
		if limit := h.now().AddDate(-int(rt.EntriesRetentionYears.Int16), 0, 0); first.Before(limit) {
			d.Note(fmt.Sprintf("Las entradas se guardan %d años: parte de este período puede estar incompleta en la Bitácora.", rt.EntriesRetentionYears.Int16))
		}
	}
	if !last.Before(time.Date(h.now().Year(), h.now().Month(), 1, 0, 0, 0, 0, time.UTC)) {
		d.Note("El último mes del período todavía no termina: sus cifras son parciales.")
	}
	d.Text(executiveSummary(in, len(findings), len(attention)))
	t, p := cur.Totals, prev.Totals
	var stats []pdfdoc.Stat
	if t.Tasks > 0 {
		stats = append(stats,
			pdfdoc.Stat{Value: pct(t.onTimePct()), Label: "Tareas a tiempo", Delta: delta(t.onTimePct(), p.onTimePct(), " pts")},
			pdfdoc.Stat{Value: fmt.Sprint(t.Tasks), Label: "Tareas del período", Delta: deltaCount(t.Tasks, p.Tasks)})
	}
	if t.Tickets > 0 {
		stats = append(stats, pdfdoc.Stat{Value: pct(t.slaPct()), Label: "Tickets dentro del SLA", Delta: delta(t.slaPct(), p.slaPct(), " pts")})
	}
	if scope.bitacora {
		q := "-"
		if t.Quality >= 0 {
			q = fmt.Sprintf("%d/100", t.Quality)
		}
		stats = append(stats,
			pdfdoc.Stat{Value: fmt.Sprint(curX.entries()), Label: "Entradas en la Bitácora", Delta: deltaCount(curX.entries(), prvX.entries())},
			pdfdoc.Stat{Value: q, Label: "Calidad de registro", Delta: delta(t.Quality, p.Quality, " pts")},
		)
	}
	if ct, cr := curX.checks(); ct > 0 {
		pt, pr := prvX.checks()
		stats = append(stats, pdfdoc.Stat{Value: pct(pctOf(cr, ct)), Label: "Chequeos con servicios en rojo", Delta: delta(pctOf(cr, ct), pctOf(pr, pt), " pts")})
	}
	d.Stats(stats)
	if len(attention) > 0 {
		d.Sub("Lo que requiere atención")
		d.Bullets(attention)
	}

	skip := func(s string) bool { return slices.Contains(req.Skip, s) }

	// --- Actividad
	if scope.bitacora && curX.entries() > 0 {
		d.Section("Actividad registrada")
		if n > 1 {
			labels := make([]string, len(months))
			vals := [][]int{make([]int, len(months)), make([]int, len(months)), make([]int, len(months))}
			for i, m := range months {
				labels[i] = monthLabel(m)
				for s, typ := range []string{"operativa", "ofensa", "incidente"} {
					vals[s][i] = curX.Mix[m][typ]
				}
			}
			d.StackedBars("Entradas por mes", labels, []string{"Operativas", "Ofensas", "Incidentes"}, vals)
			totals := make([]int, len(months))
			for i := range months {
				totals[i] = vals[0][i] + vals[1][i] + vals[2][i]
			}
			d.Caption("Cada barra es un mes y su altura es el total de entradas registradas en la Bitácora; el número de arriba es ese total. Los colores separan el tipo: operativas (rutina y trabajo diario), ofensas (alertas del SIEM que se revisan) e incidentes (eventos que se escalan).", readEntries(labels, totals))
		}
		if len(curX.Tags) > 0 {
			bars := make([]pdfdoc.Bar, 0, len(curX.Tags))
			for _, tg := range curX.Tags {
				bars = append(bars, pdfdoc.Bar{Label: tg.Name, Value: float64(tg.N), Text: fmt.Sprint(tg.N)})
			}
			d.HBars("Temas más frecuentes", bars)
			d.Caption("Cada barra cuenta cuántas entradas llevan esa etiqueta (cliente, sistema o tipo de caso). Una entrada puede llevar varias, y no se cuentan las etiquetas de rutina de turno ni las numéricas. Sirve para ver dónde se va el tiempo del equipo.", readTags(curX.Tags))
		}
	}

	// --- Cumplimiento
	if t.Tasks+t.Tickets > 0 {
		d.Section("Cumplimiento y servicio")
	}
	if t.Tasks+t.Tickets == 0 {
		// sin tareas ni tickets en el período no hay nada que mostrar
	} else if n > 1 {
		labels := make([]string, len(months))
		vals := make([]int, len(months))
		for i, m := range curMonths {
			labels[i], vals[i] = monthLabel(m.Month), m.Total.onTimePct()
		}
		d.Line("Tareas cumplidas a tiempo, por mes", labels, vals)
		d.Caption("Cada punto es el porcentaje de tareas del mes que se hicieron dentro de su plazo (las atrasadas que siguen abiertas cuentan como no cumplidas). Más alto es mejor; las líneas de fondo marcan 0%, 50% y 100%.", readOnTime(labels, vals))
		if !skip("months") {
			var rows [][]string
			for _, m := range curMonths {
				rows = append(rows, []string{monthLabel(m.Month), fmt.Sprint(m.Total.Tasks), pct(m.Total.onTimePct()), fmt.Sprint(m.Total.Tickets), pct(m.Total.slaPct())})
			}
			d.Table([]string{"Mes", "Tareas", "A tiempo", "Tickets", "SLA"}, []float64{54, 30, 30, 30, 30}, rows)
		}
	} else {
		d.Text(fmt.Sprintf("Se cumplieron a tiempo %s de %d tareas; %s de los tickets se resolvió dentro del SLA.", pct(t.onTimePct()), t.Tasks, pct(t.slaPct())))
	}

	// --- Operación: chequeos y carga
	if ct, _ := curX.checks(); ct > 0 {
		d.Section("Salud operativa")
		if n > 1 {
			labels := make([]string, len(months))
			vals := make([]int, len(months))
			for i, m := range months {
				labels[i] = monthLabel(m)
				c := curX.Checks[m]
				vals[i] = pctOf(c[1], c[0])
			}
			d.Line("Chequeos de turno con algún servicio en rojo, por mes", labels, vals)
			d.Caption("Cada punto es el porcentaje de chequeos de inicio o cierre de turno del mes en los que al menos un servicio quedó en rojo. Aquí más bajo es mejor: un valor alto significa que los turnos reciben o entregan servicios con problemas.", readChecks(labels, vals))
		}
		if len(curX.RedServices) > 0 {
			bars := make([]pdfdoc.Bar, 0, len(curX.RedServices))
			for _, s := range curX.RedServices {
				bars = append(bars, pdfdoc.Bar{Label: s.Name, Value: float64(s.N), Text: fmt.Sprintf("%d veces en rojo", s.N), Alert: true})
			}
			d.HBars("Servicios que más veces estuvieron en rojo", bars)
			d.Caption("Cada barra cuenta las veces que ese servicio fue marcado en rojo dentro de los chequeos de turno del período. Son los cinco con más casos; los que se repiten son candidatos a una corrección de fondo.", readRedServices(curX.RedServices))
		}
		var byDay [7]int
		for dIdx := range curX.Load {
			for _, v := range curX.Load[dIdx] {
				byDay[dIdx] += v
			}
		}
		if tot := sumInts(byDay[:]); tot >= 30 {
			bars := make([]pdfdoc.Bar, 0, 7)
			for i, v := range byDay {
				bars = append(bars, pdfdoc.Bar{Label: strings.ToUpper(weekdays[i][:1]) + weekdays[i][1:], Value: float64(v), Text: fmt.Sprintf("%d%%", pctOf(v, tot))})
			}
			d.HBars("Entradas por día de la semana", bars)
			d.Caption("Cada barra es el porcentaje de las entradas del período registradas ese día de la semana. Muestra cuándo trabaja realmente el equipo y si hay carga en fines de semana.", readDays(byDay))
		}
	}

	// --- Equipo
	if !skip("people") && len(cur.People) > 0 {
		d.Section("Equipo")
		var rows [][]string
		for _, pp := range cur.People {
			q := "-"
			if pp.Quality >= 0 {
				q = fmt.Sprint(pp.Quality)
			}
			rows = append(rows, []string{pp.Name, pp.Level, fmt.Sprint(pp.Tasks), pct(pp.onTimePct()), fmt.Sprint(pp.Entries), q})
		}
		d.Table([]string{"Persona", "Nivel", "Tareas", "A tiempo", "Entradas", "Calidad"}, []float64{62, 22, 22, 22, 24, 22}, rows)
		d.Muted("Calidad: puntaje de 0 a 100 que evalúa cómo se registraron las entradas (no mide el trabajo en terreno).")
	}

	// --- Hallazgos
	if len(findings) > 0 {
		d.Section("Hallazgos")
		for i, f := range findings {
			d.Finding(i+1, f.Headline, f.Body)
		}
	}
	if len(req.Achievements)+len(req.Risks)+len(req.NextSteps) > 0 {
		d.Section("Logros, riesgos y próximos pasos")
		for _, sec := range []struct {
			title string
			items []string
		}{{"Logros", req.Achievements}, {"Riesgos", req.Risks}, {"Próximos pasos", req.NextSteps}} {
			if len(sec.items) > 0 {
				d.Sub(sec.title)
				d.Bullets(sec.items)
			}
		}
	}

	// --- Anexo
	d.Section("Anexo: cómo se calcula")
	d.Bullets([]string{
		"Período anterior: el tramo inmediatamente anterior de igual duración (por ejemplo, el semestre previo).",
		"Tareas a tiempo: hechas dentro de su plazo sobre las hechas más las atrasadas que siguen abiertas.",
		"SLA: tickets resueltos dentro del tiempo comprometido sobre los resueltos en el período.",
		"Chequeos con servicios en rojo: chequeos de inicio o cierre de turno en que al menos un servicio quedó en rojo.",
		"Temas: etiquetas de las entradas, sin las de rutina de turno ni las numéricas; se muestran los ocho más frecuentes.",
		"Hallazgos y puntos de atención: reglas fijas sobre las cifras del período, sin interpretación automática de los textos.",
		"Los meses cerrados salen de los resúmenes mensuales de Mi equipo, que quedan congelados.",
	})
	out, err := d.Finish()
	if err != nil {
		problemdetails.Write(w, r, http.StatusInternalServerError, "internal-error", "no se pudo armar el PDF")
		return
	}
	h.AuditLog.Log(ctx, "team.report.generate", audit.LevelInfo, audit.Success(), map[string]any{"scope": name, "period": req.Period, "to": req.To})
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="informe-gestion-`+req.Period+`-`+last.Format("2006-01")+`.pdf"`)
	_, _ = w.Write(out)
}

// soleOperativeArea: hay una única área activa de perfil operativo.
func (h *TeamHandler) soleOperativeArea(ctx context.Context) bool {
	operativo, err := h.qualityAreas(ctx)
	active, err2 := h.Queries.ListActiveAreas(ctx)
	if err != nil || err2 != nil {
		return false
	}
	n := 0
	for _, a := range active {
		if operativo[a.Code] {
			n++
		}
	}
	return n == 1
}

func sumInts(v []int) int {
	n := 0
	for _, x := range v {
		n += x
	}
	return n
}

// reportExtras lee de la base las entradas y los chequeos de esa gente en [from, to).
func (h *TeamHandler) reportExtras(ctx context.Context, ids []uuid.UUID, from, to time.Time, loc *time.Location, bitacora bool) (reportExtras, error) {
	out := reportExtras{Mix: map[string]map[string]int{}, Checks: map[string][2]int{}}
	f, t := pgTime(from), pgTime(to)
	if bitacora {
		mix, err := h.Queries.ReportEntryMix(ctx, db.ReportEntryMixParams{Tz: loc.String(), UserIds: ids, FromAt: f, ToAt: t})
		if err != nil {
			return out, err
		}
		for _, r := range mix {
			if out.Mix[r.Month] == nil {
				out.Mix[r.Month] = map[string]int{}
			}
			out.Mix[r.Month][r.EntryType] += int(r.N)
		}
		tags, err := h.Queries.ReportEntryTopTags(ctx, db.ReportEntryTopTagsParams{UserIds: ids, FromAt: f, ToAt: t})
		if err != nil {
			return out, err
		}
		for _, r := range tags {
			out.Tags = append(out.Tags, countOf{r.Tag, int(r.N)})
		}
		load, err := h.Queries.ReportEntryLoad(ctx, db.ReportEntryLoadParams{Tz: loc.String(), UserIds: ids, FromAt: f, ToAt: t})
		if err != nil {
			return out, err
		}
		for _, r := range load {
			if r.Dow >= 1 && r.Dow <= 7 && r.Hr >= 0 && r.Hr < 24 {
				out.Load[r.Dow-1][r.Hr] += int(r.N)
			}
		}
	}
	checks, err := h.Queries.ReportCheckHealth(ctx, db.ReportCheckHealthParams{Tz: loc.String(), UserIds: ids, FromAt: f, ToAt: t})
	if err != nil {
		return out, err
	}
	for _, r := range checks {
		out.Checks[r.Month] = [2]int{int(r.Checks), int(r.WithRed)}
	}
	red, err := h.Queries.ReportRedServices(ctx, db.ReportRedServicesParams{UserIds: ids, FromAt: f, ToAt: t})
	if err != nil {
		return out, err
	}
	for _, r := range red {
		out.RedServices = append(out.RedServices, countOf{r.Service, int(r.N)})
	}
	return out, nil
}
