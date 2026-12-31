package web

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"runtime"
	"strconv"
	"strings"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/stats"
)

// areas ordnet Adressen einem Bereich zu. Der erste passende Anfang gilt.
var areas = []struct {
	prefix, name string
	counted      bool // zählt als Seitenaufruf
}{
	{"/-/alle/", "Verzeichnis", true},
	{"/-/netz", "Netze", true},
	{"/-/legende", "Legende", true},
	{"/-/suche", "Suche", true},
	{"/-/aenderung", "Versionen", true},
	{"/-/verlauf/", "Versionen", true},
	{"/-/vergleich/", "Versionen", true},
	{"/-/version/", "Versionen", true},
	{"/-/herkunft/", "Versionen", true},
	{"/-/quelltext/", "Versionen", true},
	{"/-/verweise/", "Verlinkungen", true},
	{"/-/verlinkt/", "Verlinkungen", true},
	{"/-/anhaenge/", "Anhänge", true},
	{"/-/anhang/", "Anhänge", true},
	{"/-/kommentare/", "Kommentare", true},
	{"/-/hilfe", "Hilfe", true},
	{"/-/bearbeiten/", "Bearbeiten", false},
	{"/-/neu", "Bearbeiten", false},
	{"/-/", "Konto und Verwaltung", false},
}

const maxBeacon = 4 << 10

// countView nimmt entgegen, was der Browser nach dem Laden meldet. So zählen
// nur Seiten, die jemand wirklich vor sich hatte, keine vorab geladenen.
func (s *Server) countView(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
	var in struct {
		Path string
		stats.Load
	}
	agent := r.UserAgent()
	if stats.Bot(agent) || json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBeacon)).Decode(&in) != nil || !strings.HasPrefix(in.Path, "/") {
		return
	}
	who, addr := session(r), s.clientAddr(r)
	v := stats.View{Addr: addr, SignedIn: who.ID != 0, Load: in.Load, Visitor: addr + "|" + agent}
	if who.ID != 0 {
		v.Visitor = strconv.FormatInt(who.ID, 10)
	}
	if !strings.HasPrefix(in.Path, "/-/") {
		path := pages.Clean(in.Path)
		if path == "" {
			path = s.cfg().StartPage
		}
		p := s.wiki.Catalog().Find(path)
		if p == nil {
			return // fehlende Seiten und Ordner zählen nicht
		}
		v.PageID, v.Path, v.Area, v.Counted = p.ID, s.pageURL(p.Path), "Seiten", true
		s.stats.Count(v)
		return
	}
	for _, a := range areas {
		if strings.HasPrefix(in.Path, a.prefix) {
			// Die Adresse bleibt nur, wo sie keine persönliche Angabe enthalten kann.
			v.Area, v.Counted = a.name, a.counted
			if a.counted && len(in.Path) < 1000 {
				v.Path = pages.URL(pages.Clean(in.Path))
			}
			break
		}
	}
	s.stats.Count(v)
}

// watched zählt Abrufe und Fehler. Dateien der Oberfläche und die Prüfung,
// ob das Wiki läuft, bleiben außen vor.
func (s *Server) watched(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.HasPrefix(p, assetPrefix) || p == "/-/gesund" || p == "/-/api/aufruf" {
			next.ServeHTTP(w, r)
			return
		}
		rec := &recorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if failed := rec.status >= 500; failed || r.Method == http.MethodGet && !strings.HasPrefix(p, "/-/api/") && !strings.HasPrefix(p, "/-/datei/") && !strings.HasPrefix(p, "/-/bild/") && !strings.HasPrefix(p, "/-/eigen/") {
			s.stats.Request(stats.Bot(r.UserAgent()), failed)
		}
	})
}

type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// Unwrap lässt http.ResponseController an die eigentliche Verbindung.
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

type readPage struct {
	Title, URL                 string
	Views, Anonymous, SignedIn int64
}

func (s *Server) readPages(list []stats.PageViews, only string) []readPage {
	out := make([]readPage, len(list))
	for i, p := range list {
		o := readPage{Title: "Gelöschte Seite", Anonymous: p.Anonymous, SignedIn: p.SignedIn, Views: p.Anonymous + p.SignedIn}
		switch only {
		case "anonym":
			o.Views = p.Anonymous
		case "angemeldet":
			o.Views = p.SignedIn
		}
		if path, live := s.wiki.Versions.PagePath(p.PageID); live {
			o.Title, o.URL = path, s.pageURL(path)
		} else if path != "" {
			o.Title = path + " (gelöscht)"
		}
		out[i] = o
	}
	return out
}

const (
	topPages   = 15
	readOnPage = 100
	slowShown  = 50
)

var statParts = []struct{ key, title string }{{"", "Übersicht"}, {"seiten", "Gelesene Seiten"}, {"ladezeiten", "Ladezeiten"}, {"betrieb", "Betrieb"}}

func (s *Server) statistics(w http.ResponseWriter, r *http.Request) {
	ctx, part := r.Context(), r.PathValue("teil")
	days, _ := strconv.Atoi(r.URL.Query().Get("tage"))
	if days != 7 && days != 90 && days != 365 {
		days = 30
	}
	v := s.newView(r, "Statistik")
	v.NoIndex = true
	data := map[string]any{"Days": days, "Part": part}
	var tabs []navItem
	known := false
	for _, p := range statParts {
		url := "/-/statistik"
		if p.key != "" {
			url += "/" + p.key
		}
		known = known || p.key == part
		tabs = append(tabs, navItem{Title: p.title, URL: fmt.Sprintf("%s?tage=%d", url, days), Current: p.key == part})
	}
	if !known {
		s.notFound(w, r, "")
		return
	}
	data["Tabs"] = tabs
	span := s.stats.Last(days)
	list, err := s.stats.Days(ctx, span)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var sum stats.Day
	for _, d := range list {
		sum.Views, sum.SignedInViews = sum.Views+d.Views, sum.SignedInViews+d.SignedInViews
		sum.Visitors, sum.SignedInVisitors = sum.Visitors+d.Visitors, sum.SignedInVisitors+d.SignedInVisitors
		sum.Requests, sum.Bots, sum.Errors = sum.Requests+d.Requests, sum.Bots+d.Bots, sum.Errors+d.Errors
	}
	data["List"], data["Sum"], data["Today"] = list, sum, list[len(list)-1]
	switch part {
	case "":
		data["Views"] = barChart(list, func(d stats.Day) []int64 { return []int64{d.SignedInViews, d.Views} }, "angemeldet", "anonym")
		data["Visitors"] = barChart(list, func(d stats.Day) []int64 { return []int64{d.SignedInVisitors, d.Visitors} }, "angemeldet", "anonym")
		for key, only := range map[string]string{"TopAnonymous": "anonym", "TopSignedIn": "angemeldet"} {
			top, _, err := s.stats.Pages(ctx, span, only, topPages, 0)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			data[key] = s.readPages(top, only)
		}
	case "seiten":
		page := pageNumber(r)
		all, total, err := s.stats.Pages(ctx, span, "", readOnPage, (page-1)*readOnPage)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		v.paginateBy(total, page, readOnPage)
		for _, link := range []*string{&v.Prev, &v.Next} {
			if *link != "" {
				*link += fmt.Sprintf("&tage=%d", days)
			}
		}
		data["Pages"] = s.readPages(all, "")
	case "ladezeiten":
		found, err := s.stats.Areas(ctx, span)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		slow, err := s.stats.SlowLoads(ctx, span, slowShown)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		data["Areas"], data["Slow"] = found, slow
		data["Chart"] = lineChart(list)
	case "betrieb":
		size, err := s.stats.DatabaseSize(ctx)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		data["Memory"], data["Database"] = int64(m.Sys-m.HeapReleased), size //nolint:gosec // weit unter der Grenze
		data["Traffic"] = barChart(list, func(d stats.Day) []int64 { return []int64{d.Requests, d.Bots} }, "Browser", "automatisch")
	}
	v.Data = data
	s.render(w, r, http.StatusOK, "statistik.html", v)
}

// Maße der Diagramme in Einheiten der Zeichenfläche.
const (
	chartWidth  = 900.0
	chartHeight = 200.0
	chartLeft   = 48.0
	chartBottom = 24.0
	chartTop    = 10.0
)

type chart struct {
	Width, Height float64
	Left, Base    float64
	Names         []string
	Bars          []chartBar
	Ticks         []chartTick
	Labels        []chartLabel
	Lines         []string // Pfade
	Dots          []chartDot
	Limit         float64 // Höhe der Bezugslinie, 0: keine
	Empty         bool
}

type chartBar struct {
	X, Width float64 // ganze Breite des Tages, für die Maus
	Title    string
	Parts    []string // Pfade der Abschnitte
}

type chartTick struct {
	Y     float64
	Label string
}

type chartLabel struct {
	X    float64
	Text string
}

type chartDot struct {
	X, Y   float64
	Series int
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// scale findet eine runde Obergrenze für die Achse.
func scale(most int64) (top int64, step int64) {
	if most < 4 {
		return 4, 1
	}
	raw := float64(most) / 4
	unit := math.Pow(10, math.Floor(math.Log10(raw)))
	for _, f := range []float64{1, 2, 5, 10} {
		if unit*f >= raw {
			step = int64(unit * f)
			break
		}
	}
	return (most + step - 1) / step * step, step
}

func newChart(list []stats.Day, most int64, names ...string) (*chart, func(int64) float64, float64) {
	c := &chart{Width: chartWidth, Height: chartHeight, Left: chartLeft, Base: chartHeight - chartBottom, Names: names, Empty: most == 0}
	top, step := scale(most)
	y := func(n int64) float64 { return round1(c.Base - float64(n)/float64(top)*(c.Base-chartTop)) }
	for n := int64(0); n <= top; n += step {
		c.Ticks = append(c.Ticks, chartTick{y(n), grouped(n)})
	}
	band := (chartWidth - chartLeft) / float64(len(list))
	every := max(1, (len(list)+7)/8)
	for i := len(list) - 1; i >= 0; i -= every {
		x := chartLeft + (float64(i)+.5)*band
		c.Labels = append(c.Labels, chartLabel{round1(min(x, chartWidth-18)), list[i].Day.Format("2.1.")})
	}
	return c, y, band
}

// barChart stapelt je Tag die Werte der Gruppen.
func barChart(list []stats.Day, values func(stats.Day) []int64, names ...string) *chart {
	var most int64
	for _, d := range list {
		var sum int64
		for _, n := range values(d) {
			sum += n
		}
		most = max(most, sum)
	}
	c, y, band := newChart(list, most, names...)
	width := min(24, max(1.2, band*.7))
	for i, d := range list {
		left := chartLeft + float64(i)*band
		b := chartBar{X: round1(left), Width: round1(band), Title: d.Day.Format("02.01.2006")}
		x := round1(left + (band-width)/2)
		vals := values(d)
		last := -1
		for j, n := range vals {
			b.Title += fmt.Sprintf("\n%s: %s", names[j], grouped(n))
			if n > 0 {
				last = j
			}
		}
		var below int64
		for j, n := range vals {
			path := ""
			if n > 0 {
				from, to := y(below), y(below+n)
				if below > 0 {
					from -= 2 // Lücke zwischen den Abschnitten
				}
				if from-to < 1 {
					from = to + 1
				}
				round := 0.0
				if j == last {
					round = min(4, width/2, from-to)
				}
				path = fmt.Sprintf("M%.1f %.1fV%.1fq0-%.1f %.1f-%.1fh%.1fq%.1f 0 %.1f %.1fV%.1fz", x, from, to+round, round, round, round, width-2*round, round, round, round, from)
			}
			b.Parts = append(b.Parts, path)
			below += n
		}
		c.Bars = append(c.Bars, b)
	}
	return c
}

// lineChart zeigt die typische und die langsame Ladezeit je Tag. Tage ohne
// Messung unterbrechen die Linie.
func lineChart(list []stats.Day) *chart {
	var most int64
	for _, d := range list {
		most = max(most, d.Slow)
	}
	if most > 0 {
		most = max(most, stats.Quick)
	}
	c, y, band := newChart(list, most, "typische Seite", "langsame Seite")
	c.Limit = y(stats.Quick)
	c.Lines = []string{"", ""}
	for i, d := range list {
		x := round1(chartLeft + (float64(i)+.5)*band)
		b := chartBar{X: round1(chartLeft + float64(i)*band), Width: round1(band), Title: d.Day.Format("02.01.2006") + "\nkeine Messung"}
		if d.Loads > 0 {
			b.Title = fmt.Sprintf("%s\ntypisch: %s ms\nlangsam: %s ms\nunter 400 ms: %d %%", d.Day.Format("02.01.2006"), grouped(d.Typical), grouped(d.Slow), d.QuickShare)
			for j, n := range []int64{d.Typical, d.Slow} {
				before, after := i > 0 && list[i-1].Loads > 0, i+1 < len(list) && list[i+1].Loads > 0
				if before {
					c.Lines[j] += fmt.Sprintf("L%.1f %.1f", x, y(n))
				} else {
					c.Lines[j] += fmt.Sprintf("M%.1f %.1f", x, y(n))
				}
				if !after {
					c.Dots = append(c.Dots, chartDot{x, y(n), j})
				}
			}
		}
		c.Bars = append(c.Bars, b)
	}
	return c
}

// grouped schreibt eine Zahl mit Punkten zwischen den Tausendern.
func grouped(n int64) string {
	if n < 0 {
		return "-" + grouped(-n)
	}
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}
