package markup

import (
	"bytes"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

var kindWikiLink = ast.NewNodeKind("WikiLink")

// wikiLink steht für [[Seite]], [[Seite|Text]] und [[Seite#Überschrift]].
type wikiLink struct {
	ast.BaseInline
	target  string // Seite, leer bei einem Link innerhalb derselben Seite
	section string // Überschrift hinter #
	label   string
	start   int // Stelle des Seitennamens im Text
	stop    int
	nr      int    // Nummer der Stelle auf der Seite, siehe Place
	file    string // Adresse, wenn statt einer Seite ein Anhang gemeint ist
}

func (n *wikiLink) Kind() ast.NodeKind { return kindWikiLink }
func (n *wikiLink) Dump(src []byte, level int) {
	ast.DumpHelper(n, src, level, map[string]string{"target": n.target, "section": n.section}, nil)
}

type wikiLinkParser struct {
	labelFirst bool // [[Text|Seite]]
}

func (wikiLinkParser) Trigger() []byte { return []byte{'['} }

func (p wikiLinkParser) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	line, seg := block.PeekLine()
	if !bytes.HasPrefix(line, []byte("[[")) {
		return nil
	}
	end := bytes.Index(line, []byte("]]"))
	if end < 0 {
		return nil
	}
	inner := string(line[2:end])
	if strings.ContainsAny(inner, "[]") {
		return nil
	}
	start := seg.Start - seg.Padding + 2
	stop := start + len(inner)
	if i := strings.LastIndexByte(inner, '|'); p.labelFirst && i >= 0 {
		start += i + 1
		label := strings.TrimSuffix(inner[:i], `\`)
		inner = inner[i+1:]
		if inner == "" {
			return nil
		}
		if i := strings.IndexByte(inner, '#'); i >= 0 {
			stop = start + i
		}
		inner += "|" + label
	} else if i := strings.IndexAny(inner, `|#\`); i >= 0 {
		stop = start + i
	}
	// In Tabellen muss der senkrechte Strich als \| geschrieben werden.
	inner = strings.ReplaceAll(inner, `\|`, "|")
	target, label, hasLabel := strings.Cut(inner, "|")
	target, section, _ := strings.Cut(target, "#")
	n := &wikiLink{target: pages.Clean(target), section: strings.TrimSpace(section), start: start, stop: stop}
	if n.target == "" && n.section == "" {
		return nil
	}
	label = strings.TrimSpace(label)
	switch {
	case hasLabel && label != "":
		n.label = label
	case n.target == "":
		n.label = n.section
	default:
		n.label = pages.Base(n.target)
	}
	block.Advance(end + 2)
	return n
}

// isFile meldet, ob ein Link wie [[Urkunde.pdf]] einen Anhang meint.
func (st *state) isFile(n *wikiLink) bool {
	if !looksLikeFile(n.target) {
		return false
	}
	if _, exists := st.env.Resolve(n.target); exists {
		return false
	}
	if f, ok := st.file(n.target); ok {
		n.file = f.URL()
	}
	return n.file != ""
}

type wikiLinkRenderer struct{}

func (wikiLinkRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(kindWikiLink, renderWikiLink)
}

func renderWikiLink(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*wikiLink)
	if n.file != "" {
		_, _ = w.WriteString(`<a href="` + esc(n.file) + `">` + esc(n.label) + `</a>`)
		return ast.WalkSkipChildren, nil
	}
	var path string
	exists := true
	if n.target != "" {
		path, exists = stateOf(n).env.Resolve(n.target)
	}
	href := ""
	if path != "" {
		href = pages.URL(path)
	}
	if n.section != "" && exists {
		href += "#" + string(util.URLEscape([]byte(Slug(n.section)), false))
	}
	_, _ = w.WriteString(`<a href="`)
	_, _ = w.Write(util.EscapeHTML([]byte(href)))
	_, _ = w.WriteString(`"`)
	if n.nr > 0 {
		_, _ = w.WriteString(` id="` + PlacePrefix + itoa(n.nr) + `"`)
	}
	if !exists {
		_, _ = w.WriteString(` class="fehlt" title="Seite noch nicht vorhanden"`)
	}
	_, _ = w.WriteString(`>`)
	_, _ = w.Write(util.EscapeHTML([]byte(n.label)))
	_, _ = w.WriteString(`</a>`)
	return ast.WalkSkipChildren, nil
}
