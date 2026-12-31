package markup

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

func render(t *testing.T, src string) Result {
	t.Helper()
	return renderWith(t, Options{ExternalNewTab: true}, src)
}

// world ist ein kleines Wiki mit einigen Anhängen.
type world struct{ Plain }

func (world) Files() []File {
	return []File{
		{Owner: 5, Name: "bild.png", Hash: "0123456789abcdef0123", Size: 2_345_678, Width: 2000, Height: 1000, Author: "Ada <b>", Comment: "neu"},
		{Owner: 5, Name: "klein.png", Hash: "aa", Width: 100, Height: 50},
		{Owner: 5, Name: "zwei worte.pdf", Hash: "bb"}, {Owner: 5, Name: "film.mp4", Hash: "cc"}, {Owner: 5, Name: "liste.csv", Hash: "dd"},
	}
}
func (w world) File(page, name string) (File, bool) {
	for _, f := range w.Files() {
		if f.Name == name && (page == "" || page == "Ada Lovelace") {
			return f, true
		}
	}
	return File{}, false
}
func (world) Children(string, bool) []Child {
	return []Child{{Path: "S/Alpha", Headings: []Heading{{2, "über-uns", "Über <uns>"}, {3, "x", "X"}}}, {Path: "S/Ärger"}, {Path: "S/Beta"}}
}
func (world) Content(File, int64) ([]byte, error) {
	return []byte("Name;Ort;Jahr\nK\xe4the;Köln <b>;1901\n\"a;b\";;\n"), nil
}

func renderWith(t *testing.T, opt Options, src string) Result {
	t.Helper()
	res := pages.NewResolver([]string{"Ada Lovelace", "Quellen/Brief 1", "Quellen/Doppelt", "Fälle/Doppelt", "_wiki/Impressum"}, false)
	out, err := New(opt).Render([]byte(src), world{Plain{res}})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

var placeID = regexp.MustCompile(` id="verweis-\d+"`)

func withoutPlaces(html string) string { return placeID.ReplaceAllString(html, "") }

func TestPlaces(t *testing.T) {
	got := render(t, "---\nOrt: Rom\n---\n[[Ada Lovelace]] und [[Niemand]]\n\n`[[Niemand]]` [[#hier]]\n\n- x\n- [[ada lovelace|sie]][^1]\n\n[^1]: [[Niemand]]\n")
	want := []Link{
		{"Ada Lovelace", "Ada Lovelace", []Place{{1, 4}, {3, 9}}},
		{"Niemand", "Niemand", []Place{{2, 4}, {4, 11}}},
	}
	if !reflect.DeepEqual(got.Links, want) {
		t.Errorf("%+v", got.Links)
	}
	for _, id := range []string{`id="verweis-1">Ada`, `id="verweis-3">sie`} {
		if !strings.Contains(got.HTML, id) {
			t.Errorf("%s fehlt in %s", id, got.HTML)
		}
	}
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
			if got := withoutPlaces(render(t, c.src).HTML); !strings.Contains(got, c.want) {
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
	got := string(New(Options{}).Rewrite([]byte(src), func(target string) (string, bool) {
		return "Neu/X", pages.Key(target) == "alt"
	}, nil))
	if got != want {
		t.Errorf("bekommen:\n%q\nerwartet:\n%q", got, want)
	}
}

func TestFormatting(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"Umbruch", "a\\\nb", "a<br>\nb"},
		{"Block", ":::info Gut <zu> wissen\nText **fett**\n:::\ndanach", `<div class="block info"><p class="blocktitel">Gut &lt;zu&gt; wissen</p><p>Text <strong>fett</strong></p>` + "\n</div>\n<p>danach</p>"},
		{"Block unterbricht Absatz", "vorher\n:::gefahr\nText\n:::", `<p>vorher</p>` + "\n" + `<div class="block gefahr">`},
		{"Blöcke verschachtelt", "::::info\n:::spoiler\ninnen\n:::\naußen\n::::\nfrei", "</div></details>\n<p>außen</p>\n</div>\n<p>frei</p>"},
		{"Blöcke gleich lang", ":::info\n:::warnung\ninnen\n:::\naußen\n:::\nfrei", "</div>\n<p>außen</p>\n</div>\n<p>frei</p>"},
		{"Code im Block", ":::info\n```\n:::\n```\n:::\nfrei", "<code>:::\n</code></pre>\n</div>\n<p>frei</p>"},
		{"Unbekannter Block", ":::quatsch\nText", "<p>:::quatsch\nText</p>"},
		{"Einklappen", ":::einklappen Mehr dazu\nText\n:::", `<details class="block einklappbar"><summary>Mehr dazu</summary><div><p>Text</p>`},
		{"Hinweisbox", "> [!TIPP]\n> Text", `<div class="block box tipp"><p class="blocktitel">Tipp</p><p>Text</p>`},
		{"Hinweisbox englisch, eigener Titel", "> [!NOTE] Achtung *jetzt*\n>\n> - a", `<div class="block box hinweis"><p class="blocktitel">Achtung *jetzt*</p><ul>`},
		{"Zitat bleibt", "> [!QUATSCH]\n> a", "<blockquote>"},
		{"Formel", "Es gilt $a<b$ hier", `gilt <span class="formel">a&lt;b</span> hier`},
		{"Keine Formel", "5 $ und 6 $ oder $5 bis $6", "<p>5 $ und 6 $ oder $5 bis $6</p>"},
		{"Formelblock", "$$\n\\frac{1}{2} *x*\n$$", `<div class="formel abgesetzt">\frac{1}{2} *x*</div>`},
		{"Formel abgesetzt im Text", "a $$x$$ b", `<span class="formel abgesetzt">x</span>`},
		{"Diagramm", "```mermaid\nA-->B\n```", `<pre class="diagramm">A--&gt;B` + "\n</pre>"},
		{"Code in Farbe", "```go\nfunc main() {} // <x>\n```", `<span class="c-w">func</span> <span class="c-n">main</span>() {} <span class="c-k">// &lt;x&gt;`},
		{"Zeilennummern", "```go zeilen=9\na\nb\n```", `<pre class="zeilen"><code><span data-nr="9">a` + "\n" + `</span><span data-nr="10">b`},
		{"Nur Zeilennummern", "``` zeilen\na\n```", `<span data-nr="1">a</span>`},
		{"Abkürzung", "Die HTML und HTMLX.\n\n*[HTML]: Hypertext \"M\"", `Die <abbr title="Hypertext &#34;M&#34;">HTML</abbr> und HTMLX.`},
		{"Fußnote", "A[^x] B[^x]\n\n[^x]: eins\n\n    zwei", `<sup class="beleg" id="fussnote-stelle-1-2"><a href="#fussnote-1" role="doc-noteref">1</a></sup>`},
		{"Fußnote mehrere Absätze", "A[^x] B[^x]\n\n[^x]: eins\n\n    zwei", "<li id=\"fussnote-1\"><p>eins</p>\n<p>zwei"},
		{"Fußnote zurück", "A[^x] B[^x]\n\n[^x]: eins", `href="#fussnote-stelle-1-2" aria-label="Zurück zur Textstelle 2"`},
		{"Beleg", "A [1] B [2] C [1].\n\n## Einzelnachweise\n\n[1] Buch\n[2] Brief", `B <sup class="beleg" id="stelle-2"><a href="#beleg-2">[2]</a></sup> C <sup class="beleg" id="stelle-1-2">`},
		{"Beleg zurück", "A [1] B [1].\n\n## Einzelnachweise\n\n1. Buch", `Buch<span id="beleg-1"></span> <a class="zurueck" href="#stelle-1"`},
		{"Nummer ohne Beleg", "A [3].\n\n## Einzelnachweise\n\n[1] Buch", "A [3]."},
		{"Nummer ohne Abschnitt", "A [1].", "<p>A [1].</p>"},
		{"Nummer als Link", "A [1].\n\n[1]: https://example.org", `<a href="https://example.org"`},
		{"Bild groß", "![Karte](bild.png)", `<a class="bildlink" href="/-/datei/5/bild.png?v=0123456789abcdef"><img src="/-/datei/5/bild.png?v=0123456789abcdef&amp;b=1400" width="2000" height="1000" alt="Karte" loading="lazy"></a>`},
		{"Bild verkleinert", "![Karte|300](bild.png)", `srcset="/-/datei/5/bild.png?v=0123456789abcdef&amp;b=320 1x, /-/datei/5/bild.png?v=0123456789abcdef&amp;b=600 2x" width="300" height="150"`},
		{"Bild nur Höhe", "![|x100](bild.png)", `width="200" height="100"`},
		{"Bild nie vergrößert", "![|300](klein.png)", `width="100" height="50"`},
		{"Bild beide Maße, klein", "![|300x300](klein.png)", `<img src=`},
		{"Bild beide Maße, Höhe enger", "![|300x100](bild.png)", `width="200" height="100"`},
		{"Bild beide Maße, Breite enger", "![|100x300](bild.png)", `width="100" height="50"`},
		{"Bild fehlt", "![a](nix.png)", `<span class="fehlt" title="Datei noch nicht vorhanden">nix.png</span>`},
		{"Bild anderer Seite", "![a](<Ada Lovelace/klein.png>)", `<img src="/-/datei/5/klein.png?v=aa"`},
		{"Bild aus dem Netz", "![a|100](https://example.org/a.png \"T\")", `<img src="https://example.org/a.png" width="100" alt="a" title="T"`},
		{"Datei als Link", "[Urkunde](<zwei worte.pdf>)", `<a href="/-/datei/5/zwei%20worte.pdf?v=bb">Urkunde</a>`},
		{"Datei mit %20", "[Urkunde](zwei%20worte.pdf)", `<a href="/-/datei/5/zwei%20worte.pdf?v=bb">Urkunde</a>`},
		{"Datei fehlt", "[x](nix.pdf)", `<a class="fehlt" title="Datei noch nicht vorhanden">x</a>`},
		{"Link mit Vorschaubild", "[![V|80](bild.png)](bild.png)", `<a href="/-/datei/5/bild.png?v=0123456789abcdef"><img `},
		{"Obsidian Bild", "![[klein.png]]", `<img src="/-/datei/5/klein.png?v=aa" width="100" height="50" alt=""`},
		{"Obsidian Bild mit Maß", "a ![[klein.png|40]] b", `width="40" height="20" alt=""`},
		{"Obsidian Bild mit Text", "![[klein.png|Karte]]", `height="50" alt="Karte"`},
		{"Obsidian Bild in Tabelle", "|a|\n|-|\n|![[klein.png\\|40]]|", `width="40"`},
		{"Obsidian Weg im Ordner", "![[Ada Lovelace.dateien/klein.png]] ![](<Ada Lovelace.dateien/klein.png>)", `alt="" loading="lazy"> <img src="/-/datei/5/klein.png?v=aa"`},
		{"Obsidian Bild fehlt", "![[nix.png]]", `>nix.png</span>`},
		{"Obsidian Seite eingebettet", "![[Ada Lovelace]]", `<p><a href="/Ada%20Lovelace">Ada Lovelace</a></p>`},
		{"Obsidian Link auf Datei", "[[zwei worte.pdf|Urkunde]]", `<a href="/-/datei/5/zwei%20worte.pdf?v=bb">Urkunde</a>`},
		{"Bemerkung im Satz", "a %%geheim%% b 5 %% c", "<p>a  b 5 %% c</p>"},
		{"Bemerkung über Zeilen", "a %%geheim\nnoch%% b", "<p>a  b</p>"},
		{"Bemerkung über Absätze", "vor\n%%\ngeheim\n\n- x\n%%\nnach", "<p>vor</p>\n<p>nach</p>"},
		{"Bemerkung ohne Ende", "%% offen\n\nnach", "<p>%% offen</p>\n<p>nach</p>"},
		{"Unbekannte Einbettung", "{{Quatsch a=1}}", "<p>{{Quatsch a=1}}</p>"},
		{"InfoBox", "{{InfoBox titel=\"Kepler\" breite=300}}\nGeboren: 1571 in [[Ada Lovelace|A]]\nBeruf: *Astronom*\n\nFreier Text.\n{{/InfoBox}}\ndanach",
			`<aside class="infobox rechts b-300"><p class="beschriftung">Kepler</p><table class="angaben"><tbody><tr><th scope="row">Geboren</th><td>1571 in <a href="/Ada%20Lovelace">A</a></td></tr><tr><th scope="row">Beruf</th><td><em>Astronom</em></td></tr></tbody></table><p>Freier Text.</p>` + "\n</aside>\n<p>danach</p>"},
		{"Figure", "{{Figure titel=\"A & B\" position=links breite=50% höhe=300}}\ntext\n{{/Figure}}", `<figure class="abbildung links bp-50"><div class="rahmen h-300"><p>text</p>` + "\n" + `</div><figcaption class="beschriftung">A &amp; B</figcaption></figure>`},
		{"ImageFrame", `{{ImageFrame datei="bild.png" breite=200 titel="Eine Karte" position=links ausrichtung=mitte}}`, `<figure class="bildrahmen links text-mitte"><a class="bildlink"`},
		{"ImageFrame ohne Datei", `{{ImageFrame}}`, `einbettungsfehler`},
		{"Video", `{{Video datei="film.mp4" breite=400 autostart wiederholen steuerung=nein}}`, `<video src="/-/datei/5/film.mp4?v=cc" width="400" preload="metadata" autoplay playsinline muted loop></video>`},
		{"YouTube", `{{Video adresse="https://youtu.be/dQw4w9WgXcQ?t=3" stumm}}`, `data-video="dQw4w9WgXcQ" data-stumm>`},
		{"Video unsicher", `{{Video adresse="javascript:alert(1)"}}`, `einbettungsfehler`},
		{"AttachmentList", `{{AttachmentList filter="*.png, *.pdf" details=3 titel="Dateien"}}`, `2,3 MB, 01.01.0001, 00:00, Ada &lt;b&gt;<br>neu`},
		{"PageIndex", `{{PageIndex art=buchstaben überschriften}}`, `<p class="buchstabe">A</p><ul><li><a href="/S/Alpha">Alpha</a><ul><li><a href="/S/Alpha#%C3%BCber-uns">Über &lt;uns&gt;</a></li></ul></li><li><a href="/S/%C3%84rger">Ärger</a></li></ul><p class="buchstabe">B</p>`},
		{"DataTable", "{{DataTable zeilen=5 suche=nein höhe=300}}\n| a |\n|---|\n| 1 |\n{{/DataTable}}", `<div class="datentabelle" data-zeilen="5" data-sortieren><div class="tabellenrahmen h-300"><table>`},
		{"DataTable aus CSV", `{{DataTable datei="liste.csv" spalten="ort,1" namen="Wohnort"}}`, `<tr><th>Wohnort</th><th>Name</th></tr></thead><tbody><tr><td>KÃ¶ln &lt;b&gt;</td><td>Käthe</td></tr><tr><td></td><td>a;b</td></tr>`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := withoutPlaces(render(t, c.src).HTML); !strings.Contains(got, c.want) {
				t.Errorf("erwartet\n%s\nin\n%s", c.want, got)
			}
		})
	}
}

func TestLabelFirst(t *testing.T) {
	got := renderWith(t, Options{LabelFirst: true}, "[[sie|Ada Lovelace#Jugend]] [[Ada Lovelace]]\n\n|a|\n|-|\n|[[x\\|Ada Lovelace]]|").HTML
	got = withoutPlaces(got)
	for _, want := range []string{`<a href="/Ada%20Lovelace#jugend">sie</a>`, `<a href="/Ada%20Lovelace">Ada Lovelace</a>`, `<a href="/Ada%20Lovelace">x</a>`} {
		if !strings.Contains(got, want) {
			t.Errorf("%s fehlt in %s", want, got)
		}
	}
	next := New(Options{LabelFirst: true}).Rewrite([]byte("[[alt|Alt#x]] [[Alt]]"), func(s string) (string, bool) { return "Neu", s == "Alt" }, nil)
	if string(next) != "[[alt|Neu#x]] [[Neu]]" {
		t.Errorf("%s", next)
	}
}

// Eigene Bausteine laufen am Filter vorbei. Text darin darf trotzdem nie zu
// HTML werden, auch nicht mit Marken oder offenen Tags aus dem Seitentext.
func TestOwnBlocksStaySafe(t *testing.T) {
	bad := `"><img src=x onerror=alert(1)>`
	for _, src := range []string{
		":::info " + bad + "\nx\n:::", "$" + bad + "$", "$$\n" + bad + "\n$$", "*[X]: " + bad + "\n\nX", "```mermaid\n" + bad + "\n```", "```" + bad + "\n" + bad + "\n```",
		"![" + bad + "](bild.png)", "![" + bad + "](https://e.org/" + bad + ")", "{{InfoBox titel='" + bad + "'}}\n" + bad + ": x\n{{/InfoBox}}", "{{Video adresse='https://e.org/" + bad + "' titel='" + bad + "'}}",
		"{{ImageFrame datei='" + bad + "'}}", "{{DataTable datei='" + bad + "'}}", "> [!TIPP] " + bad, "\uE0000\uE001", "\uE000",
	} {
		if got := render(t, src).HTML; strings.Contains(got, "<img src=x") || strings.Contains(got, `x onerror=alert(1)>"`) || strings.Contains(got, "\uE000") {
			t.Errorf("%s: %s", src, got)
		}
	}
	// Ein offener Tag im Text darf eine Marke nicht in sich aufnehmen.
	got := render(t, "<div title=\"\n\n:::info  onmouseover=alert(1) \nx\n:::\n\n\">a</div>").HTML
	if i := strings.Index(got, "<div title="); i >= 0 && strings.Contains(got[i:i+strings.Index(got[i:], ">")], "onmouseover") {
		t.Error(got)
	}
}

func TestRewriteFiles(t *testing.T) {
	src := "![a](alt.png) ![b [c](x)|30](<alt.png> \"T\") [d](alt.png) `![](alt.png)` ![e](S/alt.png) ![[alt.png|30]] ![[x.png]]\n\n{{ImageFrame datei=\"alt.png\" breite=3}}\n\n{{Video datei=alt.png}}\n"
	got := string(New(Options{}).Rewrite([]byte(src), nil, func(s string) (string, bool) { return "neu (1).png", s == "alt.png" }))
	want := "![a](<neu (1).png>) ![b [c](x)|30](<neu (1).png> \"T\") [d](<neu (1).png>) `![](alt.png)` ![e](S/alt.png) ![[neu (1).png|30]] ![[x.png]]\n\n{{ImageFrame datei=\"neu (1).png\" breite=3}}\n\n{{Video datei=\"neu (1).png\"}}\n"
	if got != want {
		t.Errorf("bekommen:\n%s\nerwartet:\n%s", got, want)
	}
}
