// Package geo fragt einen geografischen Suchdienst nach Orten.
package geo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Source nennt, woher die Ortsdaten stammen. Die Lizenz verlangt das.
const Source = "© OpenStreetMap-Mitwirkende"

// Place ist ein gefundener Ort.
type Place struct {
	Name     string // vollständige Bezeichnung
	Lat, Lon float64
	Regions  []string // Bundesland, Staat und Ähnliches, die kleinste zuerst
}

// Service spricht mit einem Dienst nach Art von Nominatim.
type Service struct {
	base   string
	client *http.Client
	mu     sync.Mutex // der öffentliche Dienst erlaubt eine Anfrage je Sekunde
	last   time.Time
	cache  map[string][]Place
	pause  time.Duration
}

// New legt den Zugang an. Ohne Adresse ist die Suche ausgeschaltet.
func New(base string) *Service {
	return &Service{
		base: strings.TrimSuffix(base, "/"), pause: time.Second, cache: map[string][]Place{},
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

// Host ist der Name des Dienstes oder leer, wenn die Suche aus ist.
func (s *Service) Host() string {
	if u, err := url.Parse(s.base); err == nil {
		return u.Host
	}
	return ""
}

// ErrUnreachable steht für jeden Fehler des fremden Dienstes.
var ErrUnreachable = errors.New("der geografische Suchdienst antwortet nicht")

// Search sucht Orte. Übertragen wird nur der eingegebene Name.
func (s *Service) Search(ctx context.Context, name string) ([]Place, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || s.base == "" {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := strings.ToLower(name)
	if list, ok := s.cache[key]; ok {
		return list, nil
	}
	select {
	case <-time.After(s.pause - time.Since(s.last)):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { s.last = time.Now() }()
	q := url.Values{"q": {name}, "format": {"jsonv2"}, "addressdetails": {"1"}, "limit": {"6"}, "accept-language": {"de"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+"/search?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Neues-Wiki (selbst betriebenes Wiki, Ortssuche von Hand)")
	res, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w (Status %d)", ErrUnreachable, res.StatusCode)
	}
	var raw []struct {
		Lat, Lon string
		Name     string            `json:"display_name"`
		Address  map[string]string `json:"address"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&raw); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	var out []Place
	for _, r := range raw {
		lat, err1 := strconv.ParseFloat(r.Lat, 64)
		lon, err2 := strconv.ParseFloat(r.Lon, 64)
		if err1 != nil || err2 != nil || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
			continue
		}
		p := Place{Name: r.Name, Lat: lat, Lon: lon}
		for _, k := range []string{"region", "state", "country"} {
			if v := r.Address[k]; v != "" {
				p.Regions = append(p.Regions, v)
			}
		}
		out = append(out, p)
	}
	if len(s.cache) > 1000 {
		clear(s.cache)
	}
	s.cache[key] = out
	return out, nil
}
