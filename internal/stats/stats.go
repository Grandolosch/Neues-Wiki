// Package stats zählt Aufrufe, Besucher und Ladezeiten, ohne festzuhalten,
// wer etwas gelesen hat.
package stats

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	flushEvery   = 30 * time.Second
	keepLoads    = 90      // Tage
	keepPages    = 400     // Tage
	loadsPerDay  = 5000    // mehr Messungen ändern das Ergebnis nicht
	maxVisitors  = 200_000 // je Tag, begrenzt den Speicher
	perMinute    = 120     // so viele Aufrufe zählt ein Anschluss höchstens
	Slow         = 1000    // Millisekunden
	Quick        = 400
	longestLoad  = 120_000
	longestQueue = 2000
)

// View ist ein Aufruf, wie ihn der Browser nach dem Laden meldet.
type View struct {
	Visitor  string // Konto oder Anschluss mit Browser, wird sofort verschlüsselt
	Addr     string
	SignedIn bool
	PageID   int64  // 0, wenn es keine Seite des Wikis ist
	Area     string // Bereich des Wikis
	Path     string
	Counted  bool // zählt als Seitenaufruf
	Load     Load
}

// Load sind die Arbeitsschritte beim Laden in Millisekunden.
type Load struct{ Connect, Server, Transfer, Build, Total int }

func (l Load) valid() bool {
	for _, n := range []int{l.Connect, l.Server, l.Transfer, l.Build} {
		if n < 0 || n > longestLoad {
			return false
		}
	}
	return l.Total > 0 && l.Total <= longestLoad
}

type pageKey struct {
	day      string
	signedIn bool
	page     int64
}

type dayKey struct {
	day      string
	signedIn bool
}

type traffic struct{ browsers, bots, errors int64 }

type measured struct {
	at       time.Time
	day      string
	signedIn bool
	area     string
	path     string
	Load
}

// Service sammelt im Arbeitsspeicher und schreibt alle halbe Minute.
type Service struct {
	pool *pgxpool.Pool
	loc  *time.Location
	now  func() time.Time

	mu       sync.Mutex
	day      string
	salt     []byte // nur im Arbeitsspeicher und jeden Tag neu
	seen     map[[8]byte]bool
	loads    int // Messungen an diesem Tag
	minute   int64
	recent   map[string]int
	views    map[dayKey]int64
	visitors map[dayKey]int64
	pages    map[pageKey]int64
	traffic  map[string]*traffic
	queue    []measured
}

// New legt den Zähler an.
func New(pool *pgxpool.Pool, loc *time.Location) *Service {
	s := &Service{pool: pool, loc: loc, now: time.Now, traffic: map[string]*traffic{}}
	s.reset()
	return s
}

func (s *Service) reset() {
	s.views, s.visitors, s.pages, s.traffic, s.queue = map[dayKey]int64{}, map[dayKey]int64{}, map[pageKey]int64{}, map[string]*traffic{}, nil
}

// today stellt fest, ob ein neuer Tag begonnen hat. Dann ist niemand vom
// Vortag mehr wiederzuerkennen.
func (s *Service) today() string {
	day := s.now().In(s.loc).Format(time.DateOnly)
	if day != s.day {
		s.day, s.loads, s.seen = day, 0, map[[8]byte]bool{}
		s.salt = make([]byte, 32)
		_, _ = rand.Read(s.salt)
	}
	return day
}

// Count zählt einen Aufruf.
func (s *Service) Count(v View) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if m := now.Unix() / 60; m != s.minute {
		s.minute, s.recent = m, map[string]int{}
	}
	if s.recent[v.Addr]++; s.recent[v.Addr] > perMinute {
		return
	}
	day := s.today()
	key := dayKey{day, v.SignedIn}
	if v.Counted {
		h := sha256.New()
		h.Write(s.salt)
		fmt.Fprintf(h, "%t|%s", v.SignedIn, v.Visitor)
		id := [8]byte(h.Sum(nil))
		if !s.seen[id] && len(s.seen) < maxVisitors {
			s.seen[id] = true
			s.visitors[key]++
		}
		s.views[key]++
		if v.PageID != 0 {
			s.pages[pageKey{day, v.SignedIn, v.PageID}]++
		}
	}
	if v.Load.valid() && s.loads < loadsPerDay && len(s.queue) < longestQueue {
		s.loads++
		s.queue = append(s.queue, measured{now, day, v.SignedIn, v.Area, v.Path, v.Load})
	}
}

// Request zählt einen Abruf auf der Seite des Servers.
func (s *Service) Request(bot, failed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	day := s.today()
	t := s.traffic[day]
	if t == nil {
		t = &traffic{}
		s.traffic[day] = t
	}
	if bot {
		t.bots++
	} else {
		t.browsers++
	}
	if failed {
		t.errors++
	}
}

var bots = regexp.MustCompile(`(?i)bot\b|bot[/;_-]|crawl|spider|slurp|preview|monitor|uptime|headless|lighthouse|curl/|wget/|python|java/|go-http|okhttp|libwww|scrapy|httpclient|axios|node-fetch|facebookexternalhit|feedfetcher|rss|archiver|scan|chatgpt|perplexity|claude`)

// Bot erkennt bekannte automatische Abrufe am Namen, den sie angeben.
func Bot(agent string) bool {
	return strings.TrimSpace(agent) == "" || bots.MatchString(agent)
}

// Run schreibt regelmäßig und räumt alte Einträge weg, zuletzt beim Beenden.
func (s *Service) Run(ctx context.Context) {
	cleaned := ""
	for {
		stop := false
		select {
		case <-ctx.Done():
			stop = true
		case <-time.After(flushEvery):
		}
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		if err := s.Flush(work); err != nil {
			slog.Warn("Statistik nicht gespeichert", "fehler", err)
		}
		if day := s.now().In(s.loc).Format(time.DateOnly); day != cleaned && !stop {
			if err := s.clean(work); err != nil {
				slog.Warn("Alte Statistik nicht aufgeräumt", "fehler", err)
			}
			cleaned = day
		}
		cancel()
		if stop {
			return
		}
	}
}

func (s *Service) clean(ctx context.Context) error {
	now := s.now().In(s.loc)
	_, err1 := s.pool.Exec(ctx, `DELETE FROM stat_loads WHERE day < $1`, now.AddDate(0, 0, -keepLoads))
	_, err2 := s.pool.Exec(ctx, `DELETE FROM stat_pages WHERE day < $1`, now.AddDate(0, 0, -keepPages))
	return errors.Join(err1, err2)
}

// Flush überträgt alles Gezählte in die Datenbank.
func (s *Service) Flush(ctx context.Context) error {
	s.mu.Lock()
	views, visitors, pages, requests, queue := s.views, s.visitors, s.pages, s.traffic, s.queue
	s.reset()
	s.mu.Unlock()
	b := &pgx.Batch{}
	for k, n := range views {
		b.Queue(`INSERT INTO stat_days VALUES ($1, $2, $3, $4) ON CONFLICT (day, signed_in)
			DO UPDATE SET views = stat_days.views + excluded.views, visitors = stat_days.visitors + excluded.visitors`, k.day, k.signedIn, n, visitors[k])
	}
	for k, n := range pages {
		b.Queue(`INSERT INTO stat_pages VALUES ($1, $2, $3, $4) ON CONFLICT (day, signed_in, page_id)
			DO UPDATE SET views = stat_pages.views + excluded.views`, k.day, k.signedIn, k.page, n)
	}
	for day, t := range requests {
		b.Queue(`INSERT INTO stat_traffic VALUES ($1, $2, $3, $4) ON CONFLICT (day) DO UPDATE SET browsers = stat_traffic.browsers + excluded.browsers,
			bots = stat_traffic.bots + excluded.bots, errors = stat_traffic.errors + excluded.errors`, day, t.browsers, t.bots, t.errors)
	}
	for _, m := range queue {
		b.Queue(`INSERT INTO stat_loads VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			m.at, m.day, m.signedIn, m.area, m.path, m.Connect, m.Server, m.Transfer, m.Build, m.Total)
	}
	if b.Len() == 0 {
		return nil
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return tx.SendBatch(ctx, b).Close() })
}
