// Package markup wandelt den Markdown-Text einer Seite in sicheres HTML um.
package markup

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"time"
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
	"github.com/Grandolosch/Neues-Wiki/internal/properties"
)

// Version steigt, sobald sich das erzeugte HTML ändert. Dann werden beim
// nächsten Start alle Seiten neu umgewandelt.
const Version = 4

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
	Places   []Place
}

// Place ist eine Stelle, an der ein Link steht. Im HTML ist sie das
// Sprungziel PlacePrefix mit der Nummer.
type Place struct {
	Nr   int // zählt alle Links der Seite, ab 1
	Line int // Zeile im Text, ab 1
}

// PlacePrefix beginnt das Sprungziel eines Links.
const PlacePrefix = "verweis-"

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
	opt    Options
}

// New legt einen Renderer an.
func New(opt Options) *Renderer {
	if opt.Location == nil {
		opt.Location = time.UTC
	}
	md := goldmark.New(
		goldmark.WithExtensions(
			extension.NewTable(extension.WithTableCellAlignMethod(extension.TableCellAlignAttribute)),
			extension.Strikethrough,
			extension.Linkify,
			extension.TaskList,
			extension.Footnote,
		),
		goldmark.WithParserOptions(
			parser.WithAutoHeadingID(),
			parser.WithBlockParsers(
				util.Prioritized(blockParser{}, 50),
				util.Prioritized(embedParser{}, 50),
				util.Prioritized(mathBlockParser{}, 50),
				util.Prioritized(remarksParser{}, 50),
				util.Prioritized(abbrParser{}, 50), // vor Listen und Trennlinien
			),
			parser.WithInlineParsers(
				util.Prioritized(citationParser{}, 150),
				util.Prioritized(wikiLinkParser{opt.LabelFirst}, 199), // vor den normalen Links (200)
				util.Prioritized(fileEmbedParser{wikiLinkParser{opt.LabelFirst}}, 198),
				util.Prioritized(remarkParser{}, 190),
				util.Prioritized(mathParser{}, 180),
				util.Prioritized(markParser{}, 500),
			),
		),
		goldmark.WithRendererOptions(
			html.WithUnsafe(), // eingebettetes HTML prüft anschließend bluemonday
			renderer.WithNodeRenderers(
				util.Prioritized(wikiLinkRenderer{}, 100),
				util.Prioritized(markRenderer{}, 100),
				util.Prioritized(blockRenderer{}, 100),
				util.Prioritized(embedRenderer{}, 100),
				util.Prioritized(mathRenderer{}, 100),
				util.Prioritized(notesRenderer{}, 100),
				util.Prioritized(codeRenderer{}, 100),
				util.Prioritized(filesRenderer{}, 100),
				util.Prioritized(obsidianRenderer{}, 100),
			),
		),
	)
	return &Renderer{md: md, policy: newPolicy(opt.ExternalNewTab), opt: opt}
}

func newPolicy(externalNewTab bool) *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.RequireNoFollowOnLinks(false)
	p.AddTargetBlankToFullyQualifiedLinks(externalNewTab)
	p.AllowAttrs("id").Matching(regexp.MustCompile(`^[\p{L}\p{N}_-]+$`)).OnElements("h1", "h2", "h3", "h4", "h5", "h6")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^fehlt$`)).OnElements("a")
	p.AllowAttrs("id").Matching(regexp.MustCompile(`^` + PlacePrefix + `\d+$`)).OnElements("a")
	p.AllowAttrs("align").Matching(regexp.MustCompile(`^(left|right|center)$`)).OnElements("th", "td")
	p.AllowAttrs("type").Matching(regexp.MustCompile(`^checkbox$`)).OnElements("input")
	p.AllowAttrs("checked", "disabled").OnElements("input")
	p.AllowElements("mark", "kbd")
	return p
}

// ownMarks ersetzt die Zeichen, mit denen dieses Paket eigenes HTML
// kennzeichnet. Gleich lange Zeichen lassen alle Stellen im Text gültig.
var ownMarks = strings.NewReplacer(markOpen, "\uFFFD", markClose, "\uFFFD")

func (r *Renderer) parse(body []byte) (ast.Node, parser.Context) {
	pc := parser.NewContext(parser.WithIDs(&headingIDs{used: map[string]bool{}}))
	return r.md.Parser().Parse(text.NewReader(body), parser.WithContext(pc)), pc
}

// Headings liest nur die Überschriften eines Texts.
func (r *Renderer) Headings(source []byte) []Heading {
	body := StripFrontMatter(source)
	doc, _ := r.parse(body)
	return headings(doc, body)
}

func headings(doc ast.Node, body []byte) []Heading {
	var out []Heading
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if h, ok := n.(*ast.Heading); ok && entering {
			if id, ok := h.AttributeString("id"); ok {
				out = append(out, Heading{Level: h.Level, ID: string(id.([]byte)), Text: plainText(h, body)})
			}
		}
		return ast.WalkContinue, nil
	})
	return out
}

// Render wandelt den Text einer Seite um. Angaben am Anfang der Datei
// (zwischen zwei Zeilen mit ---) gehören nicht zum sichtbaren Text.
func (r *Renderer) Render(source []byte, env Env) (Result, error) {
	body := StripFrontMatter(source)
	if bytes.Contains(body, []byte("\xee\x80")) {
		body = []byte(ownMarks.Replace(string(body)))
	}
	doc, pc := r.parse(body)
	st := &state{env: env, opt: r.opt}
	doc.OwnerDocument().AddMeta(metaState, st)
	alerts(doc, body)
	pairs(doc, body)
	st.citations(doc, body)
	list, _ := pc.Get(abbrKey).(map[string]string)

	out := Result{Headings: headings(doc, body)}
	seen := map[string]int{}
	count := 0
	lines := lineCounter{src: source, skipped: len(source) - len(body)}
	err := ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *wikiLink:
			if n.target != "" && !st.isFile(n) {
				key := pages.Key(n.target)
				at, ok := seen[key]
				if !ok {
					at = len(out.Links)
					seen[key] = at
					path, _ := env.Resolve(n.target)
					out.Links = append(out.Links, Link{Target: n.target, Resolved: path})
				}
				count++
				n.nr = count
				out.Links[at].Places = append(out.Links[at].Places, Place{Nr: count, Line: lines.at(n.start)})
			}
		case *ast.Paragraph:
			if out.Description == "" && n.Parent().Kind() == ast.KindDocument {
				out.Description = shorten(plainText(n, body), descriptionLength)
			}
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		return out, err
	}
	abbreviations(doc, body, list)

	var buf bytes.Buffer
	if err := r.md.Renderer().Render(&buf, body, doc); err != nil {
		return out, fmt.Errorf("markdown: %w", err)
	}
	out.HTML = st.fill(r.policy.Sanitize(buf.String()))
	return out, nil
}

// lineCounter zählt Zeilen. Gefragt wird meist der Reihe nach, dann liest er
// den Text nur einmal.
type lineCounter struct {
	src            []byte
	skipped        int // Länge des Kopfs, den der Text nicht enthält
	offset, passed int
}

func (l *lineCounter) at(pos int) int {
	pos = min(pos+l.skipped, len(l.src))
	if pos < l.offset {
		l.offset, l.passed = 0, 0
	}
	l.passed += bytes.Count(l.src[l.offset:pos], []byte("\n"))
	l.offset = pos
	return l.passed + 1
}

// StripFrontMatter entfernt den Kopf mit den Eigenschaften.
func StripFrontMatter(src []byte) []byte {
	head, _ := properties.Split(string(src))
	return bytes.TrimPrefix(src[len(head):], []byte("\xef\xbb\xbf"))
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
		case *math:
			b.Write(c.tex)
		case *abbr:
			b.WriteString(c.short)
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
