package markup

import (
	"strings"
	"testing"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

func render(t *testing.T, src string) Result {
	t.Helper()
	res := pages.NewResolver([]string{"Ada Lovelace", "Quellen/Brief 1", "Quellen/Doppelt", "Fälle/Doppelt", "_wiki/Impressum"})
	out, err := New(true).Render([]byte(src), res)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRender(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"Link", "[[Ada Lovelace]]", `<a href="/Ada%20Lovelace">Ada Lovelace</a>`},
		{"Link mit Text", "[[Ada Lovelace|sie]]", `<a href="/Ada%20Lovelace">sie</a>`},
		{"Groß und klein", "[[ada lovelace]]", `<a href="/Ada%20Lovelace">ada lovelace</a>`},
		{"Ordner darf fehlen", "[[Brief 1]]", `<a href="/Quellen/Brief%201">Brief 1</a>`},
		{"Mehrdeutig", "[[Doppelt]]", `<a href="/Doppelt" class="fehlt" title="Seite noch nicht vorhanden">Doppelt</a>`},
		{"Fehlt", "[[Niemand]]", `class="fehlt"`},
		{"Abschnitt", "[[Ada Lovelace#Frühe Jahre]]", `<a href="/Ada%20Lovelace#fr%C3%BChe-jahre">`},
		{"Gleiche Seite", "[[#Frühe Jahre]]", `<a href="#fr%C3%BChe-jahre">Frühe Jahre</a>`},
		{"In Tabelle", "|a|\n|-|\n|[[Ada Lovelace\\|sie]]|", `<td><a href="/Ada%20Lovelace">sie</a></td>`},
		{"Kein Link im Code", "`[[Ada Lovelace]]`", `<code>[[Ada Lovelace]]</code>`},
		{"Weblink bleibt", "[x](https://example.org)", `<a href="https://example.org" target="_blank" rel="noopener">x</a>`},
		{"Markiert", "ein ==Wort== hier", `<mark>Wort</mark>`},
		{"Gleichheitszeichen", "a == b", `a == b`},
		{"Durchgestrichen", "~~weg~~", `<del>weg</del>`},
		{"Aufgabe", "- [x] fertig", `type="checkbox"`},
		{"Ausrichtung", "|a|\n|-:|\n|1|", `<td align="right">1</td>`},
		{"Umlaut im Sprungziel", "## Über uns", `<h2 id="über-uns">Über uns</h2>`},
		{"Kopf fehlt im Text", "---\nOrt: Rom\n---\nText", `<p>Text</p>`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := render(t, c.src).HTML; !strings.Contains(got, c.want) {
				t.Errorf("erwartet %q in\n%s", c.want, got)
			}
		})
	}
}

func TestDangerousHTMLIsRemoved(t *testing.T) {
	for _, src := range []string{
		"<script>alert(1)</script>", `<img src=x onerror="alert(1)">`, "[x](javascript:alert(1))",
		`<a href="javascript:alert(1)">x</a>`, `<iframe src="https://example.org"></iframe>`,
		`<p style="position:fixed">x</p>`, `[[x|<script>alert(1)</script>]]`, `[["onmouseover="alert(1)]]`,
	} {
		got := render(t, src).HTML
		for _, bad := range []string{"<script", "<img src=\"x\" onerror", "javascript:", "<iframe", "style=", `"onmouse`} {
			if strings.Contains(got, bad) {
				t.Errorf("%s: enthält %q: %s", src, bad, got)
			}
		}
	}
}

func TestHeadingsAndLinks(t *testing.T) {
	r := render(t, "Erster *Satz* mit [[Ada Lovelace|ihr]].\n\n## A\n\n## A\n\n[[ada lovelace]] [[Neu]]")
	if len(r.Headings) != 2 || r.Headings[0].ID != "a" || r.Headings[1].ID != "a-2" {
		t.Errorf("Überschriften: %+v", r.Headings)
	}
	if len(r.Links) != 2 || r.Links[0].Resolved != "Ada Lovelace" || r.Links[1].Resolved != "Neu" {
		t.Errorf("Links: %+v", r.Links)
	}
	if r.Description != "Erster Satz mit ihr." {
		t.Errorf("Beschreibung: %q", r.Description)
	}
}

func TestRewriteLinks(t *testing.T) {
	src := "---\nx: '[[Alt]]'\n---\n[[Alt]] und [[ alt |Text]], [[Alt#Teil]], `[[Alt]]`\n\n" +
		"> - [[Alt]]\n>   [[Alt]]\n\n1.\t[[Alt]]\n\n\t[[Alt]]\n\n| a |\n|---|\n| ä [[Alt\\|b]] |\n\n```\n[[Alt]]\n```\n\n## [[Alt]]\n\n    [[Alt]]\n\n[[Anders]]\r\n[[Alt]]\r\n"
	want := "---\nx: '[[Alt]]'\n---\n[[Neu/X]] und [[Neu/X|Text]], [[Neu/X#Teil]], `[[Alt]]`\n\n" +
		"> - [[Neu/X]]\n>   [[Neu/X]]\n\n1.\t[[Neu/X]]\n\n\t[[Neu/X]]\n\n| a |\n|---|\n| ä [[Neu/X\\|b]] |\n\n```\n[[Alt]]\n```\n\n## [[Neu/X]]\n\n    [[Alt]]\n\n[[Anders]]\r\n[[Neu/X]]\r\n"
	got := string(New(true).RewriteLinks([]byte(src), func(target string) (string, bool) {
		return "Neu/X", pages.Key(target) == "alt"
	}))
	if got != want {
		t.Errorf("bekommen:\n%q\nerwartet:\n%q", got, want)
	}
}
