package web

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Grandolosch/Neues-Wiki/internal/markup"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/versions"
	"github.com/Grandolosch/Neues-Wiki/internal/wiki"
)

const (
	filesPerUpload = 200
	transferTime   = time.Hour // so lange darf eine Übertragung dauern
	pagesInPicker  = 50
)

// patience erlaubt langsame Übertragungen großer Dateien. Sonst gelten die
// kurzen Fristen des Servers.
func patience(w http.ResponseWriter) {
	c := http.NewResponseController(w)
	_ = c.SetReadDeadline(time.Now().Add(transferTime))
	_ = c.SetWriteDeadline(time.Now().Add(transferTime))
}

// file liefert die aktuelle Fassung eines Anhangs. Wie bei Seiten gilt das
// Leserecht, und Bilder im Impressum sind immer sichtbar.
func (s *Server) file(w http.ResponseWriter, r *http.Request) {
	owner, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	page, _ := s.wiki.Versions.PagePath(owner)
	if !s.allowed(r, toRead) && !s.alwaysReadable(page) {
		s.deny(w, r, toRead)
		return
	}
	f, ok := s.wiki.Versions.FindAttachment(owner, r.PathValue("name"))
	if !ok {
		s.notFound(w, r, "")
		return
	}
	s.sendFile(w, r, f.Hash, f.Path)
}

// oldFile liefert eine bestimmte Fassung.
func (s *Server) oldFile(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	nr, _ := strconv.Atoi(r.PathValue("nr"))
	_, f, ok := s.wiki.Versions.At(id, nr)
	if !ok || f.Owner == 0 || f.NewHash == "" {
		s.notFound(w, r, "")
		return
	}
	s.sendFile(w, r, f.NewHash, f.NewPath)
}

func (s *Server) sendFile(w http.ResponseWriter, r *http.Request, hash, name string) {
	q := r.URL.Query()
	h := w.Header()
	_, kind := markup.TypeOf(name)
	var content *os.File
	var err error
	tag := hash[:16]
	if width, _ := strconv.Atoi(q.Get("b")); width > 0 {
		content, err = s.wiki.Thumb(hash, name, width)
		if err == nil {
			kind = "image/jpeg"
			if strings.HasSuffix(content.Name(), ".png") {
				kind = "image/png"
			}
			tag += "-" + strconv.Itoa(width)
		} else if !errors.Is(err, wiki.ErrNoThumb) {
			s.fail(w, r, err)
			return
		}
	}
	if content == nil {
		if content, err = s.wiki.Versions.OpenRaw(hash); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	defer content.Close()
	patience(w)
	// Eine Datei darf auf dieser Adresse nie als Seite des Wikis laufen.
	switch {
	case kind == "" || q.Has("laden"):
		if kind == "" {
			kind = "application/octet-stream"
		}
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	case kind == "application/pdf":
		h.Del("Content-Security-Policy") // sonst bleibt die Anzeige im Browser leer
	default:
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; media-src 'self'; sandbox")
	}
	h.Set("Content-Type", kind)
	h.Set("X-Robots-Tag", "noindex")
	h.Set("ETag", `"`+tag+`"`)
	h.Set("Cache-Control", "private, no-cache")
	if v := q.Get("v"); v != "" && strings.HasPrefix(hash, v) {
		h.Set("Cache-Control", "private, max-age=31536000, immutable")
	}
	http.ServeContent(w, r, "", time.Time{}, content)
}

// upload ist, was ein Formular mit Dateien enthält.
type upload struct {
	files  []wiki.Upload
	fields url.Values
}

// receive liest ein Formular mit Dateien. Deren Inhalte landen gleich im
// Versionsspeicher, ohne in den Arbeitsspeicher zu passen.
func (s *Server) receive(w http.ResponseWriter, r *http.Request) (upload, error) {
	patience(w)
	out := upload{fields: url.Values{}}
	limit := s.cfg().MaxUploadMB << 20
	r.Body = http.MaxBytesReader(w, r.Body, 20*limit+1<<20)
	in, err := r.MultipartReader()
	if err != nil {
		return out, wiki.UserError("Die Anfrage enthält keine Dateien.")
	}
	for {
		part, err := in.NextPart()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return out, broken(err)
		}
		if part.FormName() != "datei" {
			value, err := io.ReadAll(io.LimitReader(part, 1<<16))
			if err != nil {
				return out, broken(err)
			}
			out.fields.Add(part.FormName(), string(value))
			continue
		}
		name := fileName(part)
		if name == "" {
			continue // leeres Feld
		}
		if len(out.files) == filesPerUpload {
			return out, wiki.UserError(fmt.Sprintf("Bitte lade höchstens %d Dateien auf einmal hoch.", filesPerUpload))
		}
		hash, size, err := s.wiki.Store(part)
		if errors.Is(err, versions.ErrTooLarge) {
			return out, wiki.UserError(fmt.Sprintf("„%s“ ist zu groß, erlaubt sind %d MB je Datei.", name, s.cfg().MaxUploadMB))
		}
		if err != nil {
			return out, broken(err)
		}
		out.files = append(out.files, wiki.Upload{Name: name, Hash: hash, Size: size})
	}
}

// broken unterscheidet abgebrochene Übertragungen von Fehlern des Wikis.
func broken(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return wiki.UserError("Das ist zusammen zu groß. Bitte lade die Dateien in mehreren Schritten hoch.")
	}
	var path *os.PathError
	if errors.As(err, &path) {
		return err
	}
	return wiki.UserError("Die Übertragung ist abgebrochen. Bitte versuche es noch einmal.")
}

// fileName ist der Name, den der Browser nennt, ohne Ordner.
func fileName(part *multipart.Part) string {
	name := part.FileName()
	return name[strings.LastIndexAny(name, `/\`)+1:]
}

func (s *Server) mayUpload(r *http.Request, path string) bool {
	return s.allowed(r, toUpload) && (!pages.IsSystem(path) || s.allowed(r, adminOnly))
}

// fileRow ist ein Anhang in der Verwaltung.
type fileRow struct {
	markup.File
	Refs []reference
}

type reference struct{ Label, Text string }

// references sind fertige Verweise zum Einfügen in Texte.
func references(f markup.File) []reference {
	target := markup.LinkTarget(f.Name)
	stem := f.Name
	if i := strings.LastIndexByte(stem, '.'); i > 0 {
		stem = stem[:i]
	}
	stem = strings.NewReplacer("[", "", "]", "", "|", "").Replace(stem)
	link := reference{"Link", "[" + stem + "](" + target + ")"}
	switch class, _ := markup.TypeOf(f.Name); class {
	case markup.Image:
		return []reference{{"Bild", "![" + stem + "](" + target + ")"}, {"Verkleinert", "![" + stem + "|300](" + target + ")"},
			{"Bild mit Rahmen", `{{ImageFrame datei="` + f.Name + `" breite=300 titel="` + stem + `"}}`}, link}
	case markup.Video, markup.Audio:
		return []reference{{"Video oder Ton", `{{Video datei="` + f.Name + `"}}`}, link}
	}
	if markup.Ext(f.Name) == "csv" {
		return []reference{{"Tabelle", `{{DataTable datei="` + f.Name + `" zeilen=20}}`}, link}
	}
	return []reference{link}
}

func (s *Server) files(w http.ResponseWriter, r *http.Request) { s.showFiles(w, r, nil) }

func (s *Server) showFiles(w http.ResponseWriter, r *http.Request, trouble error) {
	path := pages.Clean(r.PathValue("path"))
	f, live := s.wiki.Versions.Find(path)
	if live {
		path = f.Path
	}
	clean, err := pages.Sanitize(path)
	if !live && (err != nil || clean != path) {
		s.notFound(w, r, path)
		return
	}
	list := s.wiki.Attachments(path)
	if !live && len(list) == 0 && !s.mayUpload(r, path) {
		s.notFound(w, r, path)
		return
	}
	v := s.newView(r, "Anhänge von „"+pages.Base(path)+"“")
	status := http.StatusOK
	if trouble != nil {
		v.Problem, status = problem(r, trouble)
	}
	rows := make([]fileRow, len(list))
	for i, f := range list {
		rows[i] = fileRow{f, references(f)}
	}
	v.NoIndex, v.Path = true, path
	if live {
		v.Actions = s.pageActions(r, path)
	}
	v.Data = map[string]any{"Files": rows, "MayUpload": s.mayUpload(r, path), "Live": live, "MaxMB": s.cfg().MaxUploadMB}
	s.render(w, r, status, "anhaenge.html", v)
}

// upload nimmt Dateien aus der Anhangsverwaltung oder vom Editor entgegen.
func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	path := pages.Clean(r.PathValue("path"))
	api := strings.HasPrefix(r.URL.Path, "/-/api/")
	if !s.mayUpload(r, path) {
		s.deny(w, r, adminOnly)
		return
	}
	in, err := s.receive(w, r)
	var done []markup.File
	if err == nil {
		done, err = s.wiki.Attach(r.Context(), s.author(r), path, in.files, in.fields.Get("nachricht"), in.fields.Get("ersetzen") != "")
	}
	if err != nil && api {
		text, status := problem(r, err)
		writeJSON(w, status, map[string]string{"error": text})
		return
	}
	if err != nil {
		s.showFiles(w, r, err)
		return
	}
	if api {
		written(w)
		writeJSON(w, http.StatusOK, pickFiles(done))
		return
	}
	s.redirect(w, r, "/-/anhaenge"+pages.URL(path), "hochgeladen")
}

// pick ist ein Anhang in der Auswahl des Editors.
type pick struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"` // bild, film, tabelle oder datei
	Size  string `json:"size"`
	Thumb string `json:"thumb"`
}

func pickFiles(list []markup.File) []pick {
	out := make([]pick, len(list))
	for i, f := range list {
		p := pick{Name: f.Name, Kind: "datei", Size: markup.Size(f.Size)}
		switch class, _ := markup.TypeOf(f.Name); {
		case class == markup.Image:
			p.Kind, p.Thumb = "bild", f.Scaled(160)
		case class == markup.Video || class == markup.Audio:
			p.Kind = "film"
		case markup.Ext(f.Name) == "csv":
			p.Kind = "tabelle"
		}
		out[i] = p
	}
	return out
}

func (s *Server) fileList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, pickFiles(s.wiki.Attachments(pages.Clean(r.PathValue("path")))))
}

// pageList sucht Seiten nach ihrem Namen, für die Auswahl im Editor.
func (s *Server) pageList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.wiki.FindPages(r.URL.Query().Get("suche"), pagesInPicker))
}

// fileVersion ist eine Fassung im Verlauf eines Anhangs.
type fileVersion struct {
	versions.Change
	File    fileItem
	Info    markup.File
	Current bool
}

func (s *Server) attachment(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	h := s.wiki.Versions.History(id)
	if len(h) == 0 {
		s.notFound(w, r, "")
		return
	}
	_, last, _ := s.wiki.Versions.At(id, h[len(h)-1])
	if last.Owner == 0 {
		s.notFound(w, r, "")
		return
	}
	page, live := s.wiki.Versions.PagePath(last.Owner)
	var trouble error
	if r.Method == http.MethodPost {
		if !s.mayUpload(r, page) {
			s.deny(w, r, adminOnly)
			return
		}
		var target, notice string
		if target, notice, trouble = s.changeFile(w, r, id, page); trouble == nil {
			s.redirect(w, r, target, notice)
			return
		}
	}
	cur, exists := s.wiki.Versions.File(id)
	name := last.OldPath
	if exists {
		name = cur.Path
	}
	v := s.newView(r, name)
	status := http.StatusOK
	if trouble != nil {
		v.Problem, status = problem(r, trouble)
	}
	var list []fileVersion
	for i := len(h) - 1; i >= 0; i-- {
		c, f, _ := s.wiki.Versions.At(id, h[i])
		it := fileVersion{Change: c, File: s.item(f), Current: exists && i == len(h)-1}
		if f.NewHash != "" {
			it.Info = s.wiki.FileInfo(versions.File{ID: id, Path: f.NewPath, Hash: f.NewHash, Nr: c.Nr, Owner: f.Owner, Size: f.Size})
		}
		list = append(list, it)
	}
	data := map[string]any{"ID": id, "Page": page, "Live": live, "Exists": exists, "Versions": list, "MayUpload": s.mayUpload(r, page), "MayWrite": s.allowed(r, toWrite)}
	if exists {
		info := s.wiki.FileInfo(cur)
		data["File"], data["Refs"] = info, references(info)
		using, err := s.wiki.PagesUsing(r.Context(), cur)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		data["Using"] = using
	}
	v.NoIndex, v.Data = true, data
	s.render(w, r, status, "anhang.html", v)
}

func (s *Server) changeFile(w http.ResponseWriter, r *http.Request, id int64, page string) (target, notice string, err error) {
	target = "/-/anhang/" + strconv.FormatInt(id, 10)
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		in, err := s.receive(w, r)
		if err != nil {
			return "", "", err
		}
		if len(in.files) != 1 {
			return "", "", wiki.UserError("Bitte wähle eine Datei aus.")
		}
		return target, "ersetzt", s.wiki.Replace(r.Context(), s.author(r), id, in.files[0], in.fields.Get("nachricht"))
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	message := r.PostFormValue("nachricht")
	switch r.PostFormValue("tun") {
	case "umbenennen":
		adjust := r.PostFormValue("verweise") != "" && s.allowed(r, toWrite)
		return target, "umbenannt", s.wiki.RenameFile(r.Context(), s.author(r), id, r.PostFormValue("name"), message, adjust)
	case "wiederherstellen":
		nr, _ := strconv.Atoi(r.PostFormValue("nr"))
		return target, "wiederhergestellt", s.wiki.Restore(r.Context(), s.author(r), id, nr, message)
	case "loeschen":
		_, err := s.wiki.DeleteFile(r.Context(), s.author(r), id, message)
		return "/-/anhaenge" + pages.URL(page), "entfernt", err
	}
	return "", "", wiki.UserError("Diese Aktion gibt es nicht.")
}
