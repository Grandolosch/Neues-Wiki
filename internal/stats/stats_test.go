package stats

import (
	"context"
	"testing"
	"time"

	"github.com/Grandolosch/Neues-Wiki/internal/store/storetest"
)

func TestCounting(t *testing.T) {
	ctx := context.Background()
	db := storetest.Open(t)
	s := New(db.Pool(), time.UTC)
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	load := Load{Connect: 5, Server: 20, Transfer: 5, Build: 70, Total: 100}

	see := func(visitor string, signedIn bool, page int64, l Load) {
		s.Count(View{Visitor: visitor, Addr: visitor, SignedIn: signedIn, PageID: page, Area: "Seiten", Path: "/x", Counted: true, Load: l})
	}
	see("a", false, 1, load)
	see("a", false, 1, load)
	see("a", false, 2, Load{Total: 1500, Build: 1500})
	see("7", true, 1, load)
	see("7", true, 1, Load{Total: -1}) // zählt als Aufruf, nicht als Messung
	s.Count(View{Visitor: "7", Addr: "7", SignedIn: true, Area: "Konto und Verwaltung", Load: load})
	s.Request(false, false)
	s.Request(false, true)
	s.Request(true, false)
	if err := s.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	see("a", false, 1, load) // derselbe Besucher nach dem Speichern
	now = now.AddDate(0, 0, 1)
	see("a", false, 1, load) // am nächsten Tag ist er wieder neu

	r := s.Last(3)
	days, err := s.Days(ctx, r)
	if err != nil || len(days) != 3 {
		t.Fatal(days, err)
	}
	if d := days[0]; d.AllViews() != 0 || d.Loads != 0 {
		t.Errorf("leerer Tag: %+v", d)
	}
	if d := days[1]; d.Views != 4 || d.SignedInViews != 2 || d.Visitors != 1 || d.SignedInVisitors != 1 || d.Requests != 2 || d.Bots != 1 || d.Errors != 1 || d.Loads != 6 || d.Typical != 100 || d.QuickShare != 83 {
		t.Errorf("%+v", d)
	}
	if d := days[2]; d.Views != 1 || d.Visitors != 1 {
		t.Errorf("%+v", d)
	}

	all, total, err := s.Pages(ctx, r, "", 10, 0)
	if err != nil || total != 2 || all[0] != (PageViews{1, 4, 2}) || all[1] != (PageViews{2, 1, 0}) {
		t.Error(all, total, err)
	}
	if list, total, err := s.Pages(ctx, r, "angemeldet", 10, 0); err != nil || total != 1 || list[0].SignedIn != 2 {
		t.Error(list, total, err)
	}
	areas, err := s.Areas(ctx, r)
	if err != nil || len(areas) != 3 || areas[0].Name != "" || areas[0].Loads != 7 || areas[1].Name != "Seiten" {
		t.Errorf("%+v %v", areas, err)
	}
	slow, err := s.SlowLoads(ctx, r, 10)
	if err != nil || len(slow) != 1 || slow[0].Build != 1500 || slow[0].SignedIn {
		t.Errorf("%+v %v", slow, err)
	}
	if n, err := s.DatabaseSize(ctx); err != nil || n < 1000 {
		t.Error(n, err)
	}
}

// Eine Leitung, die ständig meldet, verfälscht die Statistik nicht.
func TestLimit(t *testing.T) {
	s := New(nil, time.UTC)
	for range 10 * perMinute {
		s.Count(View{Visitor: "x", Addr: "x", Counted: true})
	}
	if n := s.views[dayKey{s.day, false}]; n != perMinute {
		t.Error(n)
	}
}

func TestBots(t *testing.T) {
	for agent, want := range map[string]bool{
		"": true,
		"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)": true,
		"Mozilla/5.0 (compatible; bingbot/2.0)":                                    true,
		"curl/8.5.0":                                                               true,
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36":                    false,
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile Safari/604": false,
		"Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0":                                                         false,
	} {
		if Bot(agent) != want {
			t.Error(agent)
		}
	}
}
