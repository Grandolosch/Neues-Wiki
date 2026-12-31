package layout

import (
	"context"
	"math"
	"math/rand/v2"
	"testing"
	"time"
)

// sample baut dichte Gruppen mit wenigen Verbindungen dazwischen.
func sample(n, links int) Net {
	r := rand.New(rand.NewPCG(1, 2))
	net := Net{N: n, Center: 0}
	for i := range n {
		for range links {
			j := i/20*20 + r.IntN(20)
			if r.IntN(5) == 0 {
				j = r.IntN(n)
			}
			if j < n && j != i {
				net.Edges = append(net.Edges, Edge{int32(i), int32(j)})
			}
		}
	}
	return net
}

func TestModels(t *testing.T) {
	for _, m := range Models {
		for _, net := range []Net{{N: 1}, {N: 2, Edges: []Edge{{0, 1}}}, {N: 5, Center: -1}, sample(200, 3), {N: 3, Center: 2, Edges: []Edge{{0, 1}, {1, 2}, {2, 0}}}} {
			pos, err := Run(context.Background(), m.ID, net)
			if err != nil || len(pos) != net.N {
				t.Fatal(m.ID, net.N, err, len(pos))
			}
			close := 0
			for i, a := range pos {
				if math.IsNaN(a.X+a.Y) || math.Abs(a.X)+math.Abs(a.Y) > 1e5 {
					t.Fatalf("%s: Punkt %d liegt bei %v", m.ID, i, a)
				}
				for _, b := range pos[:i] {
					if math.Hypot(a.X-b.X, a.Y-b.Y) < 6 {
						close++
					}
				}
			}
			if close > net.N/20 {
				t.Errorf("%s mit %d Punkten: %d Paare liegen aufeinander", m.ID, net.N, close)
			}
			again, _ := Run(context.Background(), m.ID, net)
			if net.N > 1 && again[1] != pos[1] {
				t.Errorf("%s ergibt nicht immer dasselbe", m.ID)
			}
		}
	}
}

// Verbundene Punkte müssen deutlich näher beieinander liegen als andere.
func TestAttraction(t *testing.T) {
	net := sample(400, 3)
	for _, id := range []string{"kraft", "gruppen", "abstand", "kreise"} {
		pos, _ := Run(context.Background(), id, net)
		var near, all float64
		for _, e := range net.Edges {
			near += math.Hypot(pos[e.From].X-pos[e.To].X, pos[e.From].Y-pos[e.To].Y)
		}
		near /= float64(len(net.Edges))
		for i := range pos {
			j := (i*7 + 13) % len(pos)
			all += math.Hypot(pos[i].X-pos[j].X, pos[i].Y-pos[j].Y)
		}
		all /= float64(len(pos))
		t.Logf("%s: verbunden %.0f, sonst %.0f", id, near, all)
		if near > .75*all {
			t.Errorf("%s: verbunden %.0f, sonst %.0f", id, near, all)
		}
	}
}

func TestDirections(t *testing.T) {
	net := Net{N: 4, Center: 0, Edges: []Edge{{0, 1}, {2, 0}, {2, 3}}}
	pos, _ := Run(context.Background(), "richtung", net)
	if pos[1].X <= 0 || pos[2].X >= 0 || pos[3].X >= pos[2].X {
		t.Error(pos)
	}
	pos, _ = Run(context.Background(), "fluss", net)
	if pos[2].Y >= pos[0].Y || pos[0].Y >= pos[1].Y {
		t.Error(pos)
	}
}

func TestCancelAndSpeed(t *testing.T) {
	net := sample(10_000, 5)
	net.Center = -1
	for _, id := range Global {
		begin := time.Now()
		if _, err := Run(context.Background(), id, net); err != nil {
			t.Fatal(err)
		}
		t.Log(id, time.Since(begin))
		if d := time.Since(begin); d > time.Minute {
			t.Errorf("%s dauerte %s", id, d)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		if _, err := Run(ctx, id, net); err == nil {
			t.Errorf("%s ließ sich nicht abbrechen", id)
		}
		cancel()
	}
}
