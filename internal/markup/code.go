package markup

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
)

const maxHighlight = 200_000 // längerer Code bleibt einfarbig

var lineNumbers = regexp.MustCompile(`(?:^|\s)zeilen(?:=(\d{1,6}))?(?:\s|$)`)

type codeRenderer struct{}

func (codeRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindFencedCodeBlock, func(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		n := node.(*ast.FencedCodeBlock)
		info := ""
		if n.Info != nil {
			info = string(n.Info.Segment.Value(src))
		}
		code := string(n.Lines().Value(src))
		language := ""
		if f := strings.Fields(info); len(f) > 0 && !lineNumbers.MatchString(f[0]) {
			language = strings.ToLower(f[0])
		}
		if language == "mermaid" || language == "diagramm" {
			put(w, n, `<pre class="diagramm">`, esc(code), "</pre>\n")
			return ast.WalkSkipChildren, nil
		}
		first := 0
		if m := lineNumbers.FindStringSubmatch(info); m != nil {
			first = 1
			if m[1] != "" {
				first, _ = strconv.Atoi(m[1])
			}
			put(w, n, `<pre class="zeilen"><code>`, highlight(code, language, true, first), "</code></pre>\n")
		} else {
			put(w, n, `<pre><code>`, highlight(code, language, false, 0), "</code></pre>\n")
		}
		return ast.WalkSkipChildren, nil
	})
}

// highlight färbt Code ein. Es gibt nur wenige Farben, deshalb fallen
// ähnliche Bestandteile zusammen.
func highlight(code, language string, numbered bool, first int) string {
	var lines [][]chroma.Token
	if lexer := lexers.Get(language); language != "" && lexer != nil && len(code) <= maxHighlight {
		if it, err := chroma.Coalesce(lexer).Tokenise(nil, code); err == nil {
			lines = chroma.SplitTokensIntoLines(it.Tokens())
		}
	}
	var b strings.Builder
	if lines == nil {
		if !numbered {
			return esc(code)
		}
		for _, l := range strings.SplitAfter(strings.TrimSuffix(code, "\n"), "\n") {
			lines = append(lines, []chroma.Token{{Type: chroma.Text, Value: l}})
		}
	}
	for i, line := range lines {
		if i == len(lines)-1 && len(line) == 1 && strings.TrimSpace(line[0].Value) == "" || len(line) == 0 {
			break // die leere Zeile hinter dem letzten Umbruch
		}
		if numbered {
			b.WriteString(`<span data-nr="` + itoa(first+i) + `">`)
		}
		for _, t := range line {
			if class := colorOf(t.Type); class != "" {
				b.WriteString(`<span class="` + class + `">` + esc(t.Value) + `</span>`)
			} else {
				b.WriteString(esc(t.Value))
			}
		}
		if numbered {
			b.WriteString(`</span>`)
		}
	}
	return b.String()
}

func colorOf(t chroma.TokenType) string {
	switch {
	case t.InCategory(chroma.Comment):
		return "c-k" // Kommentar
	case t.InCategory(chroma.Keyword), t == chroma.NameTag, t == chroma.OperatorWord:
		return "c-w" // Schlüsselwort
	case t.InSubCategory(chroma.LiteralString), t == chroma.GenericInserted:
		return "c-t" // Text
	case t.InSubCategory(chroma.LiteralNumber), t == chroma.NameConstant, t == chroma.LiteralDate:
		return "c-z" // Zahl
	case t == chroma.NameFunction, t == chroma.NameClass, t == chroma.NameBuiltin, t == chroma.NameAttribute, t == chroma.NameDecorator,
		t == chroma.NameProperty, t.InSubCategory(chroma.GenericHeading):
		return "c-n" // Name
	case t == chroma.GenericDeleted, t == chroma.Error:
		return "c-f" // entfernt
	}
	return ""
}
