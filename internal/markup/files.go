package markup

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

// widest ist die größte Breite, in der Bilder im Text ankommen. Das reicht
// für scharfe Bildschirme. Das Original ist einen Klick entfernt.
const widest = 1400

// Ref zerlegt einen Verweis in Seite und Dateiname. join steht dazwischen:
// Neben Seite/bild.png gilt auch der Weg im Ordner, Seite.dateien/bild.png.
func Ref(ref string) (page, join, name string) {
	i := strings.LastIndexByte(ref, '/')
	if i < 0 {
		return "", "", ref
	}
	page, join, name = ref[:i], "/", ref[i+1:]
	if cut := len(page) - len(pages.FilesSuffix); cut > 0 && strings.EqualFold(page[cut:], pages.FilesSuffix) {
		page, join = page[:cut], pages.FilesSuffix+"/"
	}
	return page, join, name
}

// localRef liest das Ziel eines Links oder Bilds als Verweis auf einen
// Anhang. Webadressen und Sprungziele sind keine.
func localRef(dest []byte) (string, bool) {
	s := string(util.UnescapePunctuations(util.ResolveEntityNames(util.ResolveNumericReferences(dest))))
	if s == "" || strings.IndexByte("/#?", s[0]) >= 0 || strings.Contains(s, "://") || strings.HasPrefix(strings.ToLower(s), "mailto:") ||
		strings.HasPrefix(strings.ToLower(s), "data:") || strings.HasPrefix(strings.ToLower(s), "javascript:") {
		return "", false
	}
	if u, err := url.PathUnescape(s); err == nil {
		s = u
	}
	s, _, _ = strings.Cut(s, "#")
	s = strings.TrimPrefix(s, "./")
	return s, s != ""
}

// file sucht den Anhang zu einem Verweis.
func (st *state) file(ref string) (File, bool) {
	page, _, name := Ref(pages.Clean(ref))
	return st.env.File(page, name)
}

var sizeSuffix = regexp.MustCompile(`^(.*)\|\s*(\d{1,4})?\s*(?:x\s*(\d{1,4}))?\s*$`)

// imageSize trennt die Größe vom Ersatztext: ![Text|300], |300x200 oder |x200.
func imageSize(alt string) (text string, width, height int) {
	m := sizeSuffix.FindStringSubmatch(alt)
	if m == nil || m[2] == "" && m[3] == "" {
		return alt, 0, 0
	}
	width, _ = strconv.Atoi(m[2])
	height, _ = strconv.Atoi(m[3])
	return strings.TrimSpace(m[1]), width, height
}

// fit berechnet die angezeigte Größe. Die Maße sind Höchstwerte: Das
// Seitenverhältnis bleibt, und nichts wird vergrößert.
func fit(w, h, wantW, wantH int) (int, int) {
	switch {
	case w == 0 || h == 0:
		return wantW, wantH
	case wantW > 0 && wantH > 0 && w*wantH < h*wantW: // die Höhe ist die engere Grenze
		return fit(w, h, 0, wantH)
	case wantW > 0:
		wantW = min(wantW, w)
		return wantW, max(1, (h*wantW+w/2)/w)
	case wantH > 0:
		wantH = min(wantH, h)
		return max(1, (w*wantH+h/2)/h), wantH
	}
	return w, h
}

// Scaled ist die Adresse eines Bilds in mindestens dieser Breite. Es gibt nur
// Stufen von 40 Punkten, damit nicht beliebig viele Fassungen entstehen.
func (f File) Scaled(width int) string {
	width = (width + 39) / 40 * 40
	if f.Width == 0 || width >= f.Width || Ext(f.Name) == "gif" {
		return f.URL()
	}
	return f.URL() + "&b=" + itoa(width)
}

// ImageTag baut das HTML für ein angehängtes Bild.
func (f File) ImageTag(alt, title string, wantW, wantH int) string {
	w, h := fit(f.Width, f.Height, wantW, wantH)
	src, set := f.URL(), ""
	if f.Width > 0 {
		src = f.Scaled(min(w, widest))
		if wantW > 0 || wantH > 0 {
			if twice := f.Scaled(2 * w); twice != src {
				set = src + " 1x, " + twice + " 2x"
			}
		}
	}
	size := ""
	if w > 0 {
		size = attr("width", itoa(w))
	}
	if h > 0 {
		size += attr("height", itoa(h))
	}
	return `<img src="` + esc(src) + `"` + attr("srcset", set) + size + ` alt="` + esc(alt) + `"` + attr("title", title) + ` loading="lazy">`
}

type filesRenderer struct{}

func (filesRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindImage, renderImage)
	reg.Register(ast.KindLink, renderLink)
}

func insideLink(n ast.Node) bool {
	for p := n.Parent(); p != nil && p.Type() == ast.TypeInline; p = p.Parent() {
		if p.Kind() == ast.KindLink {
			return true
		}
	}
	return false
}

func renderImage(w util.BufWriter, src []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.Image)
	alt, width, height := imageSize(plainText(n, src))
	title := string(util.UnescapePunctuations(n.Title))
	st := stateOf(n)
	if ref, ok := localRef(n.Destination); ok {
		put(w, n, st.show(ref, alt, title, width, height, insideLink(n)))
		return ast.WalkSkipChildren, nil
	}
	put(w, n, webImage(string(util.URLEscape(n.Destination, true)), alt, title, width, height))
	return ast.WalkSkipChildren, nil
}

func webImage(address, alt, title string, width, height int) string {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "" && u.Scheme != "https" && u.Scheme != "http" {
		return esc(alt)
	}
	size := ""
	if width > 0 {
		size = attr("width", itoa(width))
	}
	if height > 0 {
		size += attr("height", itoa(height))
	}
	return `<img src="` + esc(address) + `"` + size + ` alt="` + esc(alt) + `"` + attr("title", title) + ` loading="lazy" referrerpolicy="no-referrer">`
}

// show zeigt einen Anhang so, wie es zu seiner Art passt.
func (st *state) show(ref, alt, title string, width, height int, linked bool) string {
	f, ok := st.file(ref)
	if !ok {
		return st.missing(ref)
	}
	switch class, _ := TypeOf(f.Name); class {
	case Image:
		img := f.ImageTag(alt, title, width, height)
		if shown, _ := fit(f.Width, f.Height, width, height); linked || f.Width <= min(shown, widest) {
			return img
		}
		return `<a class="bildlink" href="` + esc(f.URL()) + `">` + img + `</a>`
	case Video, Audio:
		return player(f.URL(), class, width, embedOptions{}, alt)
	}
	if alt == "" {
		alt = f.Name
	}
	return `<a href="` + esc(f.URL()) + `">` + esc(alt) + `</a>`
}

func (st *state) missing(ref string) string {
	return `<span class="fehlt" title="Datei noch nicht vorhanden">` + esc(ref) + `</span>`
}

func renderLink(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*ast.Link)
	if !entering {
		_, _ = w.WriteString("</a>")
		return ast.WalkContinue, nil
	}
	dest := string(util.URLEscape(n.Destination, true))
	class := ""
	if ref, ok := localRef(n.Destination); ok {
		if f, found := stateOf(n).file(ref); found {
			dest = f.URL()
		} else if page, exists := stateOf(n).env.Resolve(ref); exists {
			dest = pages.URL(page)
		} else {
			class = ` class="fehlt" title="Datei noch nicht vorhanden"`
			dest = ""
		}
	}
	title := ""
	if n.Title != nil && class == "" {
		title = attr("title", string(util.UnescapePunctuations(n.Title)))
	}
	_, _ = w.WriteString(`<a href="` + esc(dest) + `"` + class + title + `>`)
	return ast.WalkContinue, nil
}
