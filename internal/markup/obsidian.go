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

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

// Obsidian schreibt eingefügte Bilder als ![[bild.png|300]] und Bemerkungen,
// die niemand lesen soll, als %%Text%%. Beides versteht auch das Wiki.

var (
	kindFileEmbed = ast.NewNodeKind("FileEmbed")
	kindRemark    = ast.NewNodeKind("Remark")
	kindRemarks   = ast.NewNodeKind("RemarkBlock")
)

// fileEmbed steht für ![[Datei]] und ![[Datei|300x200]].
type fileEmbed struct {
	ast.BaseInline
	ref         string
	alt         string
	start, stop int // Stelle des Verweises im Text
}

func (n *fileEmbed) Kind() ast.NodeKind { return kindFileEmbed }
func (n *fileEmbed) Dump(src []byte, level int) {
	ast.DumpHelper(n, src, level, map[string]string{"ref": n.ref}, nil)
}

var fileEnding = regexp.MustCompile(`^[a-z0-9]{1,5}$`)

// looksLikeFile unterscheidet Dateien von Seiten, die einen Punkt im Namen haben.
func looksLikeFile(ref string) bool {
	ext := Ext(ref)
	return ext != "md" && fileEnding.MatchString(ext)
}

type fileEmbedParser struct{ links wikiLinkParser }

func (fileEmbedParser) Trigger() []byte { return []byte{'!'} }

func (p fileEmbedParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, seg := block.PeekLine()
	if !bytes.HasPrefix(line, []byte("![[")) {
		return nil
	}
	end := bytes.Index(line, []byte("]]"))
	if end < 0 {
		return nil
	}
	inner := string(line[3:end])
	stop := len(inner)
	if i := strings.IndexAny(inner, `|#\`); i >= 0 {
		stop = i
	}
	ref := pages.Clean(inner[:stop])
	if strings.ContainsAny(inner, "[]") || !looksLikeFile(ref) {
		// Eine eingebettete Seite erscheint als Link auf sie.
		block.Advance(1)
		if n := p.links.Parse(parent, block, pc); n != nil {
			return n
		}
		return ast.NewTextSegment(text.NewSegment(seg.Start, seg.Start+1))
	}
	_, label, _ := strings.Cut(strings.ReplaceAll(inner, `\|`, "|"), "|")
	if label = strings.TrimSpace(label); label != "" && sizeSuffix.MatchString("|"+label) {
		label = "|" + label
	}
	start := seg.Start - seg.Padding + 3
	block.Advance(end + 2)
	return &fileEmbed{ref: ref, alt: label, start: start, stop: start + stop}
}

// remark ist eine Bemerkung im Text, remarks eine über ganze Absätze.
type remark struct{ ast.BaseInline }

func (n *remark) Kind() ast.NodeKind         { return kindRemark }
func (n *remark) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

type remarkParser struct{}

func (remarkParser) Trigger() []byte { return []byte{'%'} }

func (remarkParser) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	line, _ := block.PeekLine()
	if !bytes.HasPrefix(line, []byte("%%")) {
		return nil
	}
	nr, pos := block.Position()
	block.Advance(2)
	for {
		line, _ := block.PeekLine()
		if line == nil {
			block.SetPosition(nr, pos)
			return nil
		}
		if i := bytes.Index(line, []byte("%%")); i >= 0 {
			block.Advance(i + 2)
			return &remark{}
		}
		block.AdvanceLine()
	}
}

type remarks struct {
	ast.BaseBlock
	closed bool
}

func (n *remarks) Kind() ast.NodeKind         { return kindRemarks }
func (n *remarks) IsRaw() bool                { return true }
func (n *remarks) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

type remarksParser struct{}

func (remarksParser) Trigger() []byte { return []byte{'%'} }

// Open beginnt eine Bemerkung nur, wenn sie irgendwo endet. Sonst verschwände
// der Rest der Seite.
func (remarksParser) Open(_ ast.Node, reader text.Reader, _ parser.Context) (ast.Node, parser.State) {
	line, seg := reader.PeekLine()
	at := bytes.Index(line, []byte("%%"))
	if at < 0 || len(bytes.TrimSpace(line[:at])) > 0 || bytes.Contains(line[at+2:], []byte("%%")) ||
		!bytes.Contains(reader.Source()[seg.Stop:], []byte("%%")) {
		return nil, parser.NoChildren
	}
	return &remarks{}, parser.NoChildren
}

func (remarksParser) Continue(n ast.Node, reader text.Reader, _ parser.Context) parser.State {
	r := n.(*remarks)
	if r.closed {
		return parser.Close
	}
	line, seg := reader.PeekLine()
	if i := bytes.Index(line, []byte("%%")); i >= 0 {
		r.closed = true
		if rest := bytes.TrimSpace(line[i+2:]); len(rest) > 0 {
			reader.Advance(i + 2)
			return parser.Close
		}
	}
	reader.Advance(seg.Len() - 1)
	return parser.Continue | parser.NoChildren
}

func (remarksParser) Close(ast.Node, text.Reader, parser.Context) {}
func (remarksParser) CanInterruptParagraph() bool                 { return true }
func (remarksParser) CanAcceptIndentedLine() bool                 { return false }

type obsidianRenderer struct{}

func (obsidianRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(kindFileEmbed, func(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			n := node.(*fileEmbed)
			alt, width, height := imageSize(n.alt)
			put(w, n, stateOf(n).show(n.ref, alt, "", width, height, insideLink(n)))
		}
		return ast.WalkContinue, nil
	})
	nothing := func(util.BufWriter, []byte, ast.Node, bool) (ast.WalkStatus, error) { return ast.WalkSkipChildren, nil }
	reg.Register(kindRemark, nothing)
	reg.Register(kindRemarks, nothing)
}
