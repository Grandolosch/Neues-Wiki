package pages

import "strings"

// Resolver findet zu einem Wiki-Link die gemeinte Seite.
type Resolver struct {
	byKey  map[string]string   // Vergleichsform -> Pfad
	byBase map[string][]string // Name ohne Ordner -> Pfade
	spaces bool                // Unterstriche gelten als Leerzeichen
}

// NewResolver baut die Zuordnung aus allen vorhandenen Seitenpfaden auf. Mit
// spaces führt ein Link auf Tycho_Brahe zur Seite „Tycho Brahe“.
func NewResolver(paths []string, spaces bool) *Resolver {
	r := &Resolver{
		byKey:  make(map[string]string, len(paths)),
		byBase: make(map[string][]string, len(paths)),
		spaces: spaces,
	}
	for _, p := range paths {
		k := Key(p)
		r.byKey[k] = p
		if !IsSystem(p) {
			r.byBase[Base(k)] = append(r.byBase[Base(k)], p)
		}
	}
	return r
}

// Resolve sucht zuerst den vollständigen Pfad. Fehlt der Ordner im Link,
// genügt der Name, solange er im ganzen Wiki eindeutig ist.
func (r *Resolver) Resolve(target string) (path string, exists bool) {
	clean := Clean(target)
	if p, ok := r.find(Key(clean)); ok {
		return p, true
	}
	if r.spaces && strings.Contains(clean, "_") {
		spaced := Spaced(clean)
		if p, ok := r.find(Key(spaced)); ok {
			return p, true
		}
		return spaced, false
	}
	return clean, false
}

func (r *Resolver) find(key string) (path string, exists bool) {
	if p, ok := r.byKey[key]; ok {
		return p, true
	}
	if Base(key) == key {
		if c := r.byBase[key]; len(c) == 1 {
			return c[0], true
		}
	}
	return "", false
}

// Spaced macht aus Unterstrichen Leerzeichen. Der Ordner der Systemseiten
// behält seinen Namen.
func Spaced(path string) string {
	if IsSystem(path) {
		folder, rest, _ := strings.Cut(path, "/")
		return Clean(folder + "/" + strings.ReplaceAll(rest, "_", " "))
	}
	return Clean(strings.ReplaceAll(path, "_", " "))
}
