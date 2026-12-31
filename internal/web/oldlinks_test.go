package web

import (
	"net/url"
	"testing"
)

func TestOldAddresses(t *testing.T) {
	s := newSite(t)
	s.save("Tycho Brahe", "---\nBeteiligung: A\nBeruf: Astronom\n---\nText")
	s.save("Quellen/Brief", "Text")
	s.who = ""
	for from, to := range map[string]string{
		"/-/index":           "/-/alle/1",
		"/-/quellen":         "/-/alle/2",
		"/-/changelog/ab12f": "/-/aenderungen",
		"/-/login?next=/X":   "/-/anmelden?weiter=%2FX",
		"/-/login?next=" + url.QueryEscape("https://boese.example/"): "/-/anmelden?weiter=%2F",
		"/-/search?query=a+b":                    "/-/suche?q=a+b",
		"/-/person-backlinks?person=Tycho+Brahe": "/-/verweise/Tycho%20Brahe",
		"/-/graph?person=brief&embedded=1":       "/-/netz/Quellen/Brief",
		"/Tycho%20Brahe/history":                 "/-/verlauf/Tycho%20Brahe",
		"/Quellen/Brief/blame":                   "/-/herkunft/Quellen/Brief",
		"/Tycho%20Brahe?revision=ab12f3":         "/-/verlauf/Tycho%20Brahe",
	} {
		if w := s.do("GET", from, ""); w.Code != 302 || w.Header().Get("Location") != to {
			t.Errorf("%s: %d %s statt %s", from, w.Code, w.Header().Get("Location"), to)
		}
	}
	s.expect("/-/gibt-es-nicht", 404)
	s.expect("/Niemand/history", 404)
	s.who = "admin"
	s.save("Tycho Brahe/history", "Eine echte Seite")
	s.expect("/Tycho%20Brahe/history", 200, "Eine echte Seite")
}
