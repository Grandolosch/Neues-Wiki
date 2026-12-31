package markup

import (
	"bytes"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var (
	kindMath      = ast.NewNodeKind("Math")
	kindMathBlock = ast.NewNodeKind("MathBlock")
)

// math ist eine Formel im Text. Gesetzt wird sie erst im Browser.
type math struct {
	ast.BaseInline
	tex     []byte
	display bool // abgesetzt in eigener Zeile
}

func (n *math) Kind() ast.NodeKind         { return kindMath }
func (n *math) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

type mathParser struct{}

func (mathParser) Trigger() []byte { return []byte{'$'} }

func (mathParser) Parse(_ ast.Node, reader text.Reader, _ parser.Context) ast.Node {
	line, _ := reader.PeekLine()
	if bytes.HasPrefix(line, []byte("$$")) {
		end := bytes.Index(line[2:], []byte("$$"))
		if end <= 0 {
			return nil
		}
		reader.Advance(end + 4)
		return &math{tex: bytes.TrimSpace(line[2 : end+2]), display: true}
	}
	// Preise wie „5 $ und 6 $“ sind keine Formeln: Innen steht am Rand kein
	// Leerzeichen, und hinter dem Ende folgt keine Ziffer.
	if len(line) < 3 || util.IsSpace(line[1]) {
		return nil
	}
	for i := 1; i < len(line); i++ {
		switch line[i] {
		case '\\':
			i++
		case '$':
			if util.IsSpace(line[i-1]) || i+1 < len(line) && line[i+1] >= '0' && line[i+1] <= '9' {
				return nil
			}
			reader.Advance(i + 1)
			return &math{tex: line[1:i]}
		}
	}
	return nil
}

// mathBlock ist eine Formel zwischen zwei Zeilen mit $$.
type mathBlock struct{ ast.BaseBlock }

func (n *mathBlock) Kind() ast.NodeKind         { return kindMathBlock }
func (n *mathBlock) IsRaw() bool                { return true }
func (n *mathBlock) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

type mathBlockParser struct{}

func (mathBlockParser) Trigger() []byte { return []byte{'$'} }

func isMathFence(line []byte) bool { return string(bytes.TrimSpace(line)) == "$$" }

func (mathBlockParser) Open(_ ast.Node, reader text.Reader, _ parser.Context) (ast.Node, parser.State) {
	if line, _ := reader.PeekLine(); !isMathFence(line) {
		return nil, parser.NoChildren
	}
	reader.AdvanceToEOL()
	return &mathBlock{}, parser.NoChildren
}

func (mathBlockParser) Continue(node ast.Node, reader text.Reader, _ parser.Context) parser.State {
	line, seg := reader.PeekLine()
	reader.AdvanceToEOL()
	if isMathFence(line) {
		return parser.Close
	}
	node.Lines().Append(seg)
	return parser.Continue | parser.NoChildren
}

func (mathBlockParser) Close(ast.Node, text.Reader, parser.Context) {}
func (mathBlockParser) CanInterruptParagraph() bool                 { return true }
func (mathBlockParser) CanAcceptIndentedLine() bool                 { return false }

type mathRenderer struct{}

func (mathRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(kindMath, func(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		if n := node.(*math); entering && n.display {
			put(w, n, `<span class="formel abgesetzt">`, esc(string(n.tex)), `</span>`)
		} else if entering {
			put(w, n, `<span class="formel">`, esc(string(n.tex)), `</span>`)
		}
		return ast.WalkSkipChildren, nil
	})
	reg.Register(kindMathBlock, func(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			put(w, n, `<div class="formel abgesetzt">`, esc(string(bytes.TrimSpace(n.Lines().Value(src)))), "</div>\n")
		}
		return ast.WalkSkipChildren, nil
	})
}
