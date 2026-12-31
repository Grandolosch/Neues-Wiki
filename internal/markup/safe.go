package markup

import (
	"html"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/util"
)

// Das HTML aus dem Text einer Seite läuft durch einen strengen Filter. Die
// eigenen Bausteine wie InfoBox oder Video brauchen mehr, als er erlaubt.
// Statt ihn für alle zu öffnen, steht während des Filterns an ihrer Stelle
// nur eine Marke. Erst danach kommt ihr HTML hinein. Darin muss alles, was
// aus dem Text stammt, mit esc entschärft sein.
const (
	markOpen  = "\uE000"
	markClose = "\uE001"
)

type state struct {
	env   Env
	opt   Options
	parts []string
	uses  map[string]bool
	cites map[int]*cite
}

const metaState = "zustand"

func stateOf(n ast.Node) *state { return n.OwnerDocument().Meta()[metaState].(*state) }

// put schreibt eigenes HTML an dem Filter vorbei.
func put(w util.BufWriter, n ast.Node, parts ...string) {
	st := stateOf(n)
	_, _ = w.WriteString(markOpen + strconv.Itoa(len(st.parts)) + markClose)
	st.parts = append(st.parts, strings.Join(parts, ""))
}

// fill setzt das eigene HTML ein. Eine Marke, die durch kaputtes HTML im
// Text in einen Tag geraten ist, entfällt. Dort könnte sie Attribute öffnen.
func (st *state) fill(clean string) string {
	if len(st.parts) == 0 {
		return clean
	}
	var b strings.Builder
	inTag := false
	for i := 0; i < len(clean); {
		next := strings.IndexAny(clean[i:], "<>"+markOpen)
		if next < 0 {
			b.WriteString(clean[i:])
			break
		}
		b.WriteString(clean[i : i+next])
		i += next
		switch {
		case clean[i] == '<' || clean[i] == '>':
			inTag = clean[i] == '<'
			b.WriteByte(clean[i])
			i++
		default:
			rest := clean[i+len(markOpen):]
			number, _, ok := strings.Cut(rest, markClose)
			if !ok {
				return b.String()
			}
			if nr, err := strconv.Atoi(number); err == nil && nr < len(st.parts) && !inTag {
				b.WriteString(st.parts[nr])
			}
			i += len(markOpen) + len(number) + len(markClose)
		}
	}
	return b.String()
}

func esc(s string) string { return html.EscapeString(s) }

func itoa[T int | int64](n T) string { return strconv.FormatInt(int64(n), 10) }

// attr liefert ein Attribut oder nichts, wenn der Wert leer ist.
func attr(name, value string) string {
	if value == "" {
		return ""
	}
	return " " + name + `="` + esc(value) + `"`
}
