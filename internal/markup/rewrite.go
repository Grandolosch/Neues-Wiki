package markup

import (
	"bytes"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// RewriteLinks ändert die Ziele von Wiki-Links im Text. replace bekommt jedes
// Ziel und nennt das neue. Links in Codeblöcken bleiben unberührt, ebenso
// alles andere im Text.
func (r *Renderer) RewriteLinks(source []byte, replace func(target string) (string, bool)) []byte {
	body := StripFrontMatter(source)
	head := len(source) - len(body)
	doc := r.md.Parser().Parse(text.NewReader(body))
	var links []*wikiLink
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if l, ok := n.(*wikiLink); ok && entering && l.target != "" {
			links = append(links, l)
		}
		return ast.WalkContinue, nil
	})
	var out bytes.Buffer
	pos := 0
	for _, l := range links {
		next, ok := replace(l.target)
		start, stop := head+l.start, head+l.stop
		if !ok || start < pos || stop > len(source) {
			continue
		}
		out.Write(source[pos:start])
		out.WriteString(next)
		pos = stop
	}
	out.Write(source[pos:])
	return out.Bytes()
}
