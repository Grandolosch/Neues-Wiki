package markup

import (
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

const (
	maxCSV     = 5 << 20
	maxCSVRows = 5000
)

// tableStart öffnet eine DataTable. Ohne JavaScript bleibt sie eine
// gewöhnliche Tabelle mit allen Zeilen.
func (st *state) tableStart(o embedOptions) string {
	set := ""
	if n := o.number("zeilen", 1, 1000); n > 0 {
		set += ` data-zeilen="` + itoa(n) + `"`
	}
	if o.on("suche", true) {
		set += " data-suche"
	}
	if o.on("sortieren", true) {
		set += " data-sortieren"
	}
	out := `<div class="datentabelle"` + set + `>` + caption("p", o.text("titel")) + `<div class="tabellenrahmen` + o.heightClass("höhe") + `">`
	if ref := o.text("datei"); ref != "" {
		out += st.csvTable(ref, o)
	}
	return out
}

func (st *state) csvTable(ref string, o embedOptions) string {
	f, ok := st.file(ref)
	if !ok {
		return trouble("DataTable: Die Datei „" + ref + "“ gibt es hier nicht.")
	}
	raw, err := st.env.Content(f, maxCSV)
	if errors.Is(err, ErrTooLarge) {
		return trouble("DataTable: „" + f.Name + "“ ist zu groß, erlaubt sind 5 MB.")
	}
	if err != nil {
		return trouble("DataTable: „" + f.Name + "“ ist nicht lesbar.")
	}
	rows, more, err := readCSV(raw, o.text("trennzeichen"))
	if err != nil {
		return trouble("DataTable: „" + f.Name + "“ ist keine gültige CSV-Datei.")
	}
	if len(rows) == 0 {
		return trouble("DataTable: „" + f.Name + "“ ist leer.")
	}
	var head []string
	if o.on("kopfzeile", true) {
		head, rows = rows[0], rows[1:]
	}
	width := len(head)
	for _, r := range rows {
		width = max(width, len(r))
	}
	var columns []int
	if choice := o.text("spalten"); choice == "" {
		for i := range width {
			columns = append(columns, i)
		}
	} else {
		for c := range strings.SplitSeq(choice, ",") {
			c = strings.TrimSpace(c)
			found := -1
			for i, h := range head {
				if pages.Key(h) == pages.Key(c) {
					found = i
				}
			}
			if n, err := strconv.Atoi(c); found < 0 && err == nil && n >= 1 && n <= width {
				found = n - 1
			}
			if found < 0 {
				return trouble("DataTable: Die Spalte „" + c + "“ gibt es in „" + f.Name + "“ nicht.")
			}
			columns = append(columns, found)
		}
	}
	names := make([]string, len(columns))
	for i, c := range columns {
		if c < len(head) {
			names[i] = head[c]
		} else {
			names[i] = "Spalte " + itoa(c+1)
		}
	}
	if own := o.text("namen"); own != "" {
		for i, n := range strings.Split(own, ",") {
			if n = strings.TrimSpace(n); i < len(names) && n != "" {
				names[i] = n
			}
		}
	}
	var b strings.Builder
	b.WriteString("<table><thead><tr>")
	for _, n := range names {
		b.WriteString("<th>" + esc(strings.TrimSpace(n)) + "</th>")
	}
	b.WriteString("</tr></thead><tbody>")
	for _, r := range rows {
		b.WriteString("<tr>")
		for _, c := range columns {
			value := ""
			if c < len(r) {
				value = r[c]
			}
			b.WriteString("<td>" + esc(value) + "</td>")
		}
		b.WriteString("</tr>")
	}
	b.WriteString("</tbody></table>")
	if more {
		b.WriteString(`<p class="hilfe">Gezeigt werden die ersten ` + itoa(maxCSVRows) + ` Zeilen. <a href="` + esc(f.URL()) + `">Vollständige Datei</a></p>`)
	}
	return b.String()
}

func readCSV(raw []byte, separator string) (rows [][]string, more bool, err error) {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(raw) { // ältere Excel-Fassungen speichern so
		if raw, err = charmap.Windows1252.NewDecoder().Bytes(raw); err != nil {
			return nil, false, err
		}
	}
	comma := rune(0)
	switch strings.ToLower(separator) {
	case "":
		first, _, _ := bytes.Cut(raw, []byte("\n"))
		comma = ','
		for _, c := range ";\t|" {
			if strings.Count(string(first), string(c)) > strings.Count(string(first), string(comma)) {
				comma = c
			}
		}
	case "tab", `\t`:
		comma = '\t'
	default:
		comma, _ = utf8.DecodeRuneInString(separator)
	}
	r := csv.NewReader(bytes.NewReader(raw))
	r.Comma, r.FieldsPerRecord, r.LazyQuotes = comma, -1, true
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			return rows, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		if len(rows) > maxCSVRows {
			return rows, true, nil
		}
		rows = append(rows, row)
	}
}
