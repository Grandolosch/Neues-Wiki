package wiki

import (
	"context"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/Grandolosch/Neues-Wiki/internal/markup"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/versions"
)

const errNoFile = UserError("Diesen Anhang gibt es nicht mehr.")

// Schlüssel für das, wovon das HTML einer Seite abhängt.

func useFile(owner int64, name string) string { return useFiles(owner) + "/" + pages.Key(name) }

func useFiles(owner int64) string { return "anhang:" + strconv.FormatInt(owner, 10) }

func useFolder(folder string) string { return "ordner:" + pages.Key(folder) }

func useHeadings(folder string) string { return "titel:" + pages.Key(folder) }

// owner ist die Nummer der Seite, die zuletzt so hieß, auch wenn es sie nicht
// mehr oder noch nicht gibt. Ohne eine solche ist es versions.NewOwner.
func (s *Service) owner(path string) int64 {
	if id, ok := s.Versions.FindDeleted(path); ok {
		if last, _ := s.Versions.PagePath(id); pages.Key(last) == pages.Key(path) {
			return id
		}
	}
	return versions.NewOwner
}

func removal(f versions.File) versions.FileChange {
	return versions.FileChange{ID: f.ID, Owner: f.Owner, OldPath: f.Path, OldHash: f.Hash}
}

// size sucht die Größe einer früheren Fassung. Bei Seiten ist sie 0.
func (s *Service) size(id int64, hash string) int64 {
	for _, nr := range s.Versions.History(id) {
		if _, f, _ := s.Versions.At(id, nr); f.NewHash == hash {
			return f.Size
		}
	}
	return 0
}

// FileInfo beschreibt eine Fassung eines Anhangs.
func (s *Service) FileInfo(f versions.File) markup.File {
	c, _ := s.Versions.Change(f.Nr)
	out := markup.File{ID: f.ID, Owner: f.Owner, Name: f.Path, Hash: f.Hash, Size: f.Size, Time: c.Time, Author: c.Author, Comment: c.Message}
	out.Width, out.Height = s.thumbs.dimensions(s.Versions, f.Hash, f.Path)
	return out
}

// Attachments nennt die Anhänge einer Seite, auch einer gelöschten.
func (s *Service) Attachments(path string) []markup.File {
	list := s.Versions.Attachments(s.owner(path))
	out := make([]markup.File, len(list))
	for i, f := range list {
		out[i] = s.FileInfo(f)
	}
	return out
}

// Upload ist eine hochgeladene Datei. Ihr Inhalt liegt schon im
// Versionsspeicher.
type Upload struct {
	Name string
	Hash string
	Size int64
}

// Store legt den Inhalt einer hochgeladenen Datei ab.
func (s *Service) Store(r io.Reader) (hash string, size int64, err error) {
	return s.Versions.PutRaw(r, s.cfg.MaxUploadMB<<20)
}

// Attach hängt Dateien an eine Seite. Gibt es einen Namen schon, entsteht mit
// replace eine neue Fassung und sonst ein neuer Name wie bild-2.png.
// Geliefert werden die Namen, unter denen die Dateien jetzt liegen.
func (s *Service) Attach(ctx context.Context, by Author, path string, list []Upload, message string, replace bool) ([]markup.File, error) {
	if len(list) == 0 {
		return nil, UserError("Bitte wähle mindestens eine Datei aus.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	base := versions.FileChange{}
	if cur, ok := s.Versions.Find(path); ok {
		base.Owner = cur.ID
	} else {
		clean, err := pages.Sanitize(path)
		if err != nil {
			return nil, UserError("Ungültiger Seitenname: " + err.Error())
		}
		path = s.knownFolder(clean)
		base.Owner = s.owner(path)
		if base.Owner == versions.NewOwner {
			base.OwnerPath = path
		}
	}
	taken := map[string]bool{}
	var files []versions.FileChange
	var names, added []string
	for _, u := range list {
		name, err := pages.SanitizeFile(u.Name)
		if err != nil {
			return nil, UserError("Ungültiger Dateiname „" + u.Name + "“: " + err.Error())
		}
		f := base
		f.NewHash, f.Size = u.Hash, u.Size
		cur, exists := s.Versions.FindAttachment(base.Owner, name)
		if exists && replace && !taken[pages.Key(name)] {
			f.ID, f.OldPath, f.OldHash, name = cur.ID, cur.Path, cur.Hash, cur.Path
		} else if exists || taken[pages.Key(name)] {
			name = s.freeName(base.Owner, name, taken)
		}
		taken[pages.Key(name)] = true
		names = append(names, name)
		if f.OldHash == f.NewHash {
			continue
		}
		f.NewPath = name
		files = append(files, f)
		added = append(added, name)
	}
	if len(files) > 0 {
		c, err := s.commit(ctx, by, message, "Angehängt: "+strings.Join(added, ", "), 0, files)
		if err != nil {
			return nil, err
		}
		base.Owner = c.Files[0].Owner
	}
	out := make([]markup.File, len(names))
	for i, n := range names {
		f, _ := s.Versions.FindAttachment(base.Owner, n)
		out[i] = s.FileInfo(f)
	}
	return out, nil
}

func (s *Service) freeName(owner int64, name string, taken map[string]bool) string {
	stem, ext := name, ""
	if i := strings.LastIndexByte(name, '.'); i > 0 {
		stem, ext = name[:i], name[i:]
	}
	for i := 2; ; i++ {
		next := stem + "-" + strconv.Itoa(i) + ext
		if _, exists := s.Versions.FindAttachment(owner, next); !exists && !taken[pages.Key(next)] {
			return next
		}
	}
}

func (s *Service) attachment(id int64) (versions.File, error) {
	f, ok := s.Versions.File(id)
	if !ok || f.Owner == 0 {
		return f, errNoFile
	}
	return f, nil
}

// Replace gibt einem Anhang eine neue Fassung. Name und Verweise bleiben.
func (s *Service) Replace(ctx context.Context, by Author, id int64, u Upload, message string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.attachment(id)
	if err != nil {
		return err
	}
	if cur.Hash == u.Hash {
		return UserError("Die Datei hat denselben Inhalt wie bisher.")
	}
	_, err = s.commit(ctx, by, message, "Anhang ersetzt: "+cur.Path, 0, []versions.FileChange{
		{ID: id, Owner: cur.Owner, Size: u.Size, OldPath: cur.Path, OldHash: cur.Hash, NewPath: cur.Path, NewHash: u.Hash}})
	return err
}

// Restore macht eine frühere Fassung eines Anhangs wieder zur aktuellen.
func (s *Service) Restore(ctx context.Context, by Author, id int64, nr int, message string) error {
	_, f, ok := s.Versions.At(id, nr)
	if !ok || f.NewHash == "" || f.Owner == 0 {
		return UserError("Diese Fassung gibt es nicht.")
	}
	if message == "" {
		message = "Fassung " + strconv.Itoa(nr) + " wiederhergestellt: " + f.NewPath
	}
	if _, exists := s.Versions.File(id); exists {
		return s.Replace(ctx, by, id, Upload{Hash: f.NewHash, Size: f.Size}, message)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, taken := s.Versions.FindAttachment(f.Owner, f.NewPath); taken {
		return UserError("Unter diesem Namen gibt es inzwischen einen anderen Anhang.")
	}
	_, err := s.commit(ctx, by, message, "", 0, []versions.FileChange{{ID: id, Owner: f.Owner, Size: f.Size, NewPath: f.NewPath, NewHash: f.NewHash}})
	return err
}

// RenameFile benennt einen Anhang um und passt auf Wunsch alle Verweise an.
func (s *Service) RenameFile(ctx context.Context, by Author, id int64, name, message string, adjust bool) error {
	name, err := pages.SanitizeFile(name)
	if err != nil {
		return UserError("Ungültiger Dateiname: " + err.Error())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.attachment(id)
	if err != nil {
		return err
	}
	if name == cur.Path {
		return UserError("Die Datei heißt schon so.")
	}
	if other, taken := s.Versions.FindAttachment(cur.Owner, name); taken && other.ID != id {
		return UserError("An dieser Seite hängt schon eine Datei mit dem Namen „" + other.Path + "“.")
	}
	files := []versions.FileChange{{ID: id, Owner: cur.Owner, Size: cur.Size, OldPath: cur.Path, OldHash: cur.Hash, NewPath: name, NewHash: cur.Hash}}
	if adjust {
		more, err := s.adjustFiles(ctx, by, cur, name)
		if err != nil {
			return err
		}
		files = append(files, more...)
	}
	_, err = s.commit(ctx, by, message, "Anhang umbenannt: "+cur.Path+" in "+name, 0, files)
	return err
}

func (s *Service) adjustFiles(ctx context.Context, by Author, file versions.File, name string) ([]versions.FileChange, error) {
	if s.stale {
		if err := s.syncIndex(ctx); err != nil {
			return nil, err
		}
	}
	ids, err := s.db.Affected(ctx, nil, []string{useFile(file.Owner, file.Path)})
	if err != nil {
		return nil, err
	}
	slices.Sort(ids)
	var out []versions.FileChange
	for _, id := range ids {
		f, ok := s.Versions.Page(id)
		if !ok || pages.IsSystem(f.Path) && !by.System {
			continue
		}
		raw, err := s.Versions.Get(f.Hash)
		if err != nil {
			return nil, err
		}
		env := s.env(f.Path)
		next := s.renderer.Rewrite(raw, nil, func(ref string) (string, bool) {
			page, old := markup.Ref(pages.Clean(ref))
			if hit, ok := env.File(page, old); !ok || hit.ID != file.ID {
				return "", false
			}
			if page != "" {
				return page + "/" + name, true
			}
			return name, true
		})
		if string(raw) == string(next) {
			continue
		}
		hash, err := s.Versions.Put(next)
		if err != nil {
			return nil, err
		}
		out = append(out, versions.FileChange{ID: id, OldPath: f.Path, OldHash: f.Hash, NewPath: f.Path, NewHash: hash})
	}
	return out, nil
}

// DeleteFile löscht einen Anhang. Seine Fassungen bleiben erhalten.
func (s *Service) DeleteFile(ctx context.Context, by Author, id int64, message string) (versions.Change, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.attachment(id)
	if err != nil {
		return versions.Change{}, err
	}
	return s.commit(ctx, by, message, "Anhang gelöscht: "+cur.Path, 0, []versions.FileChange{removal(cur)})
}

// PagesUsing nennt die Seiten, in deren Text ein Anhang vorkommt.
func (s *Service) PagesUsing(ctx context.Context, f versions.File) ([]string, error) {
	ids, err := s.db.Affected(ctx, nil, []string{useFile(f.Owner, f.Path)})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, id := range ids {
		if p, ok := s.Versions.Page(id); ok {
			out = append(out, p.Path)
		}
	}
	slices.Sort(out)
	return out, nil
}

// pageEnv verbindet das Umwandeln einer Seite mit dem übrigen Wiki und merkt sich,
// was dabei gebraucht wurde.
type pageEnv struct {
	*pages.Resolver
	s     *Service
	path  string
	owner int64
	uses  map[string]bool
	links map[string]markup.Link
}

func (s *Service) env(path string) *pageEnv {
	return &pageEnv{Resolver: s.resolver.Load(), s: s, path: path, owner: s.owner(path), uses: map[string]bool{}, links: map[string]markup.Link{}}
}

func (e *pageEnv) File(page, name string) (markup.File, bool) {
	owner := e.owner
	if page != "" {
		path, _ := e.Resolve(page)
		e.links[pages.Key(page)] = markup.Link{Target: page, Resolved: path}
		owner = e.s.owner(path)
	}
	if owner == versions.NewOwner {
		return markup.File{}, false
	}
	e.uses[useFile(owner, name)] = true
	f, ok := e.s.Versions.FindAttachment(owner, name)
	if !ok {
		return markup.File{}, false
	}
	return e.s.FileInfo(f), true
}

func (e *pageEnv) Files() []markup.File {
	e.uses[useFiles(e.owner)] = true
	list := e.s.Versions.Attachments(e.owner)
	out := make([]markup.File, len(list))
	for i, f := range list {
		out[i] = e.s.FileInfo(f)
	}
	return out
}

func (e *pageEnv) Children(folder string, headings bool) []markup.Child {
	if folder = pages.Clean(folder); folder == "" {
		folder = e.path
	} else if path, ok := e.Resolve(folder); ok {
		folder = path
	}
	e.uses[useFolder(folder)] = true
	if headings {
		e.uses[useHeadings(folder)] = true
	}
	list := e.s.Children(folder)
	out := make([]markup.Child, len(list))
	for i, f := range list {
		out[i].Path = f.Path
		if headings {
			if text, err := e.s.Text(f.Hash); err == nil {
				out[i].Headings = e.s.renderer.Headings([]byte(text))
			}
		}
	}
	slices.SortStableFunc(out, func(a, b markup.Child) int {
		return strings.Compare(sortKey(pages.Base(a.Path)), sortKey(pages.Base(b.Path)))
	})
	return out
}

var umlauts = strings.NewReplacer("ä", "a", "ö", "o", "ü", "u", "ß", "ss")

func sortKey(name string) string { return umlauts.Replace(pages.Key(name)) }

func (e *pageEnv) Content(f markup.File, limit int64) ([]byte, error) {
	if f.Size > limit {
		return nil, markup.ErrTooLarge
	}
	r, err := e.s.Versions.OpenRaw(f.Hash)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(io.LimitReader(r, limit))
}

func (e *pageEnv) used() []string {
	out := make([]string, 0, len(e.uses))
	for u := range e.uses {
		out = append(out, u)
	}
	return out
}

// addLinks ergänzt Seiten, deren Anhänge gezeigt werden. So bemerkt diese
// Seite, wenn eine davon entsteht, verschwindet oder anders heißt.
func (e *pageEnv) addLinks(r *markup.Result) {
	for _, l := range r.Links {
		delete(e.links, pages.Key(l.Target))
	}
	for _, l := range e.links {
		r.Links = append(r.Links, l)
	}
}

// FindPages sucht Seiten nach Teilen ihres Namens. Zuerst kommen Namen, die
// so beginnen.
func (s *Service) FindPages(query string, limit int) []string {
	words := strings.Fields(sortKey(query))
	type hit struct {
		path, key string
		rank      int
	}
	var hits []hit
	for _, f := range s.Versions.Files() {
		h := hit{path: f.Path, key: sortKey(f.Path)}
		name := pages.Base(h.key)
		match := true
		for i, w := range words {
			switch {
			case !strings.Contains(h.key, w):
				match = false
			case i == 0 && !strings.HasPrefix(name, w):
				h.rank = 1
				if !strings.Contains(name, w) {
					h.rank = 2
				}
			}
		}
		if !match || pages.IsSystem(f.Path) && len(words) == 0 {
			continue
		}
		hits = append(hits, h)
	}
	slices.SortFunc(hits, func(a, b hit) int {
		if a.rank != b.rank {
			return a.rank - b.rank
		}
		return strings.Compare(a.key, b.key)
	})
	out := make([]string, 0, min(limit, len(hits)))
	for _, h := range hits[:min(limit, len(hits))] {
		out = append(out, h.path)
	}
	return out
}
