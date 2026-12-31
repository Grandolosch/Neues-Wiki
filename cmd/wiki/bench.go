package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

var (
	firstNames = strings.Fields("Anna Berta Carl Dora Emil Frieda Georg Hanna Ida Jakob Käthe Ludwig")
	surnames   = strings.Fields("Adler Bäcker Conrad Dietrich Ebert Fischer Graf Hübner Iversen Jäger Krämer Lorenz Möller Neumann Otto Pauli Quandt Richter Schäfer Thoma Ullrich Vogt Weber Zeller")
	jobs       = strings.Fields("Astronom Bäcker Drucker Händler Kaufmann Maler Schreiber Uhrmacher")
)

func testName(i int) string {
	switch {
	case i%10 == 8:
		return fmt.Sprintf("Quellen/Testquelle %05d", i)
	case i%10 == 9:
		return fmt.Sprintf("Fälle/Testfall %05d", i)
	}
	return fmt.Sprintf("%s %s %05d", firstNames[i%len(firstNames)], surnames[i/7%len(surnames)], i)
}

// testData legt Seiten mit Eigenschaften, Überschriften, Tabelle und zufälligen Links an.
// Jeder Lauf erzeugt dieselben Seiten.
func testData(args []string) error {
	fs := flag.NewFlagSet("testdaten", flag.ExitOnError)
	count := fs.Int("anzahl", 10000, "Zahl der Seiten")
	links := fs.Int("links", 5, "Links je Seite, im Schnitt")
	dir := fs.String("ziel", "", "leerer Ordner für die Seiten")
	_ = fs.Parse(args)
	if *dir == "" {
		return errors.New("bitte -ziel angeben")
	}
	if *count < 1 || *links < 0 {
		return errors.New("anzahl muss größer als 0 sein und links darf nicht negativ sein")
	}
	if old, err := os.ReadDir(*dir); err == nil && len(old) > 0 {
		return fmt.Errorf("%s ist nicht leer", *dir)
	}
	rnd := rand.New(rand.NewPCG(1, 2))
	const words = "Der Brief nennt mehrere Orte und eine Reise nach Süden, deren Verlauf nur aus späteren Abschriften bekannt ist. "
	target := func(from int) string {
		switch n := rnd.IntN(20); {
		case n == 0: // etwa jeder zwanzigste Link führt auf eine fehlende Seite
			return testName(*count + rnd.IntN(max(1, *count/20)))
		case n < 13: // meist verweisen Seiten auf ihr Umfeld
			return testName(min(from/50*50+rnd.IntN(50), *count-1))
		case n < 16: // einige wenige Seiten sind sehr bekannt
			return testName(rnd.IntN(max(1, *count/100)) * 10 % *count)
		}
		return testName(rnd.IntN(*count))
	}
	for i := range *count {
		left := rnd.IntN(2**links + 1)
		var b strings.Builder
		if i%10 < 8 {
			fmt.Fprintf(&b, "---\nBeteiligung: %s\nSchauplatz: [Ort %d, Stadt %d]\n", []string{"Verfasser", "Empfänger", "Zeuge"}[rnd.IntN(3)], rnd.IntN(300), rnd.IntN(40))
			if rnd.IntN(4) > 0 {
				fmt.Fprintf(&b, "Profession: %s\n", jobs[rnd.IntN(len(jobs))])
			}
			b.WriteString("---\n")
		}
		for s := range 4 + rnd.IntN(4) {
			fmt.Fprintf(&b, "## Abschnitt %d\n\n", s+1)
			for range 3 {
				b.WriteString(strings.Repeat(words, 2+rnd.IntN(3)))
				if left > 0 {
					fmt.Fprintf(&b, "Siehe [[%s]].", target(i))
					left--
				}
				b.WriteString("\n\n")
			}
		}
		for ; left > 0; left-- {
			fmt.Fprintf(&b, "- Siehe auch **[[%s|diese Seite]]**\n", target(i))
		}
		b.WriteString("\n| Jahr | Ort |\n| --- | --- |\n| 1601 | Prag |\n| 1604 | Wien |\n")
		file := filepath.Join(*dir, filepath.FromSlash(testName(i))+".md")
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, []byte(b.String()), 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("%d Seiten in %s angelegt\n", *count, *dir)
	return nil
}

// measure ruft zufällige Testseiten nacheinander ab.
func measure(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("messen", flag.ExitOnError)
	base := fs.String("adresse", "http://localhost:8080", "Adresse des Wikis")
	count := fs.Int("anzahl", 10000, "Zahl der Testseiten im Wiki")
	n := fs.Int("abrufe", 2000, "Zahl der Abrufe")
	cookie := fs.String("cookie", "", "Cookie einer Anmeldung, um als dieses Konto zu messen")
	_ = fs.Parse(args)
	if *n < 1 || *count < 1 {
		return errors.New("anzahl und abrufe müssen größer als 0 sein")
	}
	rnd := rand.New(rand.NewPCG(3, 4))
	person := func() string { return testName(rnd.IntN(*count) / 10 * 10) }
	for _, job := range []struct {
		name string
		n    int
		path func() string
	}{
		{"Seite öffnen", *n, func() string { return pages.URL(testName(rnd.IntN(*count))) }},
		{"Schnellsuche", max(*n/10, 1), func() string {
			name := []rune(person())
			return "/-/api/vorschlaege?suche=" + url.QueryEscape(string(name[:min(len(name), 2+rnd.IntN(9))]))
		}},
		{"Volltextsuche", max(*n/100, 1), func() string { return "/-/suche?q=" + url.QueryEscape("reise "+strings.Fields(person())[1]) }},
		{"Verzeichnis", max(*n/100, 1), func() string { return "/-/alle/1" }},
		{"Verzeichnis mit Filter", max(*n/100, 1), func() string {
			return "/-/alle/1?" + url.Values{"e": {"Profession:" + jobs[rnd.IntN(len(jobs))], fmt.Sprintf("Schauplatz:Stadt %d", rnd.IntN(40))}}.Encode()
		}},
		{"Netz einer Seite, 2 Ebenen", max(*n/20, 1), func() string {
			return "/-/api/netz" + pages.URL(testName(rnd.IntN(*count))) + "?umkreis=2&arten=1&fehlende=1"
		}},
		{"Globales Netz", max(*n/100, 1), func() string { return "/-/api/netz" }},
		{"Legende", max(*n/100, 1), func() string { return "/-/legende" }},
	} {
		if err := measureOne(ctx, job.name, *base, *cookie, job.n, job.path); err != nil {
			return err
		}
	}
	return nil
}

func measureOne(ctx context.Context, name, base, cookie string, n int, path func() string) error {
	times := make([]time.Duration, 0, n)
	var size int64
	for range n {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path(), nil)
		if err != nil {
			return err
		}
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		begin := time.Now()
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		got, err := io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		if err != nil {
			return err
		}
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("%s: %s (sind die Testseiten eingelesen?)", req.URL, res.Status)
		}
		times = append(times, time.Since(begin))
		size += got
	}
	slices.Sort(times)
	at := func(p float64) time.Duration { return times[int(p*float64(len(times)-1))].Round(10 * time.Microsecond) }
	fmt.Printf("%s: %d Abrufe, im Schnitt %d KB, üblich (50 %%) %v, langsam (95 %%) %v, sehr langsam (99 %%) %v\n",
		name, n, size/int64(n)/1024, at(.5), at(.95), at(.99))
	return nil
}
