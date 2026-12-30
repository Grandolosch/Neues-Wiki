package markup

import (
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var kindMark = ast.NewNodeKind("Mark")

// mark steht für ==markierten Text==.
type mark struct{ ast.BaseInline }

func (n *mark) Kind() ast.NodeKind         { return kindMark }
func (n *mark) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

type markDelimiter struct{}

func (markDelimiter) IsDelimiter(b byte) bool { return b == '=' }
func (markDelimiter) CanOpenCloser(open, close *parser.Delimiter) bool {
	return open.Char == close.Char
}
func (markDelimiter) OnMatch(int) ast.Node { return &mark{} }

type markParser struct{}

func (markParser) Trigger() []byte { return []byte{'='} }

func (markParser) Parse(_ ast.Node, block text.Reader, pc parser.Context) ast.Node {
	before := block.PrecendingCharacter()
	line, seg := block.PeekLine()
	n := parser.ScanDelimiter(line, before, 2, markDelimiter{})
	if n == nil || n.OriginalLength != 2 {
		return nil
	}
	n.Segment = seg.WithStop(seg.Start + n.OriginalLength)
	block.Advance(n.OriginalLength)
	pc.PushDelimiter(n)
	return n
}

type markRenderer struct{}

func (markRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(kindMark, func(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			_, _ = w.WriteString("<mark>")
		} else {
			_, _ = w.WriteString("</mark>")
		}
		return ast.WalkContinue, nil
	})
}
