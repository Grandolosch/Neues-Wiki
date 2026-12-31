package wiki

import (
	"context"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/Grandolosch/Neues-Wiki/internal/catalog"
	"github.com/Grandolosch/Neues-Wiki/internal/layout"
	"github.com/Grandolosch/Neues-Wiki/internal/store"
)

const (
	netModel = "kraft"
	netDelay = 3 * time.Second // mehrere Änderungen kurz nacheinander zählen als eine
)

// network hält die Anordnung des globalen Netzes bereit.
type network struct {
	wake chan struct{}
	stop context.CancelFunc
	done chan struct{}

	mu    sync.Mutex
	state store.NetLayout
	turn  int           // steigt mit jeder neuen Anordnung
	ready chan struct{} // geschlossen, sobald es eine Anordnung gibt
}

// netStale meldet, dass sich Seiten oder Links geändert haben können.
func (s *Service) netStale() {
	select {
	case s.net.wake <- struct{}{}:
	default: // die Erneuerung steht schon an
	}
}

func (s *Service) startNetwork(ctx context.Context) error {
	state, err := s.db.NetLayout(ctx, netModel)
	if err != nil {
		return err
	}
	s.net.ready = make(chan struct{})
	if state.Points != nil {
		s.net.state = state
		close(s.net.ready)
	}
	bg, stop := context.WithCancel(context.WithoutCancel(ctx))
	s.net.stop, s.net.done = stop, make(chan struct{})
	go func() {
		defer close(s.net.done)
		for {
			select {
			case <-bg.Done():
				return
			case <-s.net.wake:
			}
			if err := s.arrange(bg); err != nil && bg.Err() == nil {
				slog.Error("Das globale Netz ließ sich nicht anordnen", "fehler", err)
			}
			select {
			case <-bg.Done():
				return
			case <-time.After(netDelay):
			}
		}
	}()
	return nil
}

func (s *Service) stopNetwork() {
	if s.net.stop != nil {
		s.net.stop()
		<-s.net.done
	}
}

// arrange ordnet das Netz neu an. Nach kleinen Änderungen bleibt die Karte
// weitgehend, wie sie war.
func (s *Service) arrange(ctx context.Context) error {
	n := s.Catalog().Net()
	print := n.Print()
	s.net.mu.Lock()
	old := s.net.state
	s.net.mu.Unlock()
	if old.Points != nil && old.Print == print {
		return nil
	}
	g := Graph(n, -1)
	kept := 0
	for _, node := range n.Nodes {
		if _, ok := old.Points[node.Key]; ok {
			kept++
		}
	}
	next := store.NetLayout{Print: print, Size: old.Size, Points: make(map[string][2]float32, len(n.Nodes))}
	var pos []layout.Point
	var err error
	if old.Points == nil || 10*kept < 9*len(n.Nodes) || 5*len(n.Nodes) > 6*old.Size {
		next.Size = len(n.Nodes)
		pos, err = layout.Run(ctx, netModel, g)
	} else {
		pos = placed(n, old.Points)
		err = layout.Improve(ctx, g, pos)
	}
	if err != nil {
		return err
	}
	for i, node := range n.Nodes {
		next.Points[node.Key] = [2]float32{float32(math.Round(pos[i].X)), float32(math.Round(pos[i].Y))}
	}
	s.net.mu.Lock()
	first := s.net.state.Points == nil
	s.net.state = next
	s.net.turn++
	s.net.mu.Unlock()
	if first {
		close(s.net.ready)
	}
	return s.db.SetNetLayout(ctx, netModel, next)
}

// Graph übersetzt ein Netz für die Anordnung.
func Graph(n *catalog.Net, center int) layout.Net {
	return graph(len(n.Nodes), n.Edges, center)
}

func graph(size int, edges []catalog.Edge, center int) layout.Net {
	g := layout.Net{N: size, Center: center, Edges: make([]layout.Edge, len(edges))}
	for i, e := range edges {
		g.Edges[i] = layout.Edge{From: e.From, To: e.To}
	}
	return g
}

// placed überträgt eine Anordnung auf das heutige Netz. Neue Punkte kommen
// neben ihre Nachbarn.
func placed(n *catalog.Net, points map[string][2]float32) []layout.Point {
	pos := make([]layout.Point, len(n.Nodes))
	known := make([]bool, len(n.Nodes))
	far := 0.0
	for i, node := range n.Nodes {
		if p, ok := points[node.Key]; ok {
			pos[i], known[i] = layout.Point{X: float64(p[0]), Y: float64(p[1])}, true
			far = math.Max(far, math.Hypot(pos[i].X, pos[i].Y))
		}
	}
	sum, count := make([]layout.Point, len(pos)), make([]float64, len(pos))
	near := func(a, b int32) {
		if !known[a] && known[b] {
			sum[a].X += pos[b].X
			sum[a].Y += pos[b].Y
			count[a]++
		}
	}
	for _, e := range n.Edges {
		near(e.From, e.To)
		near(e.To, e.From)
	}
	for i := range pos {
		if known[i] {
			continue
		}
		a := float64(i) * 2.4
		if count[i] > 0 {
			pos[i] = layout.Point{X: sum[i].X/count[i] + 45*math.Cos(a), Y: sum[i].Y/count[i] + 45*math.Sin(a)}
		} else {
			pos[i] = layout.Point{X: (far + 60) * math.Cos(a), Y: (far + 60) * math.Sin(a)}
		}
	}
	return pos
}

// Map ist das globale Netz mit seiner Anordnung.
type Map struct {
	Net  *catalog.Net
	Pos  []layout.Point
	Turn int // steigt mit jeder neuen Anordnung
}

// Map liefert das heutige Netz in der vorbereiteten Anordnung. Nur beim
// allerersten Mal wartet es, bis sie fertig ist.
func (s *Service) Map(ctx context.Context) (Map, error) {
	select {
	case <-s.net.ready:
	case <-ctx.Done():
		return Map{}, ctx.Err()
	}
	n := s.Catalog().Net()
	s.net.mu.Lock()
	points, turn := s.net.state.Points, s.net.turn
	s.net.mu.Unlock()
	return Map{n, placed(n, points), turn}, nil
}

// ArrangeSection ordnet einen Ausschnitt des Netzes an.
func ArrangeSection(ctx context.Context, model string, p catalog.Section) ([]layout.Point, error) {
	pos, err := layout.Run(ctx, model, graph(len(p.Nodes), p.Edges, 0))
	for i := range pos { // hier steht unter jedem Punkt sein Name
		pos[i].X *= 1.6
		pos[i].Y *= 1.3
	}
	return pos, err
}
