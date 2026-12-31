package layout

import (
	"cmp"
	"context"
	"math"
	"slices"
)

// Net ist ein Netz mit den Punkten 0 bis N-1.
type Net struct {
	N      int
	Edges  []Edge
	Center int // Hauptseite oder -1
}

// Model ist eine Art der Anordnung.
type Model struct {
	ID, Name string
	run      func(context.Context, Net, *work) ([]Point, error)
}

// Models nennt alle Anordnungen für das Netz einer Seite, die übliche zuerst.
var Models = []Model{
	{"kraft", "Anziehung und Abstoßung", attraction},
	{"gruppen", "Stärkere Gruppenbildung", strongGroups},
	{"kern", "Kern und Umfeld", coreRings},
	{"entfernung", "Abstand nach Entfernung", distanceRings},
	{"richtung", "Eingehend links, ausgehend rechts", sides},
	{"fluss", "Hierarchischer Fluss", flow},
	{"ebenen", "Ebenen", rows},
	{"kreise", "Kreisgruppen", circles},
	{"kernkreise", "Kern mit Kreisgruppen", coreCircles},
	{"abstand", "Feste Abstandsregeln", stress},
}

// Global nennt die Modelle, die auch für das globale Netz taugen.
var Global = []string{"kraft", "kreise", "kernkreise"}

// Run berechnet eine Anordnung. Unbekannte Namen ergeben die übliche.
func Run(ctx context.Context, model string, net Net) ([]Point, error) {
	i := max(0, slices.IndexFunc(Models, func(m Model) bool { return m.ID == model }))
	pos, err := Models[i].run(ctx, net, prepare(net))
	if err != nil {
		return nil, err
	}
	if net.Center >= 0 && net.Center < len(pos) { // die Hauptseite steht im Ursprung
		c := pos[net.Center]
		for i := range pos {
			pos[i].X -= c.X
			pos[i].Y -= c.Y
		}
	}
	return pos, nil
}

// Improve verfeinert eine vorhandene Anordnung nach einer kleinen Änderung,
// ohne dass sich das ganze Netz umsortiert.
func Improve(ctx context.Context, net Net, pos []Point) error {
	w := prepare(net)
	err := force{n: net.N, edges: net.Edges, degree: w.degree, fixed: -1, gravity: gravity}.run(ctx, pos, 40, spacing/4)
	roomy(pos)
	return err
}

type work struct {
	near     [][]int32 // Nachbarn ohne Rücksicht auf die Richtung
	degree   []float64
	distance []int // zur Hauptseite, -1 wenn nicht erreichbar
}

func prepare(net Net) *work {
	w := &work{near: make([][]int32, net.N), degree: make([]float64, net.N)}
	for _, e := range net.Edges {
		w.near[e.From] = append(w.near[e.From], e.To)
		w.near[e.To] = append(w.near[e.To], e.From)
	}
	for i := range w.near {
		slices.Sort(w.near[i])
		w.near[i] = slices.Compact(w.near[i])
		w.degree[i] = math.Max(1, float64(len(w.near[i])))
	}
	if net.Center >= 0 {
		w.distance = w.from(net.Center)
	} else {
		w.distance = make([]int, net.N)
	}
	return w
}

func (w *work) from(start int) []int {
	d := make([]int, len(w.near))
	for i := range d {
		d[i] = -1
	}
	d[start] = 0
	queue := []int32{int32(start)}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		for _, next := range w.near[at] {
			if d[next] < 0 {
				d[next] = d[at] + 1
				queue = append(queue, next)
			}
		}
	}
	return d
}

func rounds(n int) int {
	switch {
	case n < 300:
		return 400
	case n < 3000:
		return 250
	}
	return 200
}

func attraction(ctx context.Context, net Net, w *work) ([]Point, error) {
	pos := spiral(net.N)
	if net.Center > 0 {
		pos[0], pos[net.Center] = pos[net.Center], pos[0]
	}
	err := force{n: net.N, edges: net.Edges, degree: w.degree, fixed: -1, gravity: gravity}.run(ctx, pos, rounds(net.N), heat(net.N))
	roomy(pos)
	return pos, err
}

func strongGroups(ctx context.Context, net Net, w *work) ([]Point, error) {
	pos, err := attraction(ctx, net, w)
	if err != nil {
		return nil, err
	}
	return pos, force{n: net.N, edges: net.Edges, degree: w.degree, groups: true, fixed: -1, gravity: gravity / 2}.run(ctx, pos, rounds(net.N), heat(net.N)/2)
}

// gravity hält auch unverbundene Punkte in der Nähe. Ohne sie triebe jeder
// einzelne weit hinaus, und der Rest der Karte wäre winzig.
const gravity = .015

// roomy zieht ein dichtes Netz so weit auseinander, dass jeder Punkt im
// Schnitt ein Feld von spacing mal spacing hat.
func roomy(pos []Point) {
	if len(pos) < 300 {
		return
	}
	far := make([]float64, len(pos))
	for i, p := range pos {
		far[i] = math.Hypot(p.X, p.Y)
	}
	slices.Sort(far)
	r := far[len(far)*8/10]
	if k := math.Sqrt(.8*float64(len(pos))*1.2/math.Pi) * spacing / (r + 1); k > 1 {
		for i := range pos {
			pos[i].X *= k
			pos[i].Y *= k
		}
	}
}

func heat(n int) float64 { return spacing/2 + math.Sqrt(float64(n))*2 }

// ring verteilt Punkte auf Kreise um die Mitte. Wo sie auf ihrem Kreis
// stehen, folgt aus der Richtung ihrer Nachbarn weiter innen.
func ring(levels [][]int, near [][]int32, n int, disk bool) []Point {
	pos := make([]Point, n)
	angle := make([]float64, n)
	done := make([]bool, n)
	r := 0.0
	for i, level := range levels {
		if i == 0 && len(level) == 1 {
			done[level[0]] = true
			continue
		}
		if disk && len(level) > 8 && i < 2 { // der Kern füllt die Mitte aus
			for k, q := range spiral(len(level) + 1)[1:] {
				pos[level[k]] = Point{q.X * 1.3, q.Y * 1.3}
				angle[level[k]], done[level[k]] = math.Atan2(q.Y, q.X), true
				r = math.Hypot(q.X, q.Y) * 1.3
			}
			continue
		}
		want := make(map[int]float64, len(level))
		for k, p := range level {
			var x, y float64
			for _, q := range near[p] {
				if done[q] {
					x += math.Cos(angle[q])
					y += math.Sin(angle[q])
				}
			}
			want[p] = math.Atan2(y, x)
			if x == 0 && y == 0 {
				want[p] = 2*math.Pi*float64(k)/float64(len(level)) - math.Pi
			}
		}
		slices.SortStableFunc(level, func(a, b int) int { return cmp.Compare(want[a], want[b]) })
		r = math.Max(r+2*spacing, float64(len(level))*spacing*.6/(2*math.Pi))
		for k, p := range level {
			angle[p] = 2*math.Pi*float64(k)/float64(len(level)) - math.Pi
			pos[p] = Point{r * math.Cos(angle[p]), r * math.Sin(angle[p])}
		}
		for _, p := range level {
			done[p] = true
		}
	}
	return pos
}

func byLevel(n int, level func(i int) int) [][]int {
	groups := map[int][]int{}
	for i := range n {
		groups[level(i)] = append(groups[level(i)], i)
	}
	keys := make([]int, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([][]int, len(keys))
	for i, k := range keys {
		out[i] = groups[k]
	}
	return out
}

// far zählt nicht erreichbare Punkte ganz nach außen.
func (w *work) far(i int) int {
	if w.distance[i] < 0 {
		return 1 << 20
	}
	return w.distance[i]
}

func distanceRings(ctx context.Context, net Net, w *work) ([]Point, error) {
	return ring(byLevel(net.N, w.far), w.near, net.N, false), ctx.Err()
}

// coreRings stellt gut vernetzte Punkte in die Mitte.
func coreRings(ctx context.Context, net Net, w *work) ([]Point, error) {
	core := w.cores()
	most := slices.Max(append([]int{1}, core...))
	return ring(byLevel(net.N, func(i int) int {
		if i == net.Center {
			return -1
		}
		return (most - core[i]) * min(5, most) / most
	}), w.near, net.N, true), ctx.Err()
}

// cores bestimmt je Punkt den dichtesten Kern: Nummer k heißt, dass dort
// jeder mindestens k Nachbarn im Kern hat.
func (w *work) cores() []int {
	n := len(w.near)
	left, core := make([]int, n), make([]int, n)
	most := 0
	for i := range w.near {
		left[i] = len(w.near[i])
		most = max(most, left[i])
	}
	buckets := make([][]int, most+1)
	for i, d := range left {
		buckets[d] = append(buckets[d], i)
	}
	done := make([]bool, n)
	k := 0
	for d := 0; d <= most; {
		last := len(buckets[d]) - 1
		if last < 0 {
			d++
			continue
		}
		i := buckets[d][last]
		buckets[d] = buckets[d][:last]
		if done[i] || left[i] != d {
			continue
		}
		k = max(k, d)
		core[i], done[i] = k, true
		for _, q := range w.near[i] {
			if !done[q] {
				left[q]--
				buckets[left[q]] = append(buckets[left[q]], int(q))
			}
		}
		d = max(0, d-1)
	}
	return core
}

func rows(ctx context.Context, net Net, w *work) ([]Point, error) {
	return lines(byLevel(net.N, w.far), w.near, net.N, false), ctx.Err()
}

// lines stellt Ebenen untereinander oder nebeneinander. Mehrere Durchgänge
// sortieren jede Ebene nach der mittleren Stelle ihrer Nachbarn.
func lines(levels [][]int, near [][]int32, n int, across bool) []Point {
	at, level := make([]float64, n), make([]int, n)
	for l, list := range levels {
		for k, p := range list {
			at[p], level[p] = float64(k)-float64(len(list)-1)/2, l
		}
	}
	for pass := range 12 {
		for i := range levels {
			l := i
			if pass%2 == 1 {
				l = len(levels) - 1 - i
			}
			want := make(map[int]float64, len(levels[l]))
			for _, p := range levels[l] {
				sum, count := 0.0, 0.0
				for _, q := range near[p] {
					if level[q] != l {
						sum += at[q]
						count++
					}
				}
				want[p] = at[p]
				if count > 0 {
					want[p] = sum / count
				}
			}
			slices.SortStableFunc(levels[l], func(a, b int) int { return cmp.Compare(want[a], want[b]) })
			for k, p := range levels[l] {
				at[p] = float64(k) - float64(len(levels[l])-1)/2
			}
		}
	}
	pos := make([]Point, n)
	y := 0.0
	for _, list := range levels {
		// Sehr volle Ebenen verteilen sich auf mehrere Reihen.
		perRow := max(12, int(math.Sqrt(float64(len(list)))*3))
		for k, p := range list {
			row, col := k/perRow, k%perRow
			width := min(perRow, len(list)-row*perRow)
			a, b := (float64(col)-float64(width-1)/2)*spacing, y+float64(row)*spacing*.8
			if across {
				a, b = b*1.6, a
			}
			pos[p] = Point{a, b}
		}
		y += float64((len(list)-1)/perRow)*spacing*.8 + 2.2*spacing
	}
	return pos
}

// sides stellt nach links, was auf die Hauptseite zeigt, und nach rechts,
// worauf sie zeigt. Weitere Punkte folgen ihrem Weg zur Hauptseite.
func sides(ctx context.Context, net Net, w *work) ([]Point, error) {
	if net.Center < 0 {
		return attraction(ctx, net, w)
	}
	side := make([]int, net.N)
	for _, e := range net.Edges {
		if int(e.From) == net.Center {
			side[e.To] |= 1
		}
		if int(e.To) == net.Center {
			side[e.From] |= 2
		}
	}
	order := make([]int, net.N)
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return w.far(a) - w.far(b) })
	value := make([]int, net.N)
	for _, p := range order {
		if w.far(p) < 2 {
			value[p] = []int{0, 1, -1, 0}[side[p]]
			continue
		}
		sum := 0
		for _, q := range w.near[p] {
			if w.far(int(q)) == w.far(p)-1 {
				sum += cmp.Compare(value[q], 0)
			}
		}
		value[p] = cmp.Compare(sum, 0) * min(w.far(p), 6)
	}
	levels := byLevel(net.N, func(i int) int { return value[i] })
	pos := lines(levels, w.near, net.N, true)
	// Gegenseitig verbundene Seiten stehen über und unter der Hauptseite.
	c := pos[net.Center]
	for i := range pos {
		if value[i] == 0 && i != net.Center && math.Abs(pos[i].Y-c.Y) < spacing/2 {
			pos[i].Y += spacing / 2
		}
	}
	return pos, ctx.Err()
}

// flow folgt den Pfeilen von oben nach unten. Kreise werden dafür an einer
// Stelle aufgetrennt.
func flow(ctx context.Context, net Net, w *work) ([]Point, error) {
	out := make([][]int32, net.N)
	in := make([]int, net.N)
	for _, e := range net.Edges {
		out[e.From] = append(out[e.From], e.To)
		in[e.To]++
	}
	level := make([]int, net.N)
	done := make([]bool, net.N)
	order := make([]int, net.N)
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return (in[a] - len(out[a])) - (in[b] - len(out[b])) })
	var ready []int
	for left, next := net.N, 0; left > 0; left-- {
		var p int
		for len(ready) > 0 && done[ready[0]] {
			ready = ready[1:]
		}
		if len(ready) > 0 {
			p, ready = ready[0], ready[1:]
		} else {
			for done[order[next]] {
				next++
			}
			p = order[next]
			for _, q := range order[next:] { // lieber einen echten Anfang
				if !done[q] && in[q] == 0 {
					p = q
					break
				}
			}
		}
		done[p] = true
		for _, q := range out[p] {
			if done[q] {
				continue
			}
			level[q] = max(level[q], level[p]+1)
			if in[q]--; in[q] == 0 {
				ready = append(ready, int(q))
			}
		}
	}
	return lines(byLevel(net.N, func(i int) int { return min(level[i], 40) }), w.near, net.N, false), ctx.Err()
}

// communities findet Gruppen, die untereinander dicht verbunden sind. Jeder
// Punkt übernimmt wiederholt die häufigste Gruppe seiner Nachbarn.
func (w *work) communities(ctx context.Context) ([][]int, error) {
	n := len(w.near)
	group := make([]int32, n)
	for i := range group {
		group[i] = int32(i)
	}
	count := map[int32]float64{}
	for range 15 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		changed := 0
		for i := range n {
			if len(w.near[i]) == 0 {
				continue
			}
			clear(count)
			best, most := group[i], 0.0
			for _, q := range w.near[i] {
				g := group[q]
				count[g] += 1 / math.Sqrt(w.degree[q]) // sonst verschluckt ein großer Knoten alles
				if c := count[g]; c > most+1e-9 || c > most-1e-9 && g < best {
					best, most = g, c
				}
			}
			if best != group[i] {
				group[i] = best
				changed++
			}
		}
		if changed <= n/200 {
			break
		}
	}
	by := map[int32][]int{}
	for i, g := range group {
		by[g] = append(by[g], i)
	}
	out := make([][]int, 0, len(by))
	var single []int
	for _, list := range by {
		if len(list) < 3 {
			single = append(single, list...)
		} else {
			out = append(out, list)
		}
	}
	slices.SortFunc(out, func(a, b []int) int { return cmp.Or(len(b)-len(a), a[0]-b[0]) })
	slices.Sort(single)
	if len(single) > 0 {
		out = append(out, single)
	}
	return out, nil
}

func circles(ctx context.Context, net Net, w *work) ([]Point, error) {
	groups, err := w.communities(ctx)
	if err != nil {
		return nil, err
	}
	pos := make([]Point, net.N)
	return pos, w.place(ctx, net, groups, pos, 0)
}

// coreCircles stellt den dichtesten Kern in die Mitte und die Gruppen darum.
func coreCircles(ctx context.Context, net Net, w *work) ([]Point, error) {
	core := w.cores()
	order := make([]int, net.N)
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Or(core[b]-core[a], cmp.Compare(w.degree[b], w.degree[a]))
	})
	size := min(net.N, max(1, int(math.Sqrt(float64(net.N))*1.5)))
	middle := map[int]bool{}
	for _, p := range order[:size] {
		middle[p] = true
	}
	groups, err := w.communities(ctx)
	if err != nil {
		return nil, err
	}
	pos := make([]Point, net.N)
	inner := spiral(size)
	for k, p := range order[:size] {
		pos[p] = Point{inner[k].X * 1.4, inner[k].Y * 1.4}
	}
	rest := groups[:0]
	for _, g := range groups {
		if g = slices.DeleteFunc(g, func(p int) bool { return middle[p] }); len(g) > 0 {
			rest = append(rest, g)
		}
	}
	return pos, w.place(ctx, net, rest, pos, math.Sqrt(float64(size))*spacing*.9+spacing)
}

// place gibt jeder Gruppe einen Kreis und legt verbundene Gruppen nah
// zusammen. hole ist der Platz, der in der Mitte frei bleibt.
func (w *work) place(ctx context.Context, net Net, groups [][]int, pos []Point, hole float64) error {
	of := make([]int, net.N)
	for i := range of {
		of[i] = -1
	}
	radius := make([]float64, len(groups))
	for g, list := range groups {
		for _, p := range list {
			of[p] = g
		}
		radius[g] = math.Max(spacing*.5, float64(len(list))*spacing*.45/(2*math.Pi))
		if len(list) > 60 { // große Gruppen füllen die Scheibe
			radius[g] = spacing * .5 * math.Sqrt(float64(len(list)))
		}
	}
	mid := make([]Point, len(groups))
	total := hole
	for g := range groups {
		a := float64(g) * 2.399963229728653
		mid[g] = Point{total * math.Cos(a), total * math.Sin(a)}
		total = math.Sqrt(total*total + 1.6*radius[g]*radius[g])
	}
	pull := map[[2]int]float64{}
	for _, e := range net.Edges {
		a, b := of[e.From], of[e.To]
		if a >= 0 && b >= 0 && a != b {
			pull[[2]int{min(a, b), max(a, b)}]++
		}
	}
	keys := make([][2]int, 0, len(pull))
	for k := range pull {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b [2]int) int { return cmp.Or(a[0]-b[0], a[1]-b[1]) })
	passes := 200
	if len(groups) > 400 {
		passes = 60
	}
	for pass := range passes {
		if err := ctx.Err(); err != nil {
			return err
		}
		ease := .1 * (1 - float64(pass)/float64(passes))
		for _, k := range keys {
			a, b := k[0], k[1]
			dx, dy := mid[b].X-mid[a].X, mid[b].Y-mid[a].Y
			d := math.Hypot(dx, dy) + .01
			s := ease * math.Min(1, pull[k]/20) * math.Max(0, d-radius[a]-radius[b]-spacing) / d
			mid[a].X, mid[a].Y = mid[a].X+dx*s, mid[a].Y+dy*s
			mid[b].X, mid[b].Y = mid[b].X-dx*s, mid[b].Y-dy*s
		}
		apart(mid, radius, hole)
	}
	for range 200 {
		if ctx.Err() != nil || !apart(mid, radius, hole) {
			break
		}
	}
	for g, list := range groups {
		slices.SortStableFunc(list, func(a, b int) int { return cmp.Compare(w.degree[b], w.degree[a]) })
		var disk []Point
		if len(list) > 60 {
			disk = spiral(len(list))
		}
		for k, p := range list {
			if disk != nil {
				pos[p] = Point{mid[g].X + disk[k].X*.75, mid[g].Y + disk[k].Y*.75}
				continue
			}
			a := 2 * math.Pi * float64(k) / float64(len(list))
			pos[p] = Point{mid[g].X + radius[g]*math.Cos(a), mid[g].Y + radius[g]*math.Sin(a)}
		}
	}
	return ctx.Err()
}

// apart schiebt sich überlappende Kreise auseinander.
func apart(mid []Point, radius []float64, hole float64) (moved bool) {
	for a := range mid {
		if hole > 0 {
			d := math.Hypot(mid[a].X, mid[a].Y) + .01
			if need := hole + radius[a] + spacing/2; d < need {
				mid[a].X, mid[a].Y = mid[a].X*need/d, mid[a].Y*need/d
				moved = true
			}
		}
		for b := range a {
			dx, dy := mid[b].X-mid[a].X, mid[b].Y-mid[a].Y
			need := radius[a] + radius[b] + spacing*.8
			if dx > need || dy > need || -dx > need || -dy > need {
				continue
			}
			d := math.Hypot(dx, dy)
			if d >= need-.5 {
				continue
			}
			if d < .01 {
				dx, dy, d = 1, float64(a%7), 1
			}
			s := (need - d) / 2 / d
			mid[a].X, mid[a].Y = mid[a].X-dx*s, mid[a].Y-dy*s
			mid[b].X, mid[b].Y = mid[b].X+dx*s, mid[b].Y+dy*s
			moved = true
		}
	}
	return moved
}

// stress will, dass der Abstand zweier Punkte der Zahl der Schritte zwischen
// ihnen entspricht. Bei vielen Punkten genügen Stichproben als Maßstab.
func stress(ctx context.Context, net Net, w *work) ([]Point, error) {
	pos, err := attraction(ctx, net, w)
	if err != nil || net.N < 3 {
		return pos, err
	}
	pivots := min(net.N, 200)
	steps := make([][]int, pivots)
	which := make([]int, pivots)
	for k := range pivots {
		which[k] = k * net.N / pivots
		steps[k] = w.from(which[k])
	}
	next := make([]Point, net.N)
	for range 60 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		share(net.N, runtimeWorkers(net.N), func(i int) {
			var x, y, sum float64
			add := func(q Point, want, weight float64) {
				dx, dy := pos[i].X-q.X, pos[i].Y-q.Y
				d := math.Hypot(dx, dy) + .01
				x += weight * (q.X + dx*want/d)
				y += weight * (q.Y + dy*want/d)
				sum += weight
			}
			for k, p := range which {
				if s := steps[k][i]; p != i && s != 0 {
					if s < 0 {
						s = 12
					}
					add(pos[p], float64(s)*spacing*1.2, 1/float64(s*s))
				}
			}
			for _, q := range w.near[i] {
				add(pos[q], spacing*1.2, 1)
			}
			next[i] = pos[i]
			if sum > 0 {
				next[i] = Point{x / sum, y / sum}
			}
		})
		copy(pos, next)
	}
	return pos, nil
}

func runtimeWorkers(n int) int {
	if n < 200 {
		return 1
	}
	return 4
}
