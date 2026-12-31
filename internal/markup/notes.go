package markup

import (
	"bytes"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

// Abkürzungen

var kindAbbr = ast.NewNodeKind("Abbr")

type abbr struct {
	ast.BaseInline
	short, long string
}

func (n *abbr) Kind() ast.NodeKind         { return kindAbbr }
func (n *abbr) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

var (
	abbrLine = regexp.MustCompile(`^\*\[([^\[\]]+)\]:\s*(.*?)\s*$`)
	abbrKey  = parser.NewContextKey()
)

type abbrParser struct{}

func (abbrParser) Trigger() []byte { return []byte{'*'} }

func (abbrParser) Open(_ ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, _ := reader.PeekLine()
	m := abbrLine.FindSubmatch(bytes.TrimLeft(line, " "))
	if m == nil {
		return nil, parser.NoChildren
	}
	list, _ := pc.Get(abbrKey).(map[string]string)
	if list == nil {
		list = map[string]string{}
		pc.Set(abbrKey, list)
	}
	if short := unescape(m[1]); short != "" {
		list[short] = unescape(m[2])
	}
	reader.AdvanceToEOL()
	return &skip{}, parser.NoChildren
}

func (abbrParser) Continue(ast.Node, text.Reader, parser.Context) parser.State { return parser.Close }
func (abbrParser) Close(ast.Node, text.Reader, parser.Context)                 {}
func (abbrParser) CanInterruptParagraph() bool                                 { return true }
func (abbrParser) CanAcceptIndentedLine() bool                                 { return false }

// abbreviations sucht die erklärten Abkürzungen als ganze Wörter im Text.
func abbreviations(doc ast.Node, src []byte, list map[string]string) {
	if len(list) == 0 {
		return
	}
	words := make([]string, 0, len(list))
	for w := range list {
		words = append(words, regexp.QuoteMeta(w))
	}
	slices.SortFunc(words, func(a, b string) int { return len(b) - len(a) }) // die längste gewinnt
	find := regexp.MustCompile(strings.Join(words, "|"))
	var texts []*ast.Text
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		switch n := n.(type) {
		case *ast.CodeSpan, *ast.Image:
			return ast.WalkSkipChildren, nil
		case *ast.Text:
			if entering {
				texts = append(texts, n)
			}
		}
		return ast.WalkContinue, nil
	})
	for _, t := range texts {
		seg := t.Segment
		value := seg.Value(src)
		pos := 0
		parent := t.Parent()
		for _, m := range find.FindAllIndex(value, -1) {
			if !wordEdge(value, m[0], m[1]) {
				continue
			}
			if m[0] > pos {
				parent.InsertBefore(parent, t, ast.NewTextSegment(text.NewSegment(seg.Start+pos, seg.Start+m[0])))
			}
			short := string(value[m[0]:m[1]])
			parent.InsertBefore(parent, t, &abbr{short: short, long: list[short]})
			pos = m[1]
		}
		if pos > 0 {
			t.Segment = text.NewSegment(seg.Start+pos, seg.Stop)
		}
	}
}

func wordEdge(b []byte, start, stop int) bool {
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	before, _ := utf8.DecodeLastRune(b[:start])
	after, _ := utf8.DecodeRune(b[stop:])
	return (start == 0 || !word(before)) && (stop == len(b) || !word(after))
}

// Belege wie [1], die unter „Einzelnachweise“ stehen

var kindCitation = ast.NewNodeKind("Citation")

type citation struct {
	ast.BaseInline
	nr    int
	raw   string
	entry bool // steht am Anfang eines Eintrags
	id    string
	back  bool // nur der Rücksprung am Ende eines Listenpunkts
}

func (n *citation) Kind() ast.NodeKind         { return kindCitation }
func (n *citation) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

type cite struct {
	entry bool
	uses  int
}

var citationMark = regexp.MustCompile(`^\[(\d{1,4})\]`)

type citationParser struct{}

func (citationParser) Trigger() []byte { return []byte{'['} }

func (citationParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, _ := block.PeekLine()
	m := citationMark.FindSubmatch(line)
	if m == nil || len(line) > len(m[0]) && strings.IndexByte("([:", line[len(m[0])]) >= 0 {
		return nil
	}
	if _, ok := pc.Reference(string(m[1])); ok {
		return nil // ein gewöhnlicher Link mit Nummer
	}
	nr, _ := strconv.Atoi(string(m[1]))
	block.Advance(len(m[0]))
	return &citation{nr: nr, raw: string(m[0])}
}

// citations verbindet Nummern im Text mit den Einträgen unter der Überschrift
// „Einzelnachweise“. Ohne passenden Eintrag bleibt die Nummer einfacher Text.
func (st *state) citations(doc ast.Node, src []byte) {
	st.cites = map[int]*cite{}
	inside := map[ast.Node]bool{}
	level := 0
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		if h, ok := n.(*ast.Heading); ok {
			if pages.Key(plainText(h, src)) == "einzelnachweise" {
				level = h.Level
				continue
			}
			if h.Level <= level {
				level = 0
			}
		}
		if level == 0 {
			continue
		}
		inside[n] = true
		if list, ok := n.(*ast.List); ok && list.IsOrdered() {
			nr := list.Start
			for item := list.FirstChild(); item != nil; item = item.NextSibling() {
				if st.cites[nr] == nil {
					st.cites[nr] = &cite{entry: true}
					last := item.LastChild()
					for last != nil && last.Type() == ast.TypeBlock && last.LastChild() != nil && last.LastChild().Type() == ast.TypeBlock {
						last = last.LastChild()
					}
					if last != nil {
						last.AppendChild(last, &citation{nr: nr, back: true})
					}
				}
				nr++
			}
		}
	}
	if len(inside) == 0 {
		return
	}
	var all []*citation
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if c, ok := n.(*citation); ok && entering && !c.back {
			all = append(all, c)
		}
		return ast.WalkContinue, nil
	})
	for _, c := range all {
		top := ast.Node(c)
		for top.Parent() != doc && top.Parent() != nil {
			top = top.Parent()
		}
		prev, _ := c.PreviousSibling().(*ast.Text)
		starts := c.PreviousSibling() == nil || prev != nil && (prev.SoftLineBreak() || prev.HardLineBreak())
		if inside[top] && starts && st.cites[c.nr] == nil {
			st.cites[c.nr] = &cite{entry: true}
			c.entry = true
		}
	}
	for _, c := range all {
		if e := st.cites[c.nr]; e != nil && !c.entry {
			e.uses++
			c.id = "stelle-" + itoa(c.nr)
			if e.uses > 1 {
				c.id += "-" + itoa(e.uses)
			}
		}
	}
}

// backlinks führt von einem Eintrag zu allen Textstellen zurück.
func backlinks(target string, uses int) string {
	var b strings.Builder
	for i := 1; i <= uses; i++ {
		b.WriteString(` <a class="zurueck" href="#` + target)
		label := "Zurück zur Textstelle"
		if i > 1 {
			b.WriteString("-" + itoa(i))
		}
		if uses > 1 {
			label += " " + itoa(i)
		}
		b.WriteString(`" aria-label="` + label + `" title="` + label + `">↑</a>`)
	}
	return b.String()
}

type notesRenderer struct{}

func (notesRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(kindAbbr, func(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		if n := node.(*abbr); entering {
			put(w, n, `<abbr`, attr("title", n.long), `>`, esc(n.short), `</abbr>`)
		}
		return ast.WalkSkipChildren, nil
	})
	reg.Register(kindCitation, func(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		n := node.(*citation)
		e, nr := stateOf(n).cites[n.nr], itoa(n.nr)
		switch {
		case e == nil:
			_, _ = w.WriteString(n.raw)
		case n.back:
			put(w, n, `<span id="beleg-`, nr, `"></span>`, backlinks("stelle-"+nr, e.uses))
		case n.entry:
			put(w, n, `<span id="beleg-`, nr, `">[`, nr, `]</span>`, backlinks("stelle-"+nr, e.uses))
		default:
			put(w, n, `<sup class="beleg" id="`, n.id, `"><a href="#beleg-`, nr, `">[`, nr, `]</a></sup>`)
		}
		return ast.WalkSkipChildren, nil
	})
	reg.Register(extast.KindFootnoteLink, func(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		n := node.(*extast.FootnoteLink)
		nr, id := itoa(n.Index), "fussnote-stelle-"+itoa(n.Index)
		if n.RefIndex > 0 {
			id += "-" + itoa(n.RefIndex+1)
		}
		put(w, n, `<sup class="beleg" id="`, id, `"><a href="#fussnote-`, nr, `" role="doc-noteref">`, nr, `</a></sup>`)
		return ast.WalkContinue, nil
	})
	reg.Register(extast.KindFootnoteBacklink, func(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		n := node.(*extast.FootnoteBacklink)
		if entering && n.RefIndex == 0 { // die Fußnote bekommt einen Rücksprung je Textstelle, hier alle auf einmal
			put(w, n, backlinks("fussnote-stelle-"+itoa(n.Index), n.RefCount))
		}
		return ast.WalkContinue, nil
	})
	reg.Register(extast.KindFootnote, func(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		if n := node.(*extast.Footnote); entering {
			put(w, n, `<li id="fussnote-`, itoa(n.Index), `">`)
		} else {
			put(w, n, "</li>\n")
		}
		return ast.WalkContinue, nil
	})
	reg.Register(extast.KindFootnoteList, func(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			put(w, n, `<section class="fussnoten" aria-label="Fußnoten"><ol>`)
		} else {
			put(w, n, "</ol></section>\n")
		}
		return ast.WalkContinue, nil
	})
}
