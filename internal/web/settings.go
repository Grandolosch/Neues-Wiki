package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	stdimage "image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	_ "golang.org/x/image/webp"

	"github.com/Grandolosch/Neues-Wiki/internal/config"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/wiki"
)

// look ist alles, was auf jeder Seite gleich aussieht. Ändert sich etwas
// daran, wechselt Shell, und die Browser holen die Seiten neu.
type look struct {
	Shell    string
	CSS, JS  string // Adressen eigener Dateien
	Logo     string // Adresse des hochgeladenen Logos, leer: keines
	Ship     bool   // ohne eigenes Logo steht dort das Schiff
	Icon     string
	IconType string
	Apple    string // Symbol für den Startbildschirm von iPhones, nur PNG

	cfg     *config.Config
	checked time.Time
	files   map[string][]byte
}

// Eigene Gestaltung und Zusatzmodule liegen in daten/anpassung.
const (
	customCSS   = "stil.css"
	customJS    = "modul.js"
	customLimit = 1 << 20
)

// look liefert das Aussehen und bemerkt neue Dateien nach wenigen Sekunden.
func (s *Server) look() *look {
	cfg := s.cfg()
	if l := s.looks.Load(); l != nil && l.cfg == cfg && time.Since(l.checked) < 3*time.Second {
		return l
	}
	s.lookMu.Lock()
	defer s.lookMu.Unlock()
	l := &look{cfg: cfg, checked: time.Now(), files: map[string][]byte{}}
	h := sha256.New()
	fmt.Fprintf(h, "%s|%+v", s.frame, *cfg)
	for _, name := range []string{customCSS, customJS} {
		raw, err := readLimited(filepath.Join(s.custom, name))
		if err != nil {
			continue
		}
		l.files[name] = raw
		h.Write([]byte(name))
		h.Write(raw)
		address := "/-/eigen/" + name + "?v=" + checksum(raw)
		if name == customCSS {
			l.CSS = address
		} else {
			l.JS = address
		}
	}
	l.Shell = hex.EncodeToString(h.Sum(nil)[:6])
	if cfg.Logo != "" && !cfg.HideLogo {
		l.Logo = "/-/bild/logo?v=" + cfg.Logo
	}
	l.Ship = l.Logo == "" && !cfg.HideLogo
	l.Icon, l.IconType, l.Apple = assetPrefix+"symbol.svg", "image/svg+xml", assetPrefix+"symbol-180.png"
	if cfg.Icon != "" {
		l.Icon, l.IconType = "/-/bild/symbol?v="+cfg.Icon, (*s.images.Load())["symbol"].Type
		if l.Apple = ""; l.IconType == "image/png" {
			l.Apple = l.Icon
		}
	}
	s.looks.Store(l)
	return l
}

func readLimited(name string) ([]byte, error) {
	info, err := os.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > customLimit {
		return nil, fs.ErrInvalid
	}
	return os.ReadFile(name)
}

func checksum(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:6])
}

func (s *Server) customFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	raw, ok := s.look().files[name]
	if !ok {
		http.NotFound(w, r)
		return
	}
	kind := "text/css; charset=utf-8"
	if name == customJS {
		kind = "text/javascript; charset=utf-8"
	}
	serveFixed(w, r, kind, raw)
}

// serveFixed liefert Dateien, deren Adresse eine Prüfsumme trägt.
func serveFixed(w http.ResponseWriter, r *http.Request, kind string, raw []byte) {
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	if r.URL.Query().Get("v") == checksum(raw) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(raw))
}

// brandImage ist das Logo oder das Symbol des Wikis.
type brandImage struct {
	Type string
	Data []byte
	Size int // Kantenlänge, 0: unbekannt oder beliebig
}

const maxImage = 512 << 10

func (s *Server) loadImages(ctx context.Context) error {
	all := map[string]brandImage{}
	for _, name := range []string{"logo", "symbol"} {
		var i brandImage
		if found, err := s.store.Setting(ctx, "bild-"+name, &i); err != nil {
			return err
		} else if found && len(i.Data) > 0 {
			all[name] = i
		}
	}
	s.images.Store(&all)
	return nil
}

func (s *Server) image(w http.ResponseWriter, r *http.Request) {
	i, ok := (*s.images.Load())[r.PathValue("name")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	// Ein Vektorbild kann Programme enthalten. Direkt geöffnet bleiben sie so wirkungslos.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	serveFixed(w, r, i.Type, i.Data)
}

func (s *Server) icon(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, s.look().Icon, http.StatusFound)
}

func readImage(raw []byte) (brandImage, error) {
	i := brandImage{Type: http.DetectContentType(raw), Data: raw}
	switch i.Type {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		c, _, err := stdimage.DecodeConfig(bytes.NewReader(raw))
		if err != nil {
			return i, wiki.UserError("Das Bild ist beschädigt.")
		}
		i.Size = min(c.Width, c.Height)
		return i, nil
	}
	if utf8.Valid(raw) && bytes.Contains(raw[:min(len(raw), 2000)], []byte("<svg")) {
		i.Type = "image/svg+xml"
		return i, nil
	}
	return i, wiki.UserError("Möglich sind Bilder vom Typ SVG, PNG, JPG, GIF und WebP.")
}

// setImage speichert ein hochgeladenes Bild und gibt seine Prüfsumme zurück.
func (s *Server) setImage(r *http.Request, name string, old string) (string, error) {
	if r.PostFormValue(name+"_entfernen") != "" {
		if err := s.store.SetSetting(r.Context(), "bild-"+name, brandImage{}); err != nil {
			return old, err
		}
		return "", s.loadImages(r.Context())
	}
	f, head, err := r.FormFile(name)
	if errors.Is(err, http.ErrMissingFile) || errors.Is(err, http.ErrNotMultipart) {
		return old, nil
	}
	if err != nil {
		return old, err
	}
	defer f.Close()
	if head.Size > maxImage {
		return old, wiki.UserError("Das Bild ist zu groß, erlaubt sind 512 KB.")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxImage))
	if err != nil {
		return old, err
	}
	i, err := readImage(raw)
	if err != nil {
		return old, err
	}
	if err := s.store.SetSetting(r.Context(), "bild-"+name, i); err != nil {
		return old, err
	}
	return checksum(raw), s.loadImages(r.Context())
}

// manifest beschreibt das Wiki für den Startbildschirm eines Geräts.
func (s *Server) manifest(w http.ResponseWriter, _ *http.Request) {
	type icon struct {
		Src   string `json:"src"`
		Sizes string `json:"sizes"`
		Type  string `json:"type"`
	}
	l, cfg := s.look(), s.cfg()
	icons := []icon{{l.Icon, "any", l.IconType}}
	if cfg.Icon == "" {
		for _, n := range []string{"192", "512"} {
			icons = append(icons, icon{assetPrefix + "symbol-" + n + ".png", n + "x" + n, "image/png"})
		}
	} else if n := (*s.images.Load())["symbol"].Size; n > 0 {
		icons[0].Sizes = fmt.Sprintf("%dx%d", n, n)
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"name": cfg.Name, "short_name": cfg.Name, "description": cfg.Description, "lang": "de",
		"start_url": "/", "scope": "/", "display": "minimal-ui", "background_color": "#fbfbf9", "theme_color": "#1f5a66", "icons": icons,
	})
}

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	s.form(w, r, http.StatusOK, "Einstellungen", "", "einstellungen.html", nil)
}

var settingParts = map[string]struct{ title, template string }{
	"anwendung":    {"Anwendungseinstellungen", "anwendung.html"},
	"bearbeitung":  {"Inhalte und Bearbeitung", "bearbeitung.html"},
	"seitenleiste": {"Seitenleisten-Einstellungen", "seitenleiste.html"},
}

func (s *Server) settingsPart(w http.ResponseWriter, r *http.Request) {
	part, ok := settingParts[r.PathValue("teil")]
	if !ok {
		s.notFound(w, r, "")
		return
	}
	set := s.cfg().Settings
	trouble, status := "", http.StatusOK
	if r.Method == http.MethodPost {
		change, err := s.readSettings(r, r.PathValue("teil"))
		if err == nil {
			err = s.wiki.ChangeSettings(r.Context(), func(c *config.Settings) {
				change(c)
				set = *c
			})
		}
		if err == nil {
			s.redirect(w, r, r.URL.Path, "geaendert")
			return
		}
		trouble, status = problem(r, err)
	}
	s.form(w, r, status, part.title, trouble, part.template, map[string]any{
		"S": set, "Address": s.address, "Views": config.StartViews, "Links": config.QuickLinks, "Symbols": symbols, "Pages": len(s.wiki.Catalog().Pages()),
	})
}

// readSettings liest ein Formular und liefert, was es an den Einstellungen ändert.
func (s *Server) readSettings(r *http.Request, part string) (func(*config.Settings), error) {
	on := func(name string) bool { return r.PostFormValue(name) != "" }
	switch part {
	case "anwendung":
		if err := r.ParseMultipartForm(2 * maxImage); err != nil && !errors.Is(err, http.ErrNotMultipart) {
			return nil, wiki.UserError("Das Formular ist zu groß. Ein Bild darf höchstens 512 KB haben.")
		}
		view, start := r.PostFormValue("startansicht"), pages.Clean(r.PostFormValue("startseite"))
		if view == "" && start != "" {
			path, ok := s.wiki.Resolve(start)
			if !ok {
				return nil, wiki.UserError("Die Seite „" + start + "“ für den Start gibt es nicht.")
			}
			start = path
		}
		cfg := s.cfg()
		logo, err := s.setImage(r, "logo", cfg.Logo)
		if err != nil {
			return nil, err
		}
		icon, err := s.setImage(r, "symbol", cfg.Icon)
		if err != nil {
			return nil, err
		}
		return func(c *config.Settings) {
			c.Name, c.Description, c.Language = r.PostFormValue("name"), r.PostFormValue("beschreibung"), strings.TrimSpace(r.PostFormValue("sprache"))
			c.StartView, c.Logo, c.Icon = view, logo, icon
			if start != "" {
				c.StartPage = start
			}
			c.ExternalNewTab, c.SearchEngines, c.HideLogo, c.HideHelp = on("neuer_tab"), on("suchmaschinen"), on("ohne_logo"), on("ohne_hilfe")
		}, nil
	case "bearbeitung":
		return func(c *config.Settings) {
			c.MessageMode, c.DefaultMessage = r.PostFormValue("nachricht"), r.PostFormValue("standard")
			c.Capitalize, c.Underscores, c.LabelFirst = on("gross"), on("unterstriche"), r.PostFormValue("reihenfolge") == "text"
		}, nil
	}
	_ = r.ParseForm()
	titles, targets, icons := r.PostForm["titel"], r.PostForm["ziel"], r.PostForm["zeichen"]
	if len(titles) != len(targets) || len(titles) != len(icons) {
		return nil, wiki.UserError("Das Menü kam unvollständig an.")
	}
	menu := []config.MenuItem{}
	for i := range titles {
		target := strings.TrimSpace(targets[i])
		switch {
		case target == "---":
			menu = append(menu, config.MenuItem{Line: true})
		case strings.TrimSpace(titles[i]) != "" || target != "": // sonst leere Zeile
			menu = append(menu, config.MenuItem{Title: titles[i], Target: targets[i], Symbol: icons[i]})
		}
	}
	hidden := []string{}
	for _, l := range config.QuickLinks {
		if !slices.Contains(r.PostForm["zeigen"], l.Key) {
			hidden = append(hidden, l.Key)
		}
	}
	depth, _ := strconv.Atoi(r.PostFormValue("tiefe"))
	return func(c *config.Settings) {
		c.Menu, c.HiddenLinks = menu, hidden
		c.Tree = config.Tree{Show: r.PostFormValue("baum"), Here: r.PostFormValue("ausrichtung") == "hier", Sort: r.PostFormValue("sortierung"), Depth: depth}
	}, nil
}
