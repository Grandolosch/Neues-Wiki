package markup

import (
	"bytes"
	"regexp"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var (
	kindBlock = ast.NewNodeKind("Block")
	kindSkip  = ast.NewNodeKind("Skip")
)

// block ist ein Bereich zwischen ::: und ::: oder eine Hinweisbox.
type block struct {
	ast.BaseBlock
	style  string // Klasse in der Gestaltung
	folded bool   // erst nach einem Klick sichtbar
	title  string
	colons int
}

func (n *block) Kind() ast.NodeKind { return kindBlock }
func (n *block) Dump(src []byte, level int) {
	ast.DumpHelper(n, src, level, map[string]string{"style": n.style}, nil)
}

// skip ist eine Zeile, die im Ergebnis nicht erscheint.
type skip struct{ ast.BaseBlock }

func (n *skip) Kind() ast.NodeKind         { return kindSkip }
func (n *skip) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

var blockStyles = map[string]string{
	"info": "info", "erfolg": "erfolg", "success": "erfolg", "warnung": "warnung", "warning": "warnung",
	"gefahr": "gefahr", "danger": "gefahr", "neutral": "neutral", "none": "neutral",
	"spoiler": "spoiler", "einklappen": "einklappbar", "details": "einklappbar",
}

var (
	blockOpen  = regexp.MustCompile(`^(:{3,})\s*(\p{L}+)(?:\s+(.*?))?\s*$`)
	blockClose = regexp.MustCompile(`^(:{3,})\s*$`)
)

type blockParser struct{}

func (blockParser) Trigger() []byte { return []byte{':'} }

func (blockParser) Open(_ ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, _ := reader.PeekLine()
	m := blockOpen.FindSubmatch(line[max(pc.BlockOffset(), 0):])
	if m == nil {
		return nil, parser.NoChildren
	}
	style, ok := blockStyles[strings.ToLower(string(m[2]))]
	if !ok {
		return nil, parser.NoChildren
	}
	reader.AdvanceToEOL()
	return &block{style: style, folded: style == "spoiler" || style == "einklappbar", title: unescape(m[3]), colons: len(m[1])}, parser.HasChildren
}

func (blockParser) Continue(node ast.Node, reader text.Reader, pc parser.Context) parser.State {
	line, _ := reader.PeekLine()
	m := blockClose.FindSubmatch(bytes.TrimLeft(line, " "))
	if m == nil {
		return parser.Continue | parser.HasChildren
	}
	// Es endet der innerste Block, zu dem die Zahl der Doppelpunkte passt.
	var inner ast.Node
	for _, b := range pc.OpenedBlocks() {
		switch n := b.Node.(type) {
		case *block:
			if n.colons <= len(m[1]) {
				inner = n
			}
		case *ast.FencedCodeBlock, *mathBlock:
			return parser.Continue | parser.HasChildren
		}
	}
	if inner != node {
		return parser.Continue | parser.HasChildren
	}
	reader.AdvanceToEOL()
	return parser.Close
}

func (blockParser) Close(ast.Node, text.Reader, parser.Context) {}
func (blockParser) CanInterruptParagraph() bool                 { return true }
func (blockParser) CanAcceptIndentedLine() bool                 { return false }

func unescape(b []byte) string { return string(util.UnescapePunctuations(bytes.TrimSpace(b))) }

var alertTitles = map[string][2]string{ // Schreibweise: Klasse und Überschrift
	"hinweis": {"hinweis", "Hinweis"}, "note": {"hinweis", "Hinweis"},
	"tipp": {"tipp", "Tipp"}, "tip": {"tipp", "Tipp"},
	"wichtig": {"wichtig", "Wichtig"}, "important": {"wichtig", "Wichtig"},
	"warnung": {"warnung", "Warnung"}, "warning": {"warnung", "Warnung"},
	"vorsicht": {"vorsicht", "Vorsicht"}, "caution": {"vorsicht", "Vorsicht"},
}

var alertLine = regexp.MustCompile(`^\[!(\p{L}+)\]\s*(.*?)\s*$`)

// alerts macht aus Zitaten, die mit [!TIPP] beginnen, Hinweisboxen.
func alerts(doc ast.Node, src []byte) {
	var quotes []ast.Node
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering && n.Kind() == ast.KindBlockquote {
			quotes = append(quotes, n)
		}
		return ast.WalkContinue, nil
	})
	for _, q := range quotes {
		p, ok := q.FirstChild().(*ast.Paragraph)
		if !ok || p.Lines().Len() == 0 {
			continue
		}
		first := p.Lines().At(0)
		m := alertLine.FindSubmatch(first.Value(src))
		if m == nil {
			continue
		}
		kind, ok := alertTitles[strings.ToLower(string(m[1]))]
		if !ok {
			continue
		}
		b := &block{style: "box " + kind[0], title: kind[1]}
		if own := unescape(m[2]); own != "" {
			b.title = own
		}
		for c := p.FirstChild(); c != nil; {
			next := c.NextSibling()
			t, isText := c.(*ast.Text)
			p.RemoveChild(p, c)
			if isText && (t.SoftLineBreak() || t.HardLineBreak()) {
				break
			}
			c = next
		}
		if p.ChildCount() == 0 {
			q.RemoveChild(q, p)
		}
		for c := q.FirstChild(); c != nil; {
			next := c.NextSibling()
			b.AppendChild(b, c)
			c = next
		}
		q.Parent().ReplaceChild(q.Parent(), q, b)
	}
}

type blockRenderer struct{}

func (blockRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(kindSkip, func(util.BufWriter, []byte, ast.Node, bool) (ast.WalkStatus, error) { return ast.WalkSkipChildren, nil })
	reg.Register(kindBlock, func(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		n := node.(*block)
		switch {
		case n.folded && entering:
			title := n.title
			if title == "" {
				title = "Zum Anzeigen klicken"
			}
			put(w, n, `<details class="block `, n.style, `"><summary>`, esc(title), `</summary><div>`)
		case n.folded:
			put(w, n, "</div></details>\n")
		case entering:
			title := ""
			if n.title != "" {
				title = `<p class="blocktitel">` + esc(n.title) + `</p>`
			}
			put(w, n, `<div class="block `, n.style, `">`, title)
		default:
			put(w, n, "</div>\n")
		}
		return ast.WalkContinue, nil
	})
}
