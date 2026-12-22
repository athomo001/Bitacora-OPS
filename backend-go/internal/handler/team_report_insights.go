package handler

import (
	"fmt"
	"sort"
	"strings"
)

// Análisis del informe gerencial: reglas fijas sobre los números del período
// (sin IA), para que cada afirmación del PDF salga de un dato y se pueda revisar.

type countOf struct {
	Name string
	N    int
}

// reportExtras: lo que no está en los resúmenes mensuales de Mi equipo.
type reportExtras struct {
	// Mix[mes][tipo] = entradas; el tipo es entry_type.
	Mix map[string]map[string]int
	// Checks[mes] = {chequeos de turno, con algún servicio en rojo}.
	Checks      map[string][2]int
	Tags        []countOf
	RedServices []countOf
	// Load[díaISO-1][hora].
	Load [7][24]int
}

func (e reportExtras) entries() int {
	n := 0
	for _, m := range e.Mix {
		for _, v := range m {
			n += v
		}
	}
	return n
}

func (e reportExtras) ofType(t string) int {
	n := 0
	for _, m := range e.Mix {
		n += m[t]
	}
	return n
}

func (e reportExtras) checks() (total, red int) {
	for _, c := range e.Checks {
		total += c[0]
		red += c[1]
	}
	return
}

func pctOf(a, b int) int {
	if b <= 0 {
		return -1
	}
	return (a*200 + b) / (2 * b)
}

var weekdays = [7]string{"lunes", "martes", "miércoles", "jueves", "viernes", "sábado", "domingo"}
var monthNames = [12]string{"ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"}

// monthLabel: "2026-07" → "jul 26".
func monthLabel(ym string) string {
	var y, m int
	if _, err := fmt.Sscanf(ym, "%d-%d", &y, &m); err != nil || m < 1 || m > 12 {
		return ym
	}
	return fmt.Sprintf("%s %02d", monthNames[m-1], y%100)
}

type finding struct{ Headline, Body string }

type insightInput struct {
	Months     []string // YYYY-MM del período, en orden
	Cur, Prev  reportData
	CurX, PrvX reportExtras
	Bitacora   bool
}

func changeText(cur, prev int) string {
	switch {
	case prev <= 0:
		return "no hay un período anterior con que comparar"
	case cur == prev:
		return "igual que el período anterior"
	}
	p := (cur - prev) * 100 / prev
	if p > 0 {
		return fmt.Sprintf("un %d%% más que el período anterior (%d)", p, prev)
	}
	return fmt.Sprintf("un %d%% menos que el período anterior (%d)", -p, prev)
}

// buildFindings arma los hallazgos (qué pasó) y los puntos de atención (qué mirar).
func buildFindings(in insightInput) (findings []finding, attention []string) {
	x, px := in.CurX, in.PrvX
	total := x.entries()
	if in.Bitacora && total > 0 {
		// 1. Actividad y su ritmo.
		best, worst := "", ""
		per := map[string]int{}
		for _, m := range in.Months {
			for _, v := range x.Mix[m] {
				per[m] += v
			}
		}
		for _, m := range in.Months {
			if best == "" || per[m] > per[best] {
				best = m
			}
			if worst == "" || per[m] < per[worst] {
				worst = m
			}
		}
		body := fmt.Sprintf("Se registraron %d entradas en el período, %s.", total, changeText(total, px.entries()))
		if len(in.Months) > 1 {
			body += fmt.Sprintf(" El mes de más actividad fue %s (%d) y el de menos, %s (%d); el promedio es de %d por mes.", monthLabel(best), per[best], monthLabel(worst), per[worst], total/len(in.Months))
		}
		findings = append(findings, finding{"La Bitácora registró " + fmt.Sprint(total) + " entradas", body})
		if pe := px.entries(); pe >= 20 && total*100 < pe*75 {
			attention = append(attention, fmt.Sprintf("La actividad en la Bitácora cayó un %d%% frente al período anterior. Conviene confirmar que el registro sigue completo y que no hay turnos sin documentar.", (pe-total)*100/pe))
		}

		// 2. Composición.
		of, op, inc := x.ofType("ofensa"), x.ofType("operativa"), x.ofType("incidente")
		body = fmt.Sprintf("%d%% de las entradas son operativas (%d), %d%% corresponden a ofensas (%d) y %d son incidentes.", pctOf(op, total), op, pctOf(of, total), of, inc)
		if pt := px.entries(); pt > 0 {
			d := pctOf(of, total) - pctOf(px.ofType("ofensa"), pt)
			if d != 0 {
				body += fmt.Sprintf(" El peso de las ofensas %s %d puntos respecto del período anterior.", map[bool]string{true: "subió", false: "bajó"}[d > 0], abs(d))
			}
		}
		findings = append(findings, finding{"Composición de la actividad registrada", body})

		// 3. Concentración por tema.
		if len(x.Tags) > 0 {
			sum := 0
			for _, t := range x.Tags {
				sum += t.N
			}
			top := x.Tags
			if len(top) > 3 {
				top = top[:3]
			}
			names := make([]string, 0, 3)
			topSum := 0
			for _, t := range top {
				names = append(names, fmt.Sprintf("%s (%d)", t.Name, t.N))
				topSum += t.N
			}
			findings = append(findings, finding{
				fmt.Sprintf("«%s» es el tema que más se repite", x.Tags[0].Name),
				fmt.Sprintf("Los tres temas más frecuentes son %s y reúnen el %d%% de las menciones de los ocho principales. Si un tema domina, es candidato a automatizarse o a revisarse en su origen.", strings.Join(names, ", "), pctOf(topSum, sum)),
			})
		}
	}

	// 4. Salud de los chequeos de turno.
	if ct, cr := x.checks(); ct > 0 {
		rate := pctOf(cr, ct)
		body := fmt.Sprintf("%d de %d chequeos de turno (%d%%) encontraron al menos un servicio en rojo.", cr, ct, rate)
		pt, pr := px.checks()
		if pt > 0 {
			d := rate - pctOf(pr, pt)
			if d == 0 {
				body += " Es lo mismo que en el período anterior."
			} else {
				body += fmt.Sprintf(" Eso es %d puntos %s que en el período anterior (%d%%).", abs(d), map[bool]string{true: "más", false: "menos"}[d > 0], pctOf(pr, pt))
			}
			if d >= 5 {
				attention = append(attention, fmt.Sprintf("Los chequeos con servicios en rojo subieron %d puntos. Revisar si hay una falla de fondo que se repite.", d))
			}
		}
		if len(x.RedServices) > 0 {
			r := x.RedServices[0]
			body += fmt.Sprintf(" El servicio que más veces apareció en rojo fue «%s» (%d veces).", r.Name, r.N)
		}
		findings = append(findings, finding{"Salud de los servicios en los chequeos de turno", body})
		if rate >= 30 {
			attention = append(attention, fmt.Sprintf("Uno de cada %d chequeos de turno encuentra servicios en rojo; es una proporción alta que merece un plan de estabilización.", max(1, 100/rate)))
		}
	}

	// 5. Carga horaria.
	var byDay [7]int
	var byHour [24]int
	loadTotal, off := 0, 0
	for d := range x.Load {
		for h, n := range x.Load[d] {
			byDay[d] += n
			byHour[h] += n
			loadTotal += n
			if d >= 5 || h < 9 || h >= 18 {
				off += n
			}
		}
	}
	if loadTotal >= 30 {
		bd, bh := 0, 0
		for i := range byDay {
			if byDay[i] > byDay[bd] {
				bd = i
			}
		}
		for i := range byHour {
			if byHour[i] > byHour[bh] {
				bh = i
			}
		}
		findings = append(findings, finding{
			"Cuándo se concentra el trabajo",
			fmt.Sprintf("El día de mayor carga es el %s (%d%% de las entradas) y la hora más activa, las %02d:00 (%d%%). El %d%% de la actividad ocurre fuera de lunes a viernes de 09:00 a 18:00.", weekdays[bd], pctOf(byDay[bd], loadTotal), bh, pctOf(byHour[bh], loadTotal), pctOf(off, loadTotal)),
		})
		if pctOf(off, loadTotal) >= 40 {
			attention = append(attention, fmt.Sprintf("El %d%% de la actividad ocurre fuera del horario hábil: la operación depende mucho de los turnos y del trabajo de noche o fin de semana.", pctOf(off, loadTotal)))
		}
	}

	// 6. Cumplimiento y SLA.
	t, pt := in.Cur.Totals, in.Prev.Totals
	if v := t.onTimePct(); v >= 0 {
		body := fmt.Sprintf("El equipo cumplió a tiempo el %d%% de sus %d tareas.", v, t.Tasks)
		if p := pt.onTimePct(); p >= 0 {
			if v == p {
				body += " Es igual que el período anterior."
			} else {
				body += fmt.Sprintf(" Eso es %d puntos %s que el período anterior (%d%%).", abs(v-p), map[bool]string{true: "más", false: "menos"}[v > p], p)
			}
		}
		if s := t.slaPct(); s >= 0 {
			body += fmt.Sprintf(" En tickets, %d de %d se resolvieron dentro del SLA (%d%%).", t.TicketsSLA, t.Tickets, s)
		}
		findings = append(findings, finding{"Cumplimiento de tareas", body})
		if v < 85 {
			attention = append(attention, fmt.Sprintf("El cumplimiento a tiempo (%d%%) está bajo el 85%%. Revisar si las tareas están bien dimensionadas o si falta capacidad.", v))
		} else if p := pt.onTimePct(); p >= 0 && p-v >= 5 {
			attention = append(attention, fmt.Sprintf("El cumplimiento a tiempo cayó %d puntos frente al período anterior.", p-v))
		}
		if s := t.slaPct(); s >= 0 && s < 90 && t.Tickets >= 10 {
			attention = append(attention, fmt.Sprintf("Solo el %d%% de los tickets se resolvió dentro del SLA.", s))
		}
	}

	// 7. Dependencia de una persona.
	if in.Bitacora && len(in.Cur.People) >= 3 && t.Entries > 0 {
		sorted := append([]reportPerson(nil), in.Cur.People...)
		sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Entries > sorted[j].Entries })
		top := sorted[0]
		if share := pctOf(top.Entries, t.Entries); share >= 40 {
			findings = append(findings, finding{
				"El registro se concentra en pocas personas",
				fmt.Sprintf("%s registra el %d%% de las entradas del período (%d de %d).", top.Name, share, top.Entries, t.Entries),
			})
			if share >= 50 {
				attention = append(attention, fmt.Sprintf("Más de la mitad del registro (%d%%) depende de una sola persona; si falta, el equipo pierde trazabilidad.", share))
			}
		}
	}
	return findings, attention
}

// executiveSummary: el párrafo de arriba, con lo más importante en pocas líneas.
func executiveSummary(in insightInput, nFindings, nAttention int) string {
	t := in.Cur.Totals
	var parts []string
	if v := t.onTimePct(); v >= 0 {
		s := fmt.Sprintf("En el período, el equipo cumplió a tiempo el %d%% de sus tareas", v)
		if p := in.Prev.Totals.onTimePct(); p >= 0 && p != v {
			s += fmt.Sprintf(" (%d puntos %s que antes)", abs(v-p), map[bool]string{true: "más", false: "menos"}[v > p])
		}
		parts = append(parts, s)
	}
	if n := in.CurX.entries(); in.Bitacora && n > 0 {
		parts = append(parts, fmt.Sprintf("el equipo registró %d entradas en la Bitácora", n))
	}
	if ct, cr := in.CurX.checks(); ct > 0 {
		parts = append(parts, fmt.Sprintf("el %d%% de los chequeos de turno encontró servicios en rojo", pctOf(cr, ct)))
	}
	if len(parts) == 0 {
		return "No hay datos suficientes en este período para resumir."
	}
	s := strings.Join(parts, "; ")
	s = strings.ToUpper(s[:1]) + s[1:] + "."
	if nAttention > 0 {
		s += fmt.Sprintf(" Hay %d punto(s) de atención al final del informe.", nAttention)
	} else {
		s += " Ninguna de las reglas de alerta se activó en este período."
	}
	return s
}

// Lecturas de los gráficos: cada una dice qué se ve en este período, con los mismos números del gráfico.

func extremes(labels []string, vals []int) (hi, lo int) {
	hi, lo = -1, -1
	for i, v := range vals {
		if v < 0 {
			continue
		}
		if hi < 0 || v > vals[hi] {
			hi = i
		}
		if lo < 0 || v < vals[lo] {
			lo = i
		}
	}
	return
}

func readEntries(labels []string, totals []int) string {
	hi, lo := extremes(labels, totals)
	if hi < 0 || len(totals) < 2 {
		return ""
	}
	first, last := totals[0], totals[len(totals)-1]
	s := fmt.Sprintf("El mes más activo fue %s (%d) y el menos activo, %s (%d).", labels[hi], totals[hi], labels[lo], totals[lo])
	if first > 0 {
		d := (last - first) * 100 / first
		switch {
		case d >= 15:
			s += fmt.Sprintf(" De %s a %s la actividad subió un %d%%.", labels[0], labels[len(labels)-1], d)
		case d <= -15:
			s += fmt.Sprintf(" De %s a %s la actividad bajó un %d%%.", labels[0], labels[len(labels)-1], -d)
		default:
			s += " La actividad se mantuvo estable entre el primer y el último mes."
		}
	}
	return s
}

func readTags(tags []countOf) string {
	if len(tags) == 0 {
		return ""
	}
	sum := 0
	for _, t := range tags {
		sum += t.N
	}
	s := fmt.Sprintf("«%s» aparece en %d entradas, el %d%% de las menciones de estos ocho temas.", tags[0].Name, tags[0].N, pctOf(tags[0].N, sum))
	if len(tags) > 1 {
		s += fmt.Sprintf(" Le sigue «%s» con %d.", tags[1].Name, tags[1].N)
	}
	return s
}

func readOnTime(labels []string, vals []int) string {
	hi, lo := extremes(labels, vals)
	if hi < 0 {
		return ""
	}
	sum, n := 0, 0
	for _, v := range vals {
		if v >= 0 {
			sum += v
			n++
		}
	}
	return fmt.Sprintf("El mejor mes fue %s (%d%%) y el más bajo, %s (%d%%); el promedio es %d%%.", labels[hi], vals[hi], labels[lo], vals[lo], pctOf(sum, n*100))
}

func readChecks(labels []string, vals []int) string {
	hi, lo := extremes(labels, vals)
	if hi < 0 {
		return ""
	}
	s := fmt.Sprintf("El mes con más chequeos en rojo fue %s (%d%%) y el mejor, %s (%d%%).", labels[hi], vals[hi], labels[lo], vals[lo])
	if last := vals[len(vals)-1]; last >= 0 && vals[hi] > last+10 {
		s += fmt.Sprintf(" El último mes cerró en %d%%, bastante mejor que el pico.", last)
	}
	return s
}

func readRedServices(red []countOf) string {
	if len(red) == 0 {
		return ""
	}
	sum := 0
	for _, r := range red {
		sum += r.N
	}
	return fmt.Sprintf("«%s» concentra el %d%% de los rojos de estos cinco servicios (%d de %d). Atacar los primeros de la lista es lo que más baja el total.", red[0].Name, pctOf(red[0].N, sum), red[0].N, sum)
}

func readDays(byDay [7]int) string {
	tot, weekend, bd := 0, byDay[5]+byDay[6], 0
	for i, v := range byDay {
		tot += v
		if v > byDay[bd] {
			bd = i
		}
	}
	return fmt.Sprintf("El %s es el día con más registro (%d%%). Sábado y domingo suman el %d%%: el trabajo se hace principalmente en días hábiles.", weekdays[bd], pctOf(byDay[bd], tot), pctOf(weekend, tot))
}
