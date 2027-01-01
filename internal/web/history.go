package web

import (
	"cmp"
	"html/template"
	"net/http"
	"strconv"

	"github.com/Grandolosch/Neues-Wiki/internal/markup"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/textdiff"
	"github.com/Grandolosch/Neues-Wiki/internal/versions"
	"github.com/Grandolosch/Neues-Wiki/internal/wiki"
)

const (
	changesPerPage = 50
	filesPerChange = 25 // so viele Vergleiche zeigt eine Änderung auf einmal
	filesInList    = 8
)

// changeItem ist eine Zeile in einem Verlauf.
type changeItem struct {
	versions.Change
	Shown []fileItem
	More  int // weitere betroffene Seiten
	// Nur im Verlauf einer Seite:
	File    fileItem
	Current bool
}

type fileItem struct {
	versions.FileChange
	Action string
	Exists bool
	Label  string // Name für die Anzeige, bei Anhängen mit ihrer Seite
	URL    string
}

func (f fileItem) Path() string {
	if f.NewPath != "" {
		return f.NewPath
	}
	return f.OldPath
}

func (s *Server) item(f versions.FileChange) fileItem {
	out := fileItem{FileChange: f}
	switch {
	case f.OldPath == "":
		out.Action = "neu"
	case f.NewPath == "":
		out.Action = "gelöscht"
	case f.OldPath != f.NewPath:
		out.Action = "umbenannt"
	default:
		out.Action = "geändert"
	}
	if f.Owner != 0 {
		page, _ := s.wiki.Versions.PagePath(f.Owner)
		_, out.Exists = s.wiki.Versions.File(f.ID)
		out.Label, out.URL = page+": "+out.Path(), "/-/anhang/"+strconv.FormatInt(f.ID, 10)
		return out
	}
	_, out.Exists = s.wiki.Versions.Find(out.Path())
	out.Label, out.URL = out.Path(), pages.URL(out.Path())
	return out
}

// newestFirst blättert durch n Einträge, beginnend beim letzten.
func (v *view) newestFirst(n, page, size int) (from, to int) {
	v.paginateBy(n, page, size)
	from = max(0, n-(page-1)*size)
	return from, max(0, from-size)
}

func (s *Server) changes(w http.ResponseWriter, r *http.Request) {
	v := s.newView(r, "Änderungsverlauf")
	from, to := v.newestFirst(s.wiki.Versions.Head(), pageNumber(r), changesPerPage)
	var items []changeItem
	for nr := from; nr > to; nr-- {
		c, _ := s.wiki.Versions.Change(nr)
		it := changeItem{Change: c}
		for i, f := range c.Files {
			if i == filesInList {
				it.More = len(c.Files) - i
				break
			}
			it.Shown = append(it.Shown, s.item(f))
		}
		items = append(items, it)
	}
	v.NoIndex, v.Data = true, items
	s.render(w, r, http.StatusOK, "aenderungen.html", v)
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	path := pages.Clean(r.PathValue("path"))
	var id int64
	f, exists := s.wiki.Versions.Find(path)
	if exists {
		id, path = f.ID, f.Path
	} else {
		var ok bool
		if id, ok = s.wiki.Versions.FindDeleted(path); !ok {
			s.notFound(w, r, path)
			return
		}
	}
	h := s.wiki.Versions.History(id)
	v := s.newView(r, "Versionen von „"+pages.Base(path)+"“")
	from, to := v.newestFirst(len(h), pageNumber(r), changesPerPage)
	var items []changeItem
	for i := from; i > to; i-- {
		c, f, _ := s.wiki.Versions.At(id, h[i-1])
		items = append(items, changeItem{Change: c, File: s.item(f), Current: exists && i == len(h)})
	}
	if exists {
		v.Actions, v.Path = s.pageActions(r, path), path
	}
	v.NoIndex = true
	v.Data = map[string]any{"ID": id, "Items": items}
	s.render(w, r, http.StatusOK, "verlauf.html", v)
}

type fileDiff struct {
	fileItem
	Rows     []textdiff.Row
	Old, New *markup.File // nur bei Anhängen
	OldNr    int          // Änderung, aus der Old stammt
}

// attachmentDiff stellt zwei Fassungen eines Anhangs gegenüber.
func (s *Server) attachmentDiff(f versions.FileChange, nr int) fileDiff {
	out := fileDiff{fileItem: s.item(f)}
	version := func(at int) *markup.File {
		c, f, ok := s.wiki.Versions.At(f.ID, at)
		if !ok || f.NewHash == "" {
			return nil
		}
		info := s.wiki.FileInfo(versions.File{ID: f.ID, Path: f.NewPath, Hash: f.NewHash, Nr: c.Nr, Owner: f.Owner, Size: f.Size})
		return &info
	}
	out.New = version(nr)
	if f.OldHash != f.NewHash {
		for _, h := range s.wiki.Versions.History(f.ID) {
			if h < nr {
				out.OldNr = h
			}
		}
		out.Old = version(out.OldNr)
	}
	return out
}

func (s *Server) diff(oldHash, newHash string) ([]textdiff.Row, error) {
	if oldHash == newHash {
		return nil, nil
	}
	before, err := s.wiki.Text(oldHash)
	if err != nil {
		return nil, err
	}
	after, err := s.wiki.Text(newHash)
	if err != nil {
		return nil, err
	}
	return textdiff.Compare(before, after, diffContext), nil
}

func (s *Server) change(w http.ResponseWriter, r *http.Request) {
	s.showChange(w, r, "", http.StatusOK)
}

func (s *Server) showChange(w http.ResponseWriter, r *http.Request, trouble string, status int) {
	nr, _ := strconv.Atoi(r.PathValue("nr"))
	c, ok := s.wiki.Versions.Change(nr)
	if !ok {
		s.notFound(w, r, "")
		return
	}
	v := s.newView(r, "Änderung "+strconv.Itoa(nr))
	page := pageNumber(r)
	v.paginateBy(len(c.Files), page, filesPerChange)
	first := min(len(c.Files), (page-1)*filesPerChange)
	last := min(len(c.Files), first+filesPerChange)
	var diffs []fileDiff
	for _, f := range c.Files[first:last] {
		if f.Owner != 0 {
			diffs = append(diffs, s.attachmentDiff(f, nr))
			continue
		}
		rows, err := s.diff(f.OldHash, f.NewHash)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		diffs = append(diffs, fileDiff{fileItem: s.item(f), Rows: rows})
	}
	v.NoIndex, v.Problem = true, trouble
	v.Data = map[string]any{"Change": c, "Files": diffs, "Head": s.wiki.Versions.Head()}
	s.render(w, r, status, "aenderung.html", v)
}

func (s *Server) revert(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	nr, _ := strconv.Atoi(r.PathValue("nr"))
	c, err := s.wiki.Revert(r.Context(), s.author(r), nr, r.PostFormValue("nachricht"))
	if err != nil {
		text, status := problem(r, err)
		s.showChange(w, r, text, status)
		return
	}
	s.redirect(w, r, "/-/aenderung/"+strconv.Itoa(c.Nr), "zurueck")
}

// version liest eine alte Fassung aus der Adresse.
func (s *Server) version(r *http.Request) (versions.Change, versions.FileChange, bool) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	nr, _ := strconv.Atoi(r.PathValue("nr"))
	c, f, ok := s.wiki.Versions.At(id, nr)
	return c, f, ok && f.Owner == 0 && f.NewHash != ""
}

func (s *Server) compare(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	x, _ := strconv.Atoi(r.URL.Query().Get("von"))
	y, _ := strconv.Atoi(r.URL.Query().Get("bis"))
	if x > y {
		x, y = y, x
	}
	before, old, ok1 := s.wiki.Versions.At(id, x)
	after, cur, ok2 := s.wiki.Versions.At(id, y)
	if !ok1 || !ok2 || cur.Owner != 0 {
		s.notFound(w, r, "")
		return
	}
	rows, err := s.diff(old.NewHash, cur.NewHash)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	f := s.item(cur)
	v := s.newView(r, "Vergleich: "+pages.Base(f.Path()))
	v.NoIndex = true
	v.Data = map[string]any{"Before": before, "After": after, "Old": s.item(old), "New": f, "Rows": rows, "Same": old.NewHash == cur.NewHash}
	s.render(w, r, http.StatusOK, "gegenueber.html", v)
}

func (s *Server) lastPath(id int64) string {
	path, _ := s.wiki.Versions.PagePath(id)
	return path
}

func (s *Server) oldVersion(w http.ResponseWriter, r *http.Request) {
	c, f, ok := s.version(r)
	if !ok {
		s.notFound(w, r, "")
		return
	}
	text, err := s.wiki.Text(f.NewHash)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out, err := s.wiki.Render(cmp.Or(s.lastPath(f.ID), f.NewPath), []byte(text))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := s.newView(r, pages.Base(f.NewPath))
	v.Content = template.HTML(out.HTML) //nolint:gosec // in markup geprüft und bereinigt
	v.Headings = toc(out.Headings)
	v.NoIndex = true
	data := map[string]any{"Change": c, "File": s.item(f)}
	if cur, ok := s.wiki.Versions.File(f.ID); ok {
		data["Now"] = cur
		if s.mayEdit(r, cur.Path) {
			v.Actions.Edit = "/-/bearbeiten" + pages.URL(cur.Path)
		}
	}
	v.Data = data
	s.render(w, r, http.StatusOK, "alteversion.html", v)
}

func (s *Server) writeSource(w http.ResponseWriter, r *http.Request, hash string) {
	text, err := s.wiki.Text(hash)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
	_, _ = w.Write([]byte(text))
}

func (s *Server) source(w http.ResponseWriter, r *http.Request) {
	f, ok := s.wiki.Versions.Find(r.PathValue("path"))
	if !ok {
		s.notFound(w, r, pages.Clean(r.PathValue("path")))
		return
	}
	text, err := s.wiki.Text(f.Hash)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := s.newView(r, "Quelltext von „"+pages.Base(f.Path)+"“")
	v.Actions, v.Path, v.NoIndex, v.Data = s.pageActions(r, f.Path), f.Path, true, text
	s.render(w, r, http.StatusOK, "quelltext.html", v)
}

func (s *Server) oldSource(w http.ResponseWriter, r *http.Request) {
	_, f, ok := s.version(r)
	if !ok {
		s.notFound(w, r, "")
		return
	}
	s.writeSource(w, r, f.NewHash)
}

type blameRow struct {
	wiki.BlameLine
	Line   int
	Change *versions.Change // nur in der ersten Zeile eines Blocks
}

func (s *Server) blame(w http.ResponseWriter, r *http.Request) {
	f, ok := s.wiki.Versions.Find(r.PathValue("path"))
	if !ok {
		s.notFound(w, r, pages.Clean(r.PathValue("path")))
		return
	}
	lines, err := s.wiki.Blame(f.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	rows := make([]blameRow, len(lines))
	for i, l := range lines {
		rows[i] = blameRow{BlameLine: l, Line: i + 1}
		if i == 0 || lines[i-1].Nr != l.Nr {
			c, _ := s.wiki.Versions.Change(l.Nr)
			rows[i].Change = &c
		}
	}
	v := s.newView(r, "Zeilenherkunft von „"+pages.Base(f.Path)+"“")
	v.Actions, v.Path, v.NoIndex = s.pageActions(r, f.Path), f.Path, true
	v.Data = map[string]any{"ID": f.ID, "Rows": rows}
	s.render(w, r, http.StatusOK, "herkunft.html", v)
}

type deviationItem struct {
	wiki.Deviation
	Rows []textdiff.Row
}

func (s *Server) deviations(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	v := s.newView(r, "Außerhalb geänderte Dateien")
	status := http.StatusOK
	if r.Method == http.MethodPost {
		err := r.ParseForm()
		notice := "uebernommen"
		if err == nil {
			choice := r.PostForm["datei"]
			if r.PostFormValue("alle") != "" {
				choice = nil
				for _, d := range s.wiki.Deviations() {
					choice = append(choice, d.Token())
				}
			}
			if r.PostFormValue("tun") == "verwerfen" {
				notice = "verworfen"
				err = s.wiki.Discard(choice)
			} else {
				err = s.wiki.Adopt(r.Context(), s.author(r), choice, r.PostFormValue("nachricht"))
			}
		}
		if err == nil {
			s.redirect(w, r, "/-/abweichungen", notice)
			return
		}
		v.Problem, status = problem(r, err)
	}
	list := s.wiki.Deviations()
	page := pageNumber(r)
	v.paginateBy(len(list), page, filesPerChange)
	first := min(len(list), (page-1)*filesPerChange)
	last := min(len(list), first+filesPerChange)
	var items []deviationItem
	for _, d := range list[first:last] {
		before, err := s.wiki.Text(d.Old)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		after, err := s.wiki.DiskText(d)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		items = append(items, deviationItem{d, textdiff.Compare(before, after, diffContext)})
	}
	v.NoIndex, v.Data = true, items
	s.render(w, r, status, "abweichungen.html", v)
}
