package markup

import (
	"errors"
	"strings"
	"time"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

// ErrTooLarge meldet, dass eine Datei zum Einbetten zu groß ist.
var ErrTooLarge = errors.New("datei zu groß")

// File ist ein Anhang.
type File struct {
	ID            int64
	Owner         int64 // Seite, zu der er gehört
	Name          string
	Hash          string
	Size          int64
	Width, Height int // nur bei Bildern, deren Maße bekannt sind
	Time          time.Time
	Author        string
	Comment       string
}

// URL ist die Adresse eines Anhangs. Mit der Prüfsumme darin darf der Browser
// ihn dauerhaft behalten.
func (f File) URL() string {
	return FileURL(f.Owner, f.Name) + "?v=" + f.Hash[:min(16, len(f.Hash))]
}

// Child ist eine Unterseite im Verzeichnis PageIndex.
type Child struct {
	Path     string
	Headings []Heading
}

// Env beantwortet beim Umwandeln alle Fragen, die über den Text der Seite
// hinausgehen. Es gilt für genau eine Seite.
type Env interface {
	// Resolve findet die Seite zu einem Link.
	Resolve(target string) (path string, exists bool)
	// File sucht einen Anhang. Ohne page ist es einer der eigenen Seite.
	File(page, name string) (File, bool)
	// Files nennt alle Anhänge der eigenen Seite.
	Files() []File
	// Children nennt die Seiten unterhalb eines Ordners. Ohne folder sind es
	// die Unterseiten der eigenen Seite.
	Children(folder string, headings bool) []Child
	// Content liest einen Anhang.
	Content(f File, limit int64) ([]byte, error)
}

// Plain ist ein Env, das nur Seiten kennt.
type Plain struct{ *pages.Resolver }

// File kennt keine Anhänge.
func (Plain) File(string, string) (File, bool) { return File{}, false }

// Files kennt keine Anhänge.
func (Plain) Files() []File { return nil }

// Children kennt keine Unterseiten.
func (Plain) Children(string, bool) []Child { return nil }

// Content kennt keine Anhänge.
func (Plain) Content(File, int64) ([]byte, error) { return nil, errors.New("kein Anhang") }

// Options sind Einstellungen, die für alle Seiten gelten.
type Options struct {
	ExternalNewTab bool
	LabelFirst     bool // [[Text|Seite]] statt [[Seite|Text]]
	Location       *time.Location
}

// Class ordnet Dateien nach ihrer Endung ein.
type Class int

// Arten von Dateien.
const (
	Other Class = iota
	Image
	Video
	Audio
)

// types nennt die Dateien, die der Browser selbst anzeigen darf. HTML und
// andere Dateien, die Programme enthalten können, fehlen mit Absicht.
var types = map[string]struct {
	mime  string
	class Class
}{
	"png": {"image/png", Image}, "jpg": {"image/jpeg", Image}, "jpeg": {"image/jpeg", Image}, "gif": {"image/gif", Image},
	"webp": {"image/webp", Image}, "avif": {"image/avif", Image}, "svg": {"image/svg+xml", Image},
	"mp4": {"video/mp4", Video}, "m4v": {"video/mp4", Video}, "webm": {"video/webm", Video}, "ogv": {"video/ogg", Video}, "mov": {"video/quicktime", Video},
	"mp3": {"audio/mpeg", Audio}, "m4a": {"audio/mp4", Audio}, "ogg": {"audio/ogg", Audio}, "oga": {"audio/ogg", Audio}, "opus": {"audio/ogg", Audio},
	"wav": {"audio/wav", Audio}, "flac": {"audio/flac", Audio},
	"pdf": {"application/pdf", Other}, "txt": {"text/plain; charset=utf-8", Other}, "md": {"text/plain; charset=utf-8", Other},
	"csv": {"text/plain; charset=utf-8", Other},
}

// Ext ist die Endung eines Dateinamens in Kleinbuchstaben und ohne Punkt.
func Ext(name string) string {
	i := strings.LastIndexByte(name, '.')
	if i < 0 {
		return ""
	}
	return strings.ToLower(name[i+1:])
}

// TypeOf nennt Art und Medientyp. Ohne Medientyp wird die Datei nur
// heruntergeladen und nie im Browser geöffnet.
func TypeOf(name string) (class Class, mime string) {
	t := types[Ext(name)]
	return t.class, t.mime
}

// FileURL ist die Adresse eines Anhangs in seiner jeweils neuesten Fassung.
func FileURL(owner int64, name string) string {
	return "/-/datei/" + itoa(owner) + pages.URL(name)
}
