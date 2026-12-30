package textdiff

import (
	"slices"
	"strings"
)

// Merge überträgt die Änderung von base nach theirs auf ours. Haben beide
// dieselbe Stelle verschieden geändert, ist ok falsch.
func Merge(base, ours, theirs string) (merged string, ok bool) {
	o, a, b := strings.SplitAfter(base, "\n"), strings.SplitAfter(ours, "\n"), strings.SplitAfter(theirs, "\n")
	inA, inB := positions(len(o), Match(o, a)), positions(len(o), Match(o, b))
	var out []string
	i, ja, jb := 0, 0, 0
	for k := 0; k <= len(o); k++ {
		ka, kb := len(a), len(b)
		if k < len(o) {
			ka, kb = inA[k], inB[k]
			if ka < 0 || kb < 0 {
				continue // nicht in allen drei Fassungen gleich
			}
		}
		old, x, y := o[i:k], a[ja:ka], b[jb:kb]
		switch {
		case slices.Equal(x, old), slices.Equal(x, y):
			out = append(out, y...)
		case slices.Equal(y, old):
			out = append(out, x...)
		default:
			return "", false
		}
		if k < len(o) {
			out = append(out, o[k])
			i, ja, jb = k+1, ka+1, kb+1
		}
	}
	return strings.Join(out, ""), true
}

func positions(n int, pairs []Pair) []int {
	pos := make([]int, n)
	for i := range pos {
		pos[i] = -1
	}
	for _, p := range pairs {
		pos[p.Old] = p.New
	}
	return pos
}
