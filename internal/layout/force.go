// Package layout ordnet die Punkte eines Netzes in der Ebene an.
package layout

import (
	"context"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
)

// Point ist ein Ort in der Ebene.
type Point struct{ X, Y float64 }

// Edge verbindet zwei Punkte. Die Richtung zählt nur für manche Modelle.
type Edge struct{ From, To int32 }

// spacing ist der gewünschte Abstand verbundener Punkte.
const spacing = 60.0

// spiral verteilt n Punkte gleichmäßig auf einer Scheibe. So beginnt jede
// Rechnung gleich, und gleiche Netze sehen immer gleich aus.
func spiral(n int) []Point {
	out := make([]Point, n)
	for i := range out {
		r, a := spacing*.6*math.Sqrt(float64(i)+.5), float64(i)*2.399963229728653
		out[i] = Point{r * math.Cos(a), r * math.Sin(a)}
	}
	return out
}

// force lässt verbundene Punkte einander anziehen und alle sich abstoßen.
type force struct {
	n       int
	edges   []Edge
	degree  []float64
	groups  bool // zieht über weite Strecken kaum stärker, dadurch trennen sich Gruppen
	fixed   int  // dieser Punkt bleibt stehen, -1 für keinen
	gravity float64
}

func (f force) run(ctx context.Context, pos []Point, rounds int, heat float64) error {
	if f.n < 2 {
		return ctx.Err()
	}
	workers := min(max(1, runtime.GOMAXPROCS(0)/2), 8) // die übrigen Kerne liefern weiter Seiten aus
	if f.n < 500 {
		workers = 1
	}
	push := make([]Point, f.n)
	var t tree
	for round := range rounds {
		if err := ctx.Err(); err != nil {
			return err
		}
		t.build(pos)
		share(f.n, workers, func(i int) { push[i] = t.repel(pos[i], int32(i)) })
		for _, e := range f.edges {
			a, b := pos[e.From], pos[e.To]
			dx, dy := b.X-a.X, b.Y-a.Y
			d := math.Hypot(dx, dy) + .01
			// Stark verlinkte Punkte ziehen nicht das ganze Netz zusammen.
			k := d / spacing / math.Sqrt(math.Min(f.degree[e.From], f.degree[e.To]))
			if f.groups {
				k = 3 * math.Log1p(d/spacing) / math.Sqrt(math.Min(f.degree[e.From], f.degree[e.To]))
			}
			k *= spacing / d
			push[e.From].X += dx * k / spacing
			push[e.From].Y += dy * k / spacing
			push[e.To].X -= dx * k / spacing
			push[e.To].Y -= dy * k / spacing
		}
		limit := heat * (1 - float64(round)/float64(rounds))
		for i := range pos {
			if i == f.fixed {
				continue
			}
			dx, dy := (push[i].X-pos[i].X*f.gravity)*spacing/4, (push[i].Y-pos[i].Y*f.gravity)*spacing/4
			if d := math.Hypot(dx, dy); d > limit {
				dx, dy = dx*limit/d, dy*limit/d
			}
			pos[i].X += dx
			pos[i].Y += dy
		}
	}
	return nil
}

func share(n, workers int, job func(i int)) {
	if workers < 2 {
		for i := range n {
			job(i)
		}
		return
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for {
				to := int(next.Add(64))
				if to-64 >= n {
					return
				}
				for i := to - 64; i < min(to, n); i++ {
					job(i)
				}
			}
		})
	}
	wg.Wait()
}

// tree fasst weit entfernte Punkte zusammen (Verfahren von Barnes und Hut).
// Sonst müsste bei 10.000 Punkten jeder mit jedem verrechnet werden.
type tree struct{ cells []cell }

type cell struct {
	x, y, half float64 // Mitte und halbe Breite
	mx, my     float64 // Schwerpunkt
	mass       float64
	child      [4]int32 // 0: leer
	point      int32    // -1: keiner oder mehrere
}

func (t *tree) build(pos []Point) {
	lo, hi := pos[0], pos[0]
	for _, p := range pos {
		lo.X, lo.Y = math.Min(lo.X, p.X), math.Min(lo.Y, p.Y)
		hi.X, hi.Y = math.Max(hi.X, p.X), math.Max(hi.Y, p.Y)
	}
	half := math.Max(hi.X-lo.X, hi.Y-lo.Y)/2 + 1
	t.cells = append(t.cells[:0], cell{x: (lo.X + hi.X) / 2, y: (lo.Y + hi.Y) / 2, half: half, point: -1})
	for i, p := range pos {
		t.insert(p, int32(i), pos)
	}
	for i := range t.cells {
		c := &t.cells[i]
		c.mx /= c.mass
		c.my /= c.mass
	}
}

func (t *tree) insert(p Point, nr int32, pos []Point) {
	at := int32(0)
	for depth := 0; ; depth++ {
		c := &t.cells[at]
		old := c.point
		c.mass++
		c.mx += p.X
		c.my += p.Y
		if c.mass == 1 {
			c.point = nr
			return
		}
		if depth > 40 { // liegen genau aufeinander
			c.point = -1
			return
		}
		if old >= 0 { // der bisher einzige Punkt rückt eine Zelle tiefer
			c.point = -1
			q := pos[old]
			down := t.enter(at, q)
			d := &t.cells[down]
			d.mass, d.mx, d.my, d.point = 1, q.X, q.Y, old
		}
		at = t.enter(at, p)
	}
}

func (t *tree) enter(at int32, p Point) int32 {
	c := t.cells[at]
	k, h := 0, c.half/2
	x, y := c.x-h, c.y-h
	if p.X >= c.x {
		k, x = 1, c.x+h
	}
	if p.Y >= c.y {
		k, y = k+2, c.y+h
	}
	if c.child[k] == 0 {
		t.cells = append(t.cells, cell{x: x, y: y, half: h, point: -1})
		t.cells[at].child[k] = int32(len(t.cells) - 1)
	}
	return t.cells[at].child[k]
}

func (t *tree) repel(p Point, self int32) Point {
	var out Point
	var buf [256]int32
	stack := append(buf[:0], 0)
	for len(stack) > 0 {
		c := &t.cells[stack[len(stack)-1]]
		stack = stack[:len(stack)-1]
		if c.point == self {
			continue
		}
		dx, dy := p.X-c.mx, p.Y-c.my
		d2 := dx*dx + dy*dy
		if c.point < 0 && 4*c.half*c.half > .8*d2 && c.child != [4]int32{} {
			for _, k := range c.child {
				if k != 0 {
					stack = append(stack, k)
				}
			}
			continue
		}
		if d2 < .01 { // aufeinander: in feste, aber verschiedene Richtungen auseinander
			a := float64(self) * 2.4
			dx, dy, d2 = math.Cos(a), math.Sin(a), 1
		}
		k := spacing * c.mass / d2
		out.X += dx * k
		out.Y += dy * k
	}
	return out
}
