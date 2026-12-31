package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

func testName(i int) string {
	switch {
	case i%10 == 8:
		return fmt.Sprintf("Quellen/Testquelle %05d", i)
	case i%10 == 9:
		return fmt.Sprintf("Fälle/Testfall %05d", i)
	}
	return fmt.Sprintf("Testperson %05d", i)
}

// testData legt Seiten mit Überschriften, Tabelle und zufälligen Links an.
// Jeder Lauf erzeugt dieselben Seiten.
func testData(args []string) error {
	fs := flag.NewFlagSet("testdaten", flag.ExitOnError)
	count := fs.Int("anzahl", 10000, "Zahl der Seiten")
	dir := fs.String("ziel", "", "leerer Ordner für die Seiten")
	_ = fs.Parse(args)
	if *dir == "" {
		return errors.New("bitte -ziel angeben")
	}
	if old, err := os.ReadDir(*dir); err == nil && len(old) > 0 {
		return fmt.Errorf("%s ist nicht leer", *dir)
	}
	rnd := rand.New(rand.NewPCG(1, 2))
	const words = "Der Brief nennt mehrere Orte und eine Reise nach Süden, deren Verlauf nur aus späteren Abschriften bekannt ist. "
	for i := range *count {
		var b strings.Builder
		for s := range 4 + rnd.IntN(4) {
			fmt.Fprintf(&b, "## Abschnitt %d\n\n", s+1)
			for range 3 {
				b.WriteString(strings.Repeat(words, 2+rnd.IntN(3)))
				// Etwa jeder zwanzigste Link führt auf eine fehlende Seite.
				fmt.Fprintf(&b, "Siehe [[%s]] und **[[%s|diese Seite]]**.\n\n",
					testName(rnd.IntN(*count+*count/20)), testName(rnd.IntN(*count)))
			}
		}
		b.WriteString("| Jahr | Ort |\n| --- | --- |\n| 1601 | Prag |\n| 1604 | Wien |\n")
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
	times := make([]time.Duration, 0, *n)
	var size int64
	for range *n {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, *base+pages.URL(testName(rnd.IntN(*count))), nil)
		if err != nil {
			return err
		}
		if *cookie != "" {
			req.Header.Set("Cookie", *cookie)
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
	fmt.Printf("%d Abrufe, im Schnitt %d KB\nüblich (50 %%): %v\nlangsam (95 %%): %v\nsehr langsam (99 %%): %v\n",
		*n, size/int64(*n)/1024, at(.5), at(.95), at(.99))
	return nil
}
