// Package markup wandelt den Markdown-Text einer Seite in sicheres HTML um.
package markup

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

// Version steigt, sobald sich das erzeugte HTML ändert. Dann werden beim
// nächsten Start alle Seiten neu umgewandelt.
const Version = 1

const metaResolver = "resolver"

const descriptionLength = 160

// Heading ist ein Eintrag im Inhaltsverzeichnis.
type Heading struct {
	Level int    `json:"level"`
	ID    string `json:"id"`
	Text  string `json:"text"`
}

// Link ist ein Wiki-Link auf eine andere Seite.
type Link struct {
	Target   string // wie geschrieben, bereinigt
	Resolved string // gemeinte Seite oder, wenn sie fehlt, wie Target
}

// Result ist eine fertig umgewandelte Seite.
type Result struct {
	HTML        string
	Headings    []Heading
	Links       []Link
	Description string
}

// Renderer ist nach dem Anlegen unveränderlich und darf von mehreren
// Vorgängen gleichzeitig benutzt werden.
type Renderer struct {
	md     goldmark.Markdown
	policy *bluemonday.Policy
}

// New legt einen Renderer an.
func New(externalNewTab bool) *Renderer {
	md := goldmark.New(
		goldmark.WithExtensions(
			extension.NewTable(extension.WithTableCellAlignMethod(extension.TableCellAlignAttribute)),
			extension.Strikethrough,
			extension.Linkify,
			extension.TaskList,
		),
		goldmark.WithParserOptions(
			parser.WithAutoHeadingID(),
			parser.WithInlineParsers(
				util.Prioritized(wikiLinkParser{}, 199), // vor den normalen Links (200)
				util.Prioritized(markParser{}, 500),
			),
		),
		goldmark.WithRendererOptions(
			html.WithUnsafe(), // eingebettetes HTML prüft anschließend bluemonday
			renderer.WithNodeRenderers(
				util.Prioritized(wikiLinkRenderer{}, 500),
				util.Prioritized(markRenderer{}, 500),
			),
		),
	)
	return &Renderer{md: md, policy: newPolicy(externalNewTab)}
}

func newPolicy(externalNewTab bool) *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.RequireNoFollowOnLinks(false)
	p.AddTargetBlankToFullyQualifiedLinks(externalNewTab)
	p.AllowAttrs("id").Matching(regexp.MustCompile(`^[\p{L}\p{N}_-]+$`)).OnElements("h1", "h2", "h3", "h4", "h5", "h6")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^fehlt$`)).OnElements("a")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^language-[\w+#-]+$`)).OnElements("code")
	p.AllowAttrs("align").Matching(regexp.MustCompile(`^(left|right|center)$`)).OnElements("th", "td")
	p.AllowAttrs("type").Matching(regexp.MustCompile(`^checkbox$`)).OnElements("input")
	p.AllowAttrs("checked", "disabled").OnElements("input")
	p.AllowElements("mark", "kbd")
	return p
}

// Render wandelt den Text einer Seite um. Angaben am Anfang der Datei
// (zwischen zwei Zeilen mit ---) gehören nicht zum sichtbaren Text.
func (r *Renderer) Render(source []byte, res *pages.Resolver) (Result, error) {
	body := StripFrontMatter(source)
	doc := r.md.Parser().Parse(text.NewReader(body), parser.WithContext(parser.NewContext(parser.WithIDs(&headingIDs{used: map[string]bool{}}))))
	doc.OwnerDocument().AddMeta(metaResolver, res)

	var out Result
	seen := map[string]bool{}
	err := ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *wikiLink:
			if n.target != "" && !seen[pages.Key(n.target)] {
				seen[pages.Key(n.target)] = true
				path, _ := res.Resolve(n.target)
				out.Links = append(out.Links, Link{Target: n.target, Resolved: path})
			}
		case *ast.Heading:
			if id, ok := n.AttributeString("id"); ok {
				out.Headings = append(out.Headings, Heading{Level: n.Level, ID: string(id.([]byte)), Text: plainText(n, body)})
			}
		case *ast.Paragraph:
			if out.Description == "" && n.Parent().Kind() == ast.KindDocument {
				out.Description = shorten(plainText(n, body), descriptionLength)
			}
		case *ast.Image:
			n.SetAttributeString("loading", []byte("lazy"))
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		return out, err
	}

	var buf bytes.Buffer
	if err := r.md.Renderer().Render(&buf, body, doc); err != nil {
		return out, fmt.Errorf("markdown: %w", err)
	}
	out.HTML = r.policy.Sanitize(buf.String())
	return out, nil
}

// StripFrontMatter entfernt den Kopf mit den Eigenschaften.
func StripFrontMatter(src []byte) []byte {
	src = bytes.TrimPrefix(src, []byte("\xef\xbb\xbf"))
	line, rest, ok := bytes.Cut(src, []byte("\n"))
	if !ok || string(bytes.TrimRight(line, " \r")) != "---" {
		return src
	}
	for len(rest) > 0 {
		line, rest, _ = bytes.Cut(rest, []byte("\n"))
		if string(bytes.TrimRight(line, " \r")) == "---" {
			return rest
		}
	}
	return src // kein Ende gefunden: lieber alles zeigen als Text verschlucken
}

// Slug macht aus einer Überschrift ihr Sprungziel. Umlaute bleiben erhalten.
func Slug(heading string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(pages.Clean(strings.ReplaceAll(heading, "/", " "))) {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '_':
			b.WriteRune(r)
		case r == ' ', r == '-':
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

// headingIDs vergibt je Seite eindeutige Sprungziele.
type headingIDs struct{ used map[string]bool }

func (h *headingIDs) Generate(value []byte, _ ast.NodeKind) []byte {
	base := Slug(string(value))
	if base == "" {
		base = "abschnitt"
	}
	id := base
	for i := 2; h.used[id]; i++ {
		id = fmt.Sprintf("%s-%d", base, i)
	}
	h.used[id] = true
	return []byte(id)
}

func (h *headingIDs) Put(value []byte) { h.used[string(value)] = true }

func plainText(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch c := c.(type) {
		case *ast.Text:
			b.Write(util.UnescapePunctuations(c.Segment.Value(src)))
			if c.SoftLineBreak() || c.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(c.Value)
		case *ast.AutoLink:
			b.Write(c.Label(src))
		case *wikiLink:
			b.WriteString(c.label)
		}
		return ast.WalkContinue, nil
	})
	return strings.Join(strings.Fields(b.String()), " ")
}

func shorten(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	cut := string(r[:limit])
	if i := strings.LastIndexByte(cut, ' '); i > 0 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:.") + " …"
}
