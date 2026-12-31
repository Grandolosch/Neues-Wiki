package wiki

import (
	"cmp"
	"context"
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/textdiff"
	"github.com/Grandolosch/Neues-Wiki/internal/versions"
)

// Dieser Teil dient dem Abgleich mit einem Ordner auf einem anderen Gerät,
// zum Beispiel mit Obsidian. Dort heißt eine Seite „Ada.md“ und ihr Anhang
// „Ada.dateien/bild.png“, genau wie in der Arbeitskopie.

const exchangeMessage = "Abgleich mit Obsidian"

// Entry ist eine vorhandene Seite oder ein vorhandener Anhang.
type Entry struct {
	ID   int64  `json:"id"`
	Path string `json:"path"`
	Hash string `json:"hash"`
	Size int64  `json:"size,omitempty"` // nur bei Anhängen
}

// Entries nennt alle Seiten und ihre Anhänge, ohne die gelöschter Seiten.
func (s *Service) Entries() []Entry {
	files := append(s.Versions.Files(), s.Versions.AllAttachments()...)
	out := make([]Entry, 0, len(files))
	for _, f := range files {
		if _, live := s.Versions.Page(f.Owner); f.Owner != 0 && !live {
			continue
		}
		if path := place(s.Versions, f); path != "" {
			out = append(out, Entry{f.ID, path, f.Hash, f.Size})
		}
	}
	slices.SortFunc(out, func(a, b Entry) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// Incoming ist eine Änderung von einem anderen Gerät.
type Incoming struct {
	ID     int64   `json:"id"`     // 0, wenn das Gerät die Datei selbst angelegt hat
	Path   string  `json:"path"`   // so heißt sie dort jetzt
	From   string  `json:"from"`   // so hieß sie beim letzten Abgleich
	Base   string  `json:"base"`   // Inhalt beim letzten Abgleich
	Text   *string `json:"text"`   // neuer Text einer Seite, fehlt wenn unverändert
	Hash   string  `json:"hash"`   // neuer Inhalt eines Anhangs, schon hochgeladen
	Delete bool    `json:"delete"` // dort gelöscht
}

// Was aus einer eingegangenen Änderung geworden ist.
const (
	ExchangeDone     = "done"
	ExchangeMerged   = "merged"   // mit einer anderen Änderung zusammengeführt
	ExchangeConflict = "conflict" // im Wiki steht inzwischen etwas anderes, nichts geschehen
	ExchangeRefused  = "refused"  // nicht erlaubt oder nicht möglich, nichts geschehen
)

// Outcome antwortet auf eine Änderung. Bei ExchangeDone und ExchangeMerged stehen darin
// Name und Inhalt, die jetzt im Wiki gelten.
type Outcome struct {
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	ID     int64  `json:"id,omitempty"`
	Path   string `json:"path,omitempty"`
	Hash   string `json:"hash,omitempty"`
}

type exchange struct {
	s     *Service
	by    Author
	list  []Incoming
	out   []Outcome
	files []versions.FileChange
	from  []int // Stelle in list zu jedem Eintrag in files, -1 ohne eine solche

	orphans []versions.FileChange // Anhänge, die einem neuen Namen im Weg liegen
}

// Exchange übernimmt Änderungen von einem anderen Gerät als eine Änderung im
// Verlauf, Anhänge folgen in einer zweiten. Jede wird einzeln geprüft: Was
// nicht geht, hält die übrigen nicht auf.
func (s *Service) Exchange(ctx context.Context, by Author, list []Incoming) ([]Outcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := &exchange{s: s, by: by, list: list, out: make([]Outcome, len(list))}
	for _, attached := range []bool{false, true} {
		x.files, x.from = nil, nil
		for i, in := range list {
			if pages.InFiles(cmp.Or(in.Path, in.From)) != attached {
				continue
			}
			prepare := x.page
			if attached {
				prepare = x.file
			}
			f, out, err := prepare(in)
			var why UserError
			if errors.As(err, &why) {
				out = Outcome{State: ExchangeRefused, Reason: string(why)}
			} else if err != nil {
				return nil, err
			}
			x.out[i] = out
			if err == nil && f != nil {
				x.files, x.from = append(x.files, *f), append(x.from, i)
			}
		}
		if attached && by.Upload {
			for _, f := range x.orphans {
				x.files, x.from = append(x.files, f), append(x.from, -1)
			}
		}
		x.dropClashes()
		if len(x.files) == 0 {
			continue
		}
		c, err := s.commit(ctx, by, exchangeMessage, exchangeMessage, 0, x.files)
		if err != nil {
			return nil, err
		}
		for k, i := range x.from {
			if i < 0 {
				continue
			}
			x.out[i].ID = c.Files[k].ID
		}
	}
	return x.out, nil
}

func refuse(why string) (*versions.FileChange, Outcome, error) {
	return nil, Outcome{}, UserError(why)
}

// clash meldet einen Konflikt und nennt den Stand im Wiki.
func (x *exchange) clash(f versions.File) (*versions.FileChange, Outcome, error) {
	return nil, Outcome{State: ExchangeConflict, ID: f.ID, Path: place(x.s.Versions, f), Hash: f.Hash}, nil
}

func (x *exchange) page(in Incoming) (*versions.FileChange, Outcome, error) {
	s, store := x.s, x.s.Versions
	cur, exists := store.Page(in.ID)
	if in.Delete {
		switch {
		case !exists:
			return nil, Outcome{State: ExchangeDone}, nil
		case !x.by.System:
			return refuse("Seiten löschen dürfen nur Admins.")
		case cur.Hash != in.Base:
			return x.clash(cur)
		}
		f := removal(cur)
		return &f, Outcome{State: ExchangeDone, ID: cur.ID}, nil
	}
	path, ok := strings.CutSuffix(in.Path, ".md")
	if !ok {
		return refuse("Das ist keine Markdown-Datei.")
	}
	path, err := s.sanitize(path)
	if err != nil {
		return refuse("Ungültiger Seitenname: " + err.Error())
	}
	path = s.knownFolder(path)
	text := ""
	if in.Text != nil {
		if text = normal(*in.Text); len(text) > MaxFileSize {
			return refuse("Der Text ist zu lang, erlaubt sind 5 MB.")
		}
	}

	if !exists {
		if in.Text == nil {
			return refuse("Diese Seite gibt es nicht mehr.")
		}
		hash := versions.Hash([]byte(text))
		if other, taken := store.Find(path); taken {
			if other.Hash == hash {
				return nil, Outcome{State: ExchangeDone, ID: other.ID, Path: other.Path + ".md", Hash: hash}, nil
			}
			return x.clash(other)
		}
		f := versions.FileChange{NewPath: path, NewHash: hash}
		if h := store.History(in.ID); len(h) > 0 {
			// Dort bearbeitet, hier gelöscht: Die Seite kehrt zurück.
			if _, last, _ := store.At(in.ID, h[len(h)-1]); last.Owner == 0 {
				f.ID = in.ID
			}
		}
		if gone := s.owner(path); f.ID == 0 && gone != versions.NewOwner && len(store.Attachments(gone)) > 0 {
			f.ID = gone
		}
		if err := x.put(0, text); err != nil {
			return nil, Outcome{}, err
		}
		return &f, Outcome{State: ExchangeDone, Path: path + ".md", Hash: hash}, nil
	}

	f := versions.FileChange{ID: cur.ID, OldPath: cur.Path, OldHash: cur.Hash, NewPath: cur.Path, NewHash: cur.Hash}
	out := Outcome{State: ExchangeDone, ID: cur.ID}
	// Wurde die Seite an beiden Orten umbenannt, gilt der Name im Wiki.
	if in.From == cur.Path+".md" && path != cur.Path {
		if !x.by.System {
			return refuse("Seiten umbenennen dürfen nur Admins.")
		}
		if gone := s.owner(path); gone != cur.ID && gone != versions.NewOwner && len(store.Attachments(gone)) > 0 {
			if _, live := store.PagePath(gone); !live {
				// Unter diesem Namen liegen noch Anhänge einer gelöschten Seite.
				// Auf dem Gerät sind sie mit ihr verschwunden, hier folgen sie jetzt.
				for _, a := range store.Attachments(gone) {
					x.orphans = append(x.orphans, removal(a))
				}
			}
		}
		f.NewPath = path
	}
	if in.Text != nil {
		next := text
		if cur.Hash != in.Base && cur.Hash != versions.Hash([]byte(text)) {
			merged, ok, err := x.merge(cur, in.Base, text)
			if err != nil {
				return nil, Outcome{}, err
			}
			if !ok {
				return x.clash(cur)
			}
			next, out.State = merged, ExchangeMerged
		}
		if f.NewHash = versions.Hash([]byte(next)); f.NewHash != cur.Hash {
			if err := x.put(cur.ID, next); err != nil {
				return nil, Outcome{}, err
			}
		}
	}
	out.Path, out.Hash = f.NewPath+".md", f.NewHash
	if f.NewPath == cur.Path && f.NewHash == cur.Hash {
		return nil, out, nil
	}
	return &f, out, nil
}

// put prüft die Eigenschaften und legt den Text ab.
func (x *exchange) put(id int64, text string) error {
	// Neue Kategorien entstehen dabei nicht: Obsidian schreibt gern eigene
	// Angaben wie tags oder aliases in den Kopf.
	if _, err := x.s.checkHead(x.by, id, text); err != nil {
		return err
	}
	_, err := x.s.Versions.Put([]byte(text))
	return err
}

// merge führt die Fassung im Wiki mit der vom Gerät zusammen.
func (x *exchange) merge(cur versions.File, base, text string) (string, bool, error) {
	store := x.s.Versions
	known := slices.ContainsFunc(store.History(cur.ID), func(nr int) bool {
		_, f, _ := store.At(cur.ID, nr)
		return f.NewHash == base
	})
	if !known || base == "" {
		return "", false, nil
	}
	old, err := x.s.Text(base)
	if err != nil {
		return "", false, err
	}
	now, err := x.s.Text(cur.Hash)
	if err != nil {
		return "", false, err
	}
	merged, ok := textdiff.Merge(old, now, text)
	return merged, ok, nil
}

func (x *exchange) file(in Incoming) (*versions.FileChange, Outcome, error) {
	store := x.s.Versions
	if !x.by.Upload {
		return nil, Outcome{}, ErrUpload
	}
	cur, exists := store.File(in.ID)
	exists = exists && cur.Owner != 0
	if in.Delete {
		if !exists {
			return nil, Outcome{State: ExchangeDone}, nil
		}
		if page, _ := store.PagePath(cur.Owner); !x.by.System && pages.IsSystem(page) {
			return nil, Outcome{}, ErrSystemPage
		}
		if cur.Hash != in.Base {
			return x.clash(cur)
		}
		f := removal(cur)
		return &f, Outcome{State: ExchangeDone, ID: cur.ID}, nil
	}
	i := strings.LastIndexByte(in.Path, '/')
	folder, ok := cutSuffixFold(in.Path[:max(i, 0)], pages.FilesSuffix)
	if !ok {
		return refuse("Anhänge liegen direkt im Ordner ihrer Seite, nicht in einem Unterordner.")
	}
	page, found := store.Find(folder)
	if !found {
		return refuse("Zu dieser Datei gibt es keine Seite.")
	}
	if !x.by.System && pages.IsSystem(page.Path) {
		return nil, Outcome{}, ErrSystemPage
	}
	name, err := pages.SanitizeFile(in.Path[i+1:])
	if err != nil {
		return refuse("Ungültiger Dateiname: " + err.Error())
	}
	var size int64
	if in.Hash != "" {
		if len(in.Hash) != 64 || strings.Trim(in.Hash, "0123456789abcdef") != "" {
			return refuse("Die Datei ist nicht vollständig angekommen.")
		}
		info, err := os.Stat(store.RawName(in.Hash))
		if err != nil {
			return refuse("Die Datei ist nicht vollständig angekommen.")
		}
		size = info.Size()
	}
	full := page.Path + pages.FilesSuffix + "/"
	if !exists || cur.Owner != page.ID {
		if in.Hash == "" {
			return refuse("Diesen Anhang gibt es nicht mehr.")
		}
		if other, taken := store.FindAttachment(page.ID, name); taken {
			if other.Hash == in.Hash {
				return nil, Outcome{State: ExchangeDone, ID: other.ID, Path: full + other.Path, Hash: other.Hash}, nil
			}
			return x.clash(other)
		}
		return &versions.FileChange{Owner: page.ID, Size: size, NewPath: name, NewHash: in.Hash}, Outcome{State: ExchangeDone, Path: full + name, Hash: in.Hash}, nil
	}
	f := versions.FileChange{ID: cur.ID, Owner: cur.Owner, Size: cur.Size, OldPath: cur.Path, OldHash: cur.Hash, NewPath: cur.Path, NewHash: cur.Hash}
	if in.From == place(store, cur) {
		f.NewPath = name
	}
	if in.Hash != "" && in.Hash != cur.Hash {
		if cur.Hash != in.Base {
			return x.clash(cur)
		}
		f.NewHash, f.Size = in.Hash, size
	}
	out := Outcome{State: ExchangeDone, ID: cur.ID, Path: full + f.NewPath, Hash: f.NewHash}
	if f.NewPath == cur.Path && f.NewHash == cur.Hash {
		return nil, out, nil
	}
	return &f, out, nil
}

func cutSuffixFold(s, suffix string) (string, bool) {
	cut := len(s) - len(suffix)
	if cut <= 0 || !strings.EqualFold(s[cut:], suffix) {
		return s, false
	}
	return s[:cut], true
}

// dropClashes nimmt Änderungen heraus, die einen vergebenen Namen wollen oder
// Systemseiten ohne Recht berühren. Fällt eine weg, kann der Name einer
// anderen dadurch besetzt bleiben, deshalb wird wiederholt.
func (x *exchange) dropClashes() {
	type name struct {
		owner int64
		key   string
	}
	for {
		leaving := map[int64]bool{}
		for _, f := range x.files {
			leaving[f.ID] = f.ID != 0
		}
		// Wer seinen Namen behält, hat Vorrang.
		taken := map[name]bool{}
		for _, f := range x.files {
			if f.OldPath != "" && pages.Key(f.OldPath) == pages.Key(f.NewPath) {
				taken[name{f.Owner, pages.Key(f.NewPath)}] = true
			}
		}
		ids := map[int64]bool{}
		bad := -1
		why := ""
		for k, f := range x.files {
			if f.ID != 0 && ids[f.ID] {
				bad, why = k, "Diese Datei kam im selben Abgleich zweimal vor."
				break
			}
			ids[f.ID] = true
			if f.Owner == 0 && !x.by.System && (pages.IsSystem(f.OldPath) || pages.IsSystem(f.NewPath)) {
				bad, why = k, string(ErrSystemPage)
				break
			}
			if f.NewPath == "" || pages.Key(f.OldPath) == pages.Key(f.NewPath) {
				continue
			}
			var other versions.File
			var used bool
			if f.Owner == 0 {
				other, used = x.s.Versions.Find(f.NewPath)
			} else {
				other, used = x.s.Versions.FindAttachment(f.Owner, f.NewPath)
			}
			n := name{f.Owner, pages.Key(f.NewPath)}
			if taken[n] || used && other.ID != f.ID && !leaving[other.ID] {
				bad, why = k, "Der Name „"+f.NewPath+"“ ist schon vergeben."
				break
			}
			taken[n] = true
		}
		if bad < 0 {
			return
		}
		if i := x.from[bad]; i >= 0 {
			x.out[i] = Outcome{State: ExchangeRefused, Reason: why}
		}
		x.files, x.from = slices.Delete(x.files, bad, bad+1), slices.Delete(x.from, bad, bad+1)
	}
}
