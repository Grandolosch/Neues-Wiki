package web

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strings"
)

// Die fertig gebaute Oberfläche aus frontend/ steckt im Programm.
//
//go:embed all:dist
var distFS embed.FS

const assetPrefix = "/-/dateien/"

type assets struct {
	CSS, JS string
	Plugin  string // Fassung der Erweiterung für Obsidian
	files   fs.FS
}

func loadAssets() (assets, error) {
	dist, err := fs.Sub(distFS, "dist")
	if err != nil {
		return assets{}, err
	}
	a := assets{files: dist}
	raw, err := fs.ReadFile(dist, "manifest.json")
	if err != nil {
		return a, errors.New("die Oberfläche ist nicht gebaut (npm run build in frontend/)")
	}
	var manifest map[string]struct {
		File    string   `json:"file"`
		CSS     []string `json:"css"`
		IsEntry bool     `json:"isEntry"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return a, err
	}
	for _, m := range manifest {
		if m.IsEntry {
			a.JS = assetPrefix + m.File
			if len(m.CSS) > 0 {
				a.CSS = assetPrefix + m.CSS[0]
			}
		}
	}
	var plugin struct{ Version string }
	if raw, err = fs.ReadFile(dist, "obsidian/manifest.json"); err == nil {
		err = json.Unmarshal(raw, &plugin)
	}
	a.Plugin = plugin.Version
	return a, err
}

// handler liefert die Dateien aus. In assets/ enthält jeder Name eine
// Prüfsumme, deshalb darf der Browser diese Dateien dauerhaft behalten.
func (a assets) handler() http.Handler {
	files := http.StripPrefix(assetPrefix, http.FileServerFS(a.files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Path[len(assetPrefix):]
		if info, err := fs.Stat(a.files, name); err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		files.ServeHTTP(w, r)
	})
}
