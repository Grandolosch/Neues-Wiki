package web

import (
	"encoding/json"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/Grandolosch/Neues-Wiki/internal/versions"
	"github.com/Grandolosch/Neues-Wiki/internal/wiki"
)

type syncState struct {
	Mark    string
	Known   bool
	Write   bool
	Admin   bool
	Entries []wiki.Entry
}

func TestSync(t *testing.T) {
	s := newSite(t)
	key := func(who string) string {
		s.who = who
		w := s.do("POST", "/-/obsidian", form("name", "Laptop"))
		m := regexp.MustCompile(`Schlüssel<input type="text" readonly value="([^"]+)"`).FindStringSubmatch(w.Body.String())
		if m == nil || !strings.Contains(w.Body.String(), `href="obsidian://neues-wiki-abgleich?adresse=http%3A%2F%2Fexample.com&amp;schluessel=`+m[1]+`"`) {
			t.Fatal(w.Code, w.Body)
		}
		return m[1]
	}
	keys := map[string]string{"admin": key("admin"), "frei": key("frei"), "reg": key("reg")}
	s.who = "" // ab hier zählt nur der Schlüssel
	who := "admin"
	call := func(method, path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(body)
		return s.do(method, path, string(raw), "Authorization", "Bearer "+keys[who])
	}
	state := func(since string) (out syncState) {
		t.Helper()
		if err := json.Unmarshal(call("GET", "/-/api/abgleich?seit="+since, nil).Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	send := func(want string, list ...wiki.Incoming) []wiki.Outcome {
		t.Helper()
		var out []wiki.Outcome
		w := call("POST", "/-/api/abgleich", list)
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err, w.Body)
		}
		got := ""
		for _, o := range out {
			got += o.State + " "
		}
		if strings.TrimSpace(got) != want {
			t.Errorf("%s statt %s: %+v", got, want, out)
		}
		return out
	}
	text := func(s string) *string { return &s }
	entry := func(path string) wiki.Entry {
		for _, e := range state("").Entries {
			if e.Path == path {
				return e
			}
		}
		return wiki.Entry{}
	}

	// Anhang und Seite kommen zusammen, der Anhang zuerst in der Liste.
	var up struct{ Hash string }
	_ = json.Unmarshal(s.do("POST", "/-/api/abgleich/datei", "\x89PNG", "Authorization", "Bearer "+keys["admin"]).Body.Bytes(), &up)
	send("done done refused refused refused",
		wiki.Incoming{Path: "Ada.dateien/bild.png", Hash: up.Hash},
		wiki.Incoming{Path: "Ada.md", Text: text("---\ntags: [a]\n---\neins\r\nzwei\ndrei\n")},
		wiki.Incoming{Path: "Niemand.dateien/bild.png", Hash: up.Hash},
		wiki.Incoming{Path: "Ada.dateien/tief/bild.png", Hash: up.Hash},
		wiki.Incoming{Path: "Kaputt.md", Text: text("---\na: [\n---\n")})
	ada, pic := entry("Ada.md"), entry("Ada.dateien/bild.png")
	if ada.Hash != versions.Hash([]byte("---\ntags: [a]\n---\neins\nzwei\ndrei\n")) || pic.Hash != up.Hash || pic.Size != 4 {
		t.Fatal(ada, pic)
	}
	if _, ok := s.svc.Category("tags"); ok {
		t.Error("eine Kategorie ist von selbst entstanden")
	}
	if w := call("GET", "/-/api/abgleich/datei/"+itoa(pic.ID), nil); w.Body.String() != "\x89PNG" {
		t.Error(w)
	}
	st := state("")
	if st.Known || !st.Write || len(st.Entries) != 2 {
		t.Error(st)
	}
	if next := state(st.Mark); !next.Known || next.Entries != nil {
		t.Error(next)
	}
	if other := state("1-" + strings.Repeat("a", 64)); other.Known || other.Entries == nil {
		t.Error(other)
	}

	// Hier und dort geändert: an verschiedenen Stellen geht beides, an
	// derselben gewinnt das Wiki, und das Gerät erfährt davon.
	s.save("Ada", "---\ntags: [a]\n---\nEINS\nzwei\ndrei\n")
	out := send("merged", wiki.Incoming{ID: ada.ID, Path: "Ada.md", From: "Ada.md", Base: ada.Hash, Text: text("---\ntags: [a]\n---\neins\nzwei\nDREI\n")})
	if got, _ := s.svc.Text(out[0].Hash); got != "---\ntags: [a]\n---\nEINS\nzwei\nDREI\n" {
		t.Error(got)
	}
	out = send("conflict", wiki.Incoming{ID: ada.ID, Path: "Ada.md", From: "Ada.md", Base: ada.Hash, Text: text("anders\n")})
	if out[0].Hash != entry("Ada.md").Hash {
		t.Error(out)
	}
	send("conflict", wiki.Incoming{ID: ada.ID, From: "Ada.md", Base: ada.Hash, Delete: true})
	// Eine Prüfsumme, die nicht zu dieser Seite gehört, verrät nichts.
	send("conflict", wiki.Incoming{ID: ada.ID, Path: "Ada.md", From: "Ada.md", Base: strings.Repeat("0", 64), Text: text("anders\n")})

	// Namen tauschen, umbenennen und löschen in einem Zug.
	send("done", wiki.Incoming{Path: "Bob.md", Text: text("Bob\n")})
	bob := entry("Bob.md")
	send("done done", wiki.Incoming{ID: ada.ID, Path: "Bob.md", From: "Ada.md"}, wiki.Incoming{ID: bob.ID, Path: "Ada.md", From: "Bob.md"})
	if entry("Bob.dateien/bild.png").ID != pic.ID || entry("Ada.md").ID != bob.ID {
		t.Error(state("").Entries)
	}
	send("refused done", wiki.Incoming{ID: ada.ID, Path: "Ada.md", From: "Bob.md"}, wiki.Incoming{ID: bob.ID, Path: "Ada.md", From: "Ada.md", Base: bob.Hash, Text: text("Bob 2\n")})
	send("done done", wiki.Incoming{ID: ada.ID, From: "Bob.md", Base: entry("Bob.md").Hash, Delete: true}, wiki.Incoming{ID: pic.ID, From: "Bob.dateien/bild.png", Base: pic.Hash, Delete: true})
	if n := len(state("").Entries); n != 1 {
		t.Error(n)
	}
	// Dort weiter bearbeitet: Die gelöschte Seite kehrt mit ihrem Verlauf zurück.
	if out := send("done", wiki.Incoming{ID: ada.ID, Path: "Bob.md", From: "Bob.md", Base: "x", Text: text("Bin noch da\n")}); out[0].ID != ada.ID {
		t.Error(out)
	}

	// Rechte
	who = "frei"
	if st := state(""); !st.Write || st.Admin {
		t.Error(st)
	}
	send("refused refused refused refused done",
		wiki.Incoming{ID: ada.ID, From: "Bob.md", Base: entry("Bob.md").Hash, Delete: true},
		wiki.Incoming{ID: ada.ID, Path: "Neu.md", From: "Bob.md"},
		wiki.Incoming{Path: "_wiki/X.md", Text: text("a")},
		wiki.Incoming{Path: "Tags.md", Text: text("---\nunbekannt: a\n---\n")},
		wiki.Incoming{Path: "Carl.md", Text: text("Carl")})
	who = "reg"
	if st := state(""); st.Write || len(st.Entries) == 0 {
		t.Error(st)
	}
	if w := call("POST", "/-/api/abgleich", []wiki.Incoming{}); w.Code != 403 {
		t.Error(w.Code)
	}
	// Der Schlüssel öffnet nur den Abgleich, und nach dem Entfernen nichts.
	who = "admin"
	if w := call("GET", "/-/einstellungen", nil); w.Code == 200 {
		t.Error("Schlüssel gilt für das ganze Wiki")
	}
	s.who = "admin"
	s.expect("/-/obsidian", 200, "Laptop", "!"+keys["admin"])
	s.do("POST", "/-/obsidian", form("entfernen", "1"))
	s.who = ""
	if w := call("GET", "/-/api/abgleich", nil); w.Code != 401 {
		t.Error(w.Code)
	}
}
