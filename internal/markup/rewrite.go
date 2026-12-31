package markup

import (
	"bytes"
	"slices"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/util"
)

// Replace nennt zu einem alten Ziel das neue. ok ist falsch, wenn es bleibt.
type Replace func(old string) (next string, ok bool)

type edit struct {
	start, stop int
	text        string
}

// Rewrite ändert Verweise im Text: links die Ziele von Wiki-Links, files die
// Verweise auf Anhänge. Beides darf nil sein. Codeblöcke und alles andere im
// Text bleiben unberührt.
func (r *Renderer) Rewrite(source []byte, links, files Replace) []byte {
	body := StripFrontMatter(source)
	head := len(source) - len(body)
	doc, _ := r.parse(body)
	var edits []edit
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *wikiLink:
			if links != nil && n.target != "" {
				if next, ok := links(n.target); ok {
					edits = append(edits, edit{n.start, n.stop, next})
				}
			}
		case *embed:
			if o, ok := n.options["datei"]; files != nil && ok {
				if next, ok := files(o.value); ok {
					edits = append(edits, edit{o.start, o.stop, quote(next)})
				}
			}
			if o, ok := n.options["ordner"]; links != nil && ok {
				if next, ok := links(o.value); ok {
					edits = append(edits, edit{o.start, o.stop, quote(next)})
				}
			}
		case *fileEmbed:
			if files != nil {
				if next, ok := files(n.ref); ok {
					edits = append(edits, edit{n.start, n.stop, next})
				}
			}
		case *ast.Link:
			edits = append(edits, destination(n, n.Destination, body, files)...)
		case *ast.Image:
			edits = append(edits, destination(n, n.Destination, body, files)...)
		}
		return ast.WalkContinue, nil
	})
	slices.SortFunc(edits, func(a, b edit) int { return a.start - b.start })
	var out bytes.Buffer
	pos := 0
	for _, e := range edits {
		start, stop := head+e.start, head+e.stop
		if start < pos || stop > len(source) {
			continue
		}
		out.Write(source[pos:start])
		out.WriteString(e.text)
		pos = stop
	}
	out.Write(source[pos:])
	return out.Bytes()
}

// destination sucht das Ziel eines Links im Text und ersetzt es.
func destination(n ast.Node, dest, body []byte, files Replace) []edit {
	ref, ok := localRef(dest)
	if files == nil || !ok || n.Pos() < 0 {
		return nil
	}
	next, ok := files(ref)
	if !ok {
		return nil
	}
	// Vor dem Ziel steht ]( und dazwischen höchstens Leerraum und <.
	for at := n.Pos(); at < len(body); {
		i := bytes.Index(body[at:], []byte("]("))
		if i < 0 {
			return nil
		}
		at += i + 2
		start := at
		for start < len(body) && util.IsSpace(body[start]) {
			start++
		}
		angle := start < len(body) && body[start] == '<'
		if angle {
			start++
		}
		if !bytes.HasPrefix(body[start:], dest) {
			continue
		}
		stop := start + len(dest)
		if angle {
			return []edit{{start - 1, stop + 1, LinkTarget(next)}}
		}
		return []edit{{start, stop, LinkTarget(next)}}
	}
	return nil
}

// LinkTarget schreibt einen Verweis so, dass er in ![…](…) gültig ist.
func LinkTarget(ref string) string {
	if strings.ContainsAny(ref, " ()%&\\") {
		return "<" + strings.NewReplacer("%", "%25", `\`, `\\`).Replace(ref) + ">"
	}
	return ref
}
