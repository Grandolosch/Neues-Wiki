package wiki

import "github.com/Grandolosch/Neues-Wiki/internal/textdiff"

// BlameLine ist eine Zeile mit der Änderung, aus der sie stammt.
type BlameLine struct {
	Text string
	Nr   int
}

// Blame ermittelt zu jeder Zeile der aktuellen Fassung ihre Herkunft. Dazu
// wird die Geschichte der Seite von der ersten Fassung an nachgespielt.
func (s *Service) Blame(id int64) ([]BlameLine, error) {
	var texts []string
	var origin []int
	last := ""
	for _, nr := range s.Versions.History(id) {
		_, f, _ := s.Versions.At(id, nr)
		if f.NewHash == last || f.NewHash == "" {
			continue // nur umbenannt oder gelöscht
		}
		text, err := s.Text(f.NewHash)
		if err != nil {
			return nil, err
		}
		last = f.NewHash
		next := textdiff.Lines(text)
		from := make([]int, len(next))
		for i := range from {
			from[i] = nr
		}
		for _, p := range textdiff.Match(texts, next) {
			from[p.New] = origin[p.Old]
		}
		texts, origin = next, from
	}
	out := make([]BlameLine, len(texts))
	for i := range texts {
		out[i] = BlameLine{texts[i], origin[i]}
	}
	return out, nil
}
