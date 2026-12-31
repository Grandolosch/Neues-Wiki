package markup

import (
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

var (
	kindEmbed = ast.NewNodeKind("Embed")
	kindPairs = ast.NewNodeKind("Pairs")
	kindPair  = ast.NewNodeKind("Pair")
)

// embed ist eine Einbettung in doppelten geschweiften Klammern.
type embed struct {
	ast.BaseBlock
	name    string // in Kleinbuchstaben
	options embedOptions
	body    bool // hat einen Inhalt und endet mit {{/Name}}
}

func (n *embed) Kind() ast.NodeKind { return kindEmbed }
func (n *embed) Dump(src []byte, level int) {
	ast.DumpHelper(n, src, level, map[string]string{"name": n.name}, nil)
}

// embedNames nennt alle Einbettungen und ob sie einen Inhalt haben können.
var embedNames = map[string]bool{
	"datatable": true, "infobox": true, "figure": true,
	"imageframe": false, "video": false, "attachmentlist": false, "pageindex": false,
}

type option struct {
	value       string
	start, stop int // Stelle des Werts im Text, mit Anführungszeichen
}

type embedOptions map[string]option

func (o embedOptions) text(name string) string { return strings.TrimSpace(o[name].value) }

// on liest einen Schalter. Er gilt auch ohne Wert als eingeschaltet.
func (o embedOptions) on(name string, fallback bool) bool {
	v, ok := o[name]
	if !ok {
		return fallback
	}
	switch strings.ToLower(strings.TrimSpace(v.value)) {
	case "nein", "aus", "0", "falsch":
		return false
	}
	return true
}

func (o embedOptions) number(name string, low, high int) int {
	n, err := strconv.Atoi(strings.TrimSuffix(o.text(name), "px"))
	if err != nil {
		return 0
	}
	return max(low, min(n, high))
}

// widthClass wählt eine der Breiten aus der Gestaltung. Eigene Maße im HTML
// verbietet die Schutzregel des Wikis.
func (o embedOptions) widthClass(name string) string {
	v := o.text(name)
	if p, ok := strings.CutSuffix(v, "%"); ok {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return ""
		}
		return " bp-" + itoa(max(10, min((n+2)/5*5, 100)))
	}
	if n := o.number(name, 80, 1000); n > 0 {
		return " b-" + itoa((n+10)/20*20)
	}
	return ""
}

func (o embedOptions) heightClass(name string) string {
	if n := o.number(name, 100, 1000); n > 0 {
		return " h-" + itoa((n+25)/50*50)
	}
	return ""
}

func (o embedOptions) side(fallback string) string {
	switch v := strings.ToLower(o.text("position")); v {
	case "links", "rechts", "mitte":
		return v
	}
	return fallback
}

func quote(s string) string { return `"` + strings.ReplaceAll(s, `"`, `'`) + `"` }

// Namen in Anführungszeichen dürfen Leerzeichen enthalten. Der senkrechte
// Strich zwischen Optionen ist erlaubt, aber nicht nötig.
var optionPattern = regexp.MustCompile(`^[\s|,]*(?:"([^"]*)"|([\p{L}\p{N}_-]+))(?:\s*=\s*("[^"]*"|'[^']*'|[^\s|"']+))?`)

func readOptions(s string, at int) (embedOptions, bool) {
	out := embedOptions{}
	for strings.Trim(s, " \t|,") != "" {
		m := optionPattern.FindStringSubmatchIndex(s)
		if m == nil {
			return nil, false
		}
		name := ""
		if m[2] >= 0 {
			name = s[m[2]:m[3]]
		} else {
			name = s[m[4]:m[5]]
		}
		o := option{start: at + m[1], stop: at + m[1]}
		if m[6] >= 0 {
			o.start, o.stop = at+m[6], at+m[7]
			o.value = s[m[6]:m[7]]
			if c := o.value[0]; c == '"' || c == '\'' {
				o.value = o.value[1 : len(o.value)-1]
			}
		}
		out[pages.Key(name)] = o
		s, at = s[m[1]:], at+m[1]
	}
	return out, true
}

var (
	embedOpen  = regexp.MustCompile(`^\{\{(\p{L}+)((?:\s|\|)[^\n]*?)?\s*\}\}\s*$`)
	embedClose = regexp.MustCompile(`^\{\{/(\p{L}+)\s*\}\}\s*$`)
)

type embedParser struct{}

func (embedParser) Trigger() []byte { return []byte{'{'} }

func (embedParser) Open(_ ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, seg := reader.PeekLine()
	skipped := max(pc.BlockOffset(), 0)
	m := embedOpen.FindSubmatchIndex(line[skipped:])
	if m == nil {
		return nil, parser.NoChildren
	}
	name := strings.ToLower(string(line[skipped+m[2] : skipped+m[3]]))
	container, known := embedNames[name]
	if !known {
		return nil, parser.NoChildren
	}
	n := &embed{name: name, options: embedOptions{}}
	if m[4] >= 0 {
		options, ok := readOptions(string(line[skipped+m[4]:skipped+m[5]]), seg.Start-seg.Padding+skipped+m[4])
		if !ok {
			return nil, parser.NoChildren
		}
		n.options = options
	}
	// Einen Inhalt gibt es nur, wenn später auch das Ende steht.
	n.body = container && closes(reader.Source()[seg.Stop:], name)
	reader.AdvanceToEOL()
	if n.body {
		return n, parser.HasChildren
	}
	return n, parser.NoChildren
}

// closes sucht das Ende einer Einbettung. Beginnt vorher eine gleiche, gehört
// das Ende zu ihr.
func closes(rest []byte, name string) bool {
	for line := range strings.Lines(string(rest)) {
		line = strings.TrimLeft(line, " \t>")
		if m := embedClose.FindStringSubmatch(line); m != nil && strings.EqualFold(m[1], name) {
			return true
		}
		if m := embedOpen.FindStringSubmatch(line); m != nil && strings.EqualFold(m[1], name) {
			return false
		}
	}
	return false
}

func (embedParser) Continue(node ast.Node, reader text.Reader, pc parser.Context) parser.State {
	n := node.(*embed)
	if !n.body {
		return parser.Close
	}
	line, _ := reader.PeekLine()
	m := embedClose.FindSubmatch([]byte(strings.TrimLeft(string(line), " ")))
	if m == nil || !strings.EqualFold(string(m[1]), n.name) {
		return parser.Continue | parser.HasChildren
	}
	for _, b := range pc.OpenedBlocks() {
		switch b.Node.(type) {
		case *ast.FencedCodeBlock, *mathBlock:
			return parser.Continue | parser.HasChildren
		}
	}
	reader.AdvanceToEOL()
	return parser.Close
}

func (embedParser) Close(ast.Node, text.Reader, parser.Context) {}
func (embedParser) CanInterruptParagraph() bool                 { return true }
func (embedParser) CanAcceptIndentedLine() bool                 { return false }

// pair ist eine Zeile „Name: Wert“ in einer InfoBox.
type pair struct {
	ast.BaseBlock
	key string
}

func (n *pair) Kind() ast.NodeKind         { return kindPair }
func (n *pair) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

type pairList struct{ ast.BaseBlock }

func (n *pairList) Kind() ast.NodeKind         { return kindPairs }
func (n *pairList) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

// pairs macht in jeder InfoBox aus Absätzen, deren Zeilen alle die Form
// „Name: Wert“ haben, eine Tabelle.
func pairs(doc ast.Node, src []byte) {
	var found []*ast.Paragraph
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if e, ok := n.(*embed); ok && entering && e.name == "infobox" {
			for c := e.FirstChild(); c != nil; c = c.NextSibling() {
				if p, ok := c.(*ast.Paragraph); ok {
					found = append(found, p)
				}
			}
		}
		return ast.WalkContinue, nil
	})
	for _, p := range found {
		var lines [][]ast.Node
		var line []ast.Node
		for c := p.FirstChild(); c != nil; c = c.NextSibling() {
			line = append(line, c)
			if t, ok := c.(*ast.Text); ok && (t.SoftLineBreak() || t.HardLineBreak()) {
				lines, line = append(lines, line), nil
			}
		}
		if len(line) > 0 {
			lines = append(lines, line)
		}
		keys := make([]string, len(lines))
		type split struct{ node, at int }
		splits := make([]split, len(lines))
		ok := len(lines) > 0
		for i, line := range lines {
			at, key := -1, ""
			for j, c := range line {
				t, isText := c.(*ast.Text)
				if !isText {
					break
				}
				v := string(t.Segment.Value(src))
				if k := strings.Index(v, ": "); k >= 0 {
					key += v[:k]
					splits[i], at = split{j, k + 2}, j
					break
				}
				key += v
			}
			keys[i] = strings.TrimSpace(unescape([]byte(key)))
			if at < 0 || keys[i] == "" || len(keys[i]) > 80 {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		list := &pairList{}
		for i, line := range lines {
			row := &pair{key: keys[i]}
			for j, c := range line {
				p.RemoveChild(p, c)
				if j < splits[i].node {
					continue
				}
				if t, ok := c.(*ast.Text); ok {
					if j == splits[i].node {
						t.Segment = t.Segment.WithStart(t.Segment.Start + splits[i].at)
					}
					t.SetSoftLineBreak(false)
					t.SetHardLineBreak(false)
				}
				row.AppendChild(row, c)
			}
			list.AppendChild(list, row)
		}
		p.Parent().ReplaceChild(p.Parent(), p, list)
	}
}

type embedRenderer struct{}

func (embedRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(kindPairs, func(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			put(w, n, `<table class="angaben"><tbody>`)
		} else {
			put(w, n, `</tbody></table>`)
		}
		return ast.WalkContinue, nil
	})
	reg.Register(kindPair, func(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			put(w, n, `<tr><th scope="row">`, esc(n.(*pair).key), `</th><td>`)
		} else {
			put(w, n, `</td></tr>`)
		}
		return ast.WalkContinue, nil
	})
	reg.Register(kindEmbed, func(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		n := node.(*embed)
		st, o := stateOf(n), n.options
		switch n.name {
		case "infobox":
			if entering {
				put(w, n, `<aside class="infobox `, o.side("rechts"), o.widthClass("breite"), `">`, caption("p", o.text("titel")))
			} else {
				put(w, n, "</aside>\n")
			}
		case "figure":
			if entering {
				put(w, n, `<figure class="abbildung `, o.side("mitte"), o.widthClass("breite"), `"><div class="rahmen`, o.heightClass("höhe"), `">`)
			} else {
				put(w, n, `</div>`, caption("figcaption", o.text("titel")), "</figure>\n")
			}
		case "datatable":
			if entering {
				put(w, n, st.tableStart(o))
			} else {
				put(w, n, "</div></div>\n")
			}
		default:
			if entering {
				put(w, n, st.leaf(n.name, o), "\n")
			}
		}
		return ast.WalkContinue, nil
	})
}

func caption(tag, s string) string {
	if s == "" {
		return ""
	}
	return "<" + tag + ` class="beschriftung">` + esc(s) + "</" + tag + ">"
}

func trouble(s string) string {
	return `<p class="einbettungsfehler">` + esc(s) + `</p>`
}

func (st *state) leaf(name string, o embedOptions) string {
	switch name {
	case "imageframe":
		return st.imageFrame(o)
	case "video":
		return st.video(o)
	case "attachmentlist":
		return st.attachmentList(o)
	}
	return st.pageIndex(o)
}

func (st *state) imageFrame(o embedOptions) string {
	width, height := o.number("breite", 20, 2000), o.number("höhe", 20, 2000)
	alt, title := o.text("alt"), o.text("titel")
	if alt == "" {
		alt = title
	}
	img := ""
	if ref := o.text("datei"); ref != "" {
		f, ok := st.file(ref)
		if !ok {
			return trouble("ImageFrame: Die Datei „" + ref + "“ gibt es hier nicht.")
		}
		img = st.show(ref, alt, "", width, height, false)
		if width == 0 && height == 0 && f.Width > 400 {
			img = st.show(ref, alt, "", 400, 0, false)
		}
	} else if address := o.text("adresse"); address != "" {
		img = webImage(address, alt, "", width, height)
	} else {
		return trouble(`ImageFrame braucht eine Datei: {{ImageFrame datei="bild.png"}}`)
	}
	align := ""
	switch strings.ToLower(o.text("ausrichtung")) {
	case "links", "mitte", "rechts":
		align = " text-" + strings.ToLower(o.text("ausrichtung"))
	}
	return `<figure class="bildrahmen ` + o.side("rechts") + align + `">` + img + caption("figcaption", title) + `</figure>`
}

var youTube = regexp.MustCompile(`^(?:https?://)?(?:www\.|m\.)?(?:youtube(?:-nocookie)?\.com/(?:watch\?(?:[^#]*&)?v=|embed/|shorts/|live/)|youtu\.be/)([\w-]{11})(?:$|[?&#/])`)

func (st *state) video(o embedOptions) string {
	title := o.text("titel")
	out := ""
	if ref := o.text("datei"); ref != "" {
		f, ok := st.file(ref)
		if !ok {
			return trouble("Video: Die Datei „" + ref + "“ gibt es hier nicht.")
		}
		class, _ := TypeOf(f.Name)
		if class != Video && class != Audio {
			return trouble("Video: „" + f.Name + "“ ist weder Video noch Ton.")
		}
		out = player(f.URL(), class, o.number("breite", 100, 2000), o, title)
	} else if address := o.text("adresse"); address != "" {
		if m := youTube.FindStringSubmatch(address); m != nil {
			// Erst ein Klick lädt etwas von YouTube.
			out = `<div class="youtube` + o.widthClass("breite") + `" data-video="` + m[1] + `"` + flags(o) + attr("data-titel", title) + `><a href="https://www.youtube.com/watch?v=` +
				m[1] + `" target="_blank" rel="noopener">Video auf YouTube ansehen</a></div>`
		} else if u, err := url.Parse(address); err == nil && u.Scheme == "https" && u.Host != "" {
			class, _ := TypeOf(path.Base(u.Path))
			if class != Audio {
				class = Video
			}
			out = player(address, class, o.number("breite", 100, 2000), o, title)
		} else {
			return trouble("Video: Die Adresse muss mit https:// beginnen.")
		}
	} else {
		return trouble(`Video braucht eine Quelle: {{Video datei="film.mp4"}} oder {{Video adresse="https://…"}}`)
	}
	return `<figure class="film ` + o.side("mitte") + `">` + out + caption("figcaption", title) + `</figure>`
}

func flags(o embedOptions) string {
	out := ""
	for _, f := range [][2]string{{"stumm", "data-stumm"}, {"wiederholen", "data-wiederholen"}} {
		if o.on(f[0], false) {
			out += " " + f[1]
		}
	}
	if !o.on("steuerung", true) {
		out += " data-ohne-steuerung"
	}
	return out
}

func player(src string, class Class, width int, o embedOptions, label string) string {
	tag, size := "video", ""
	if class == Audio {
		tag = "audio"
	} else if width > 0 {
		size = attr("width", itoa(width))
	}
	set := ` preload="metadata"`
	auto := o.on("autostart", false)
	if o.on("steuerung", true) || !auto { // ohne beides ließe es sich nie abspielen
		set += " controls"
	}
	if auto {
		set += " autoplay playsinline"
	}
	if auto || o.on("stumm", false) { // Browser starten nur stumme Videos von selbst
		set += " muted"
	}
	if o.on("wiederholen", false) {
		set += " loop"
	}
	return "<" + tag + ` src="` + esc(src) + `"` + size + set + attr("aria-label", label) + "></" + tag + ">"
}

// Match prüft einen Namen gegen Muster wie „*.pdf, Karte*“.
func Match(patterns, name string) bool {
	any := false
	for p := range strings.FieldsFuncSeq(patterns, func(r rune) bool { return r == ',' || r == ';' }) {
		p = pages.Key(p)
		if p == "" {
			continue
		}
		any = true
		if !strings.ContainsAny(p, "*?") {
			p = "*" + p + "*"
		}
		if ok, _ := path.Match(strings.ReplaceAll(p, "[", `\[`), pages.Key(name)); ok {
			return true
		}
	}
	return !any
}

// Size schreibt eine Dateigröße lesbar.
func Size(n int64) string {
	switch {
	case n < 1000:
		return itoa(n) + " Byte"
	case n < 1_000_000:
		return itoa((n+500)/1000) + " KB"
	}
	s := strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64)
	return strings.Replace(s, ".", ",", 1) + " MB"
}

// Icon ist ein Vorschaubild oder ein Schild mit der Endung.
func (f File) Icon() string {
	if class, _ := TypeOf(f.Name); class == Image && (f.Width > 0 || Ext(f.Name) == "svg") {
		w, h := 80, 80
		if f.Width > 0 {
			if f.Width >= f.Height {
				w, h = fit(f.Width, f.Height, 80, 0)
			} else {
				w, h = fit(f.Width, f.Height, 0, 80)
			}
		}
		return `<img class="vorschaubild" src="` + esc(f.Scaled(2*w)) + `" width="` + itoa(w) + `" height="` + itoa(h) + `" alt="" loading="lazy">`
	}
	ext := Ext(f.Name)
	if ext == "" || len(ext) > 5 {
		ext = "Datei"
	}
	return `<span class="dateiart" aria-hidden="true">` + esc(ext) + `</span>`
}

func (st *state) attachmentList(o embedOptions) string {
	level := o.number("details", 1, 3)
	var b strings.Builder
	b.WriteString(`<div class="anhangsliste">` + caption("p", o.text("titel")))
	count := 0
	for _, f := range st.env.Files() {
		if !Match(o.text("filter"), f.Name) {
			continue
		}
		if count == 0 {
			b.WriteString("<ul>")
		}
		count++
		b.WriteString("<li>")
		if o.on("symbole", true) {
			b.WriteString(f.Icon())
		}
		b.WriteString(`<span><a href="` + esc(f.URL()) + `">` + esc(f.Name) + `</a>`)
		if level >= 2 {
			b.WriteString(`<br><span class="hilfe">` + Size(f.Size) + ", " + f.Time.In(st.opt.Location).Format("02.01.2006, 15:04"))
			if level >= 3 {
				b.WriteString(", " + esc(f.Author) + "<br>" + esc(f.Comment))
			}
			b.WriteString(`</span>`)
		}
		b.WriteString("</span></li>")
	}
	if count == 0 {
		b.WriteString(`<p class="hilfe">Keine passenden Anhänge.</p>`)
	} else {
		b.WriteString("</ul>")
	}
	b.WriteString("</div>")
	return b.String()
}

// Initial ist der Buchstabe, unter dem ein Name einsortiert wird.
func Initial(name string) string {
	for _, r := range name {
		switch r = unicode.ToUpper(r); r {
		case 'Ä':
			r = 'A'
		case 'Ö':
			r = 'O'
		case 'Ü':
			r = 'U'
		}
		if unicode.IsLetter(r) {
			return string(r)
		}
		break
	}
	return "#"
}

func (st *state) pageIndex(o embedOptions) string {
	withHeadings := o.on("überschriften", false)
	list := st.env.Children(o.text("ordner"), withHeadings)
	list = slices.DeleteFunc(slices.Clone(list), func(c Child) bool { return !Match(o.text("filter"), pages.Base(c.Path)) })
	var b strings.Builder
	b.WriteString(`<div class="seitenliste">` + caption("p", o.text("titel")))
	if len(list) == 0 {
		b.WriteString(`<p class="hilfe">Keine passenden Unterseiten.</p></div>`)
		return b.String()
	}
	letters := strings.EqualFold(o.text("art"), "buchstaben")
	current := ""
	for i, c := range list {
		if letter := Initial(pages.Base(c.Path)); letters && (i == 0 || letter != current) {
			if i > 0 {
				b.WriteString("</ul>")
			}
			current = letter
			b.WriteString(`<p class="buchstabe">` + esc(letter) + `</p><ul>`)
		} else if i == 0 {
			b.WriteString("<ul>")
		}
		b.WriteString(`<li><a href="` + esc(pages.URL(c.Path)) + `">` + esc(pages.Base(c.Path)) + `</a>`)
		if len(c.Headings) > 0 {
			top := 6
			for _, h := range c.Headings {
				top = min(top, h.Level)
			}
			b.WriteString("<ul>")
			for _, h := range c.Headings {
				if h.Level == top {
					b.WriteString(`<li><a href="` + esc(pages.URL(c.Path)+"#"+url.PathEscape(h.ID)) + `">` + esc(h.Text) + `</a></li>`)
				}
			}
			b.WriteString("</ul>")
		}
		b.WriteString("</li>")
	}
	b.WriteString("</ul></div>")
	return b.String()
}
