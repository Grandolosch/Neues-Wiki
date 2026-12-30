package pages

// Resolver findet zu einem Wiki-Link die gemeinte Seite.
type Resolver struct {
	byKey  map[string]string   // Vergleichsform -> Pfad
	byBase map[string][]string // Name ohne Ordner -> Pfade
}

// NewResolver baut die Zuordnung aus allen vorhandenen Seitenpfaden auf.
func NewResolver(paths []string) *Resolver {
	r := &Resolver{
		byKey:  make(map[string]string, len(paths)),
		byBase: make(map[string][]string, len(paths)),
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
	key := Key(clean)
	if p, ok := r.byKey[key]; ok {
		return p, true
	}
	if Base(key) == key {
		if c := r.byBase[key]; len(c) == 1 {
			return c[0], true
		}
	}
	return clean, false
}
