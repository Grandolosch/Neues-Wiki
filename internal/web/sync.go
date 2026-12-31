package web

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Grandolosch/Neues-Wiki/internal/accounts"
	"github.com/Grandolosch/Neues-Wiki/internal/versions"
	"github.com/Grandolosch/Neues-Wiki/internal/wiki"
)

// Der Abgleich mit Obsidian. Die Erweiterung dazu liegt in frontend/obsidian
// und entscheidet, was wohin gehört. Hier kommen die Daten her, und hier
// werden Änderungen geprüft und gespeichert.

const (
	syncPrefix = "/-/api/abgleich"
	pluginID   = "neues-wiki-abgleich"
	maxTexts   = 500
	maxChanges = 1000
)

func bearer(r *http.Request) string {
	secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !strings.HasPrefix(r.URL.Path, syncPrefix) {
		return ""
	}
	return strings.TrimSpace(secret)
}

// syncMark bezeichnet den Stand des Wikis. Nach dem Zurückspielen einer
// Sicherung oder in einem anderen Wiki passt eine frühere Marke nicht mehr.
func (s *Server) syncMark() string {
	nr := s.wiki.Versions.Head()
	return strconv.Itoa(nr) + "-" + s.wiki.Versions.Sum(nr)
}

func (s *Server) knownMark(mark string) bool {
	nr, sum, _ := strings.Cut(mark, "-")
	n, err := strconv.Atoi(nr)
	return err == nil && sum != "" && s.wiki.Versions.Sum(n) == sum
}

func (s *Server) syncState(w http.ResponseWriter, r *http.Request) {
	since := r.URL.Query().Get("seit")
	mark := s.syncMark() // vor der Liste, damit ihr nichts fehlt
	cfg := s.cfg()
	out := map[string]any{
		"mark": mark, "known": s.knownMark(since), "wiki": cfg.Name, "user": session(r).Name, "plugin": s.assets.Plugin,
		"write": s.allowed(r, toWrite), "upload": s.allowed(r, toUpload), "admin": s.allowed(r, adminOnly),
		"maxText": wiki.MaxFileSize, "maxFile": cfg.MaxUploadMB << 20,
	}
	if since != mark {
		out["entries"] = s.wiki.Entries()
	}
	writeJSON(w, http.StatusOK, out)
}

// syncTexts liefert viele Seiten auf einmal, höchstens etwa 5 MB. Was fehlt,
// fragt die Gegenseite noch einmal an.
func (s *Server) syncTexts(w http.ResponseWriter, r *http.Request) {
	var ids []int64
	if !readJSON(w, r, &ids) {
		return
	}
	type page struct {
		ID   int64  `json:"id"`
		Hash string `json:"hash"`
		Text string `json:"text"`
	}
	out := []page{}
	size := 0
	for _, id := range ids[:min(len(ids), maxTexts)] {
		f, ok := s.wiki.Versions.Page(id)
		if !ok {
			continue
		}
		text, err := s.wiki.Text(f.Hash)
		if err != nil {
			s.syncFail(w, r, err)
			return
		}
		out = append(out, page{id, f.Hash, text})
		if size += len(text); size > wiki.MaxFileSize {
			break
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) syncFail(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("Abgleich fehlgeschlagen", "adresse", r.URL.Path, "fehler", err)
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Im Wiki ist ein Fehler aufgetreten. Näheres steht in seinem Protokoll."})
}

func (s *Server) syncFile(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	f, ok := s.wiki.Versions.File(id)
	if !ok || f.Owner == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Diesen Anhang gibt es nicht mehr."})
		return
	}
	content, err := s.wiki.Versions.OpenRaw(f.Hash)
	if err != nil {
		s.syncFail(w, r, err)
		return
	}
	defer content.Close()
	info, err := content.Stat()
	if err != nil {
		s.syncFail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", info.ModTime(), content)
}

func (s *Server) syncUpload(w http.ResponseWriter, r *http.Request) {
	hash, size, err := s.wiki.Store(r.Body)
	if errors.Is(err, versions.ErrTooLarge) {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": fmt.Sprintf("Die Datei ist zu groß, erlaubt sind %d MB.", s.cfg().MaxUploadMB)})
		return
	}
	if err != nil {
		s.syncFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"hash": hash, "size": size})
}

func (s *Server) syncChanges(w http.ResponseWriter, r *http.Request) {
	var list []wiki.Incoming
	if !readJSON(w, r, &list) {
		return
	}
	if len(list) > maxChanges {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Das sind zu viele Änderungen auf einmal."})
		return
	}
	out, err := s.wiki.Exchange(r.Context(), s.author(r), list)
	if err != nil {
		s.syncFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type devicesView struct {
	List    []accounts.Device
	Address string
	Local   bool
	Secret  string       // nur direkt nach dem Anlegen
	Connect template.URL // öffnet Obsidian und trägt alles ein
	Name    string
	Version string
}

func (s *Server) devices(w http.ResponseWriter, r *http.Request) {
	user := session(r).ID
	v := devicesView{Address: s.address, Version: s.assets.Plugin}
	if u, err := url.Parse(s.address); err == nil {
		v.Local = u.Hostname() == "localhost" || strings.HasPrefix(u.Hostname(), "127.")
	}
	status, trouble := http.StatusOK, ""
	if r.Method == http.MethodPost {
		var err error
		if id, _ := strconv.ParseInt(r.PostFormValue("entfernen"), 10, 64); id != 0 {
			if err = s.users.DropDevice(r.Context(), user, id); err == nil {
				s.redirect(w, r, "/-/obsidian", "entfernt")
				return
			}
		} else {
			v.Name = r.PostFormValue("name")
			v.Secret, err = s.users.AddDevice(r.Context(), user, v.Name)
		}
		var why accounts.Problem
		if errors.As(err, &why) {
			status, trouble = http.StatusUnprocessableEntity, string(why)
		} else if err != nil {
			s.fail(w, r, err)
			return
		}
		if v.Secret != "" {
			q := url.Values{"adresse": {s.address}, "schluessel": {v.Secret}}
			v.Connect = template.URL("obsidian://" + pluginID + "?" + strings.ReplaceAll(q.Encode(), "+", "%20")) //nolint:gosec // selbst zusammengesetzt
		}
	}
	var err error
	if v.List, err = s.users.Devices(r.Context(), user); err != nil {
		s.fail(w, r, err)
		return
	}
	s.form(w, r, status, "Obsidian", trouble, "obsidian.html", v)
}

// plugin liefert die Erweiterung als Ordner, wie Obsidian ihn erwartet.
func (s *Server) plugin(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, name := range []string{"manifest.json", "main.js", "styles.css"} {
		raw, err := fs.ReadFile(s.assets.files, "obsidian/"+name)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		f, err := z.Create(pluginID + "/" + name)
		if err == nil {
			_, err = f.Write(raw)
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if err := z.Close(); err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+pluginID+`.zip"`)
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(buf.Bytes())
}
