package wiki

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Grandolosch/Neues-Wiki/internal/pages"
	"github.com/Grandolosch/Neues-Wiki/internal/versions"
)

func (e *env) upload(name, content string) Upload {
	e.t.Helper()
	hash, size, err := e.Store(strings.NewReader(content))
	if err != nil {
		e.t.Fatal(err)
	}
	return Upload{name, hash, size}
}

func (e *env) attach(page string, pairs ...string) []int64 {
	e.t.Helper()
	var list []Upload
	for i := 0; i < len(pairs); i += 2 {
		list = append(list, e.upload(pairs[i], pairs[i+1]))
	}
	files, err := e.Attach(context.Background(), admin, page, list, "", true)
	if err != nil {
		e.t.Fatal(err)
	}
	var ids []int64
	for _, f := range files {
		ids = append(ids, f.ID)
	}
	return ids
}

// onDisk liest eine Datei der Arbeitskopie.
func (e *env) onDisk(rel string) string {
	raw, err := os.ReadFile(filepath.Join(e.dir, "seiten", filepath.FromSlash(rel)))
	if err != nil {
		return "(fehlt)"
	}
	return string(raw)
}

func (e *env) html(path string) string {
	e.t.Helper()
	p, err := e.db.Page(context.Background(), pages.Key(path))
	if err != nil {
		e.t.Fatal(err)
	}
	return p.HTML
}

func (e *env) shows(page, part string, want bool) {
	e.t.Helper()
	if html := e.html(page); strings.Contains(html, part) != want {
		e.t.Errorf("%s: %q vorhanden=%t in\n%s", page, part, !want, html)
	}
}

func TestAttachments(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	id := e.save("Ada", "[k](karte.txt)\n\n{{AttachmentList}}")
	e.save("Andere", "[x](Ada/karte.txt) [y](Ada/fehlt.txt)")
	e.shows("Ada", "Datei noch nicht vorhanden", true)
	ids := e.attach("Ada", "karte.txt", "eins", "b/../Notiz?.txt", "zwei")
	e.consistent()
	e.shows("Ada", "/-/datei/1/karte.txt?v="+versions.Hash([]byte("eins"))[:16], true)
	e.shows("Ada", "noch nicht", false)
	e.shows("Ada", "b .. Notiz.txt", true)
	e.shows("Andere", "/-/datei/1/karte.txt", true)
	if e.onDisk("Ada.dateien/karte.txt") != "eins" {
		t.Error("Anhang fehlt neben der Seite")
	}

	// Gleicher Inhalt ergibt keine Version, ein neuer eine zweite Fassung.
	head := e.Versions.Head()
	if again := e.attach("ada", "KARTE.txt", "eins"); again[0] != ids[0] || e.Versions.Head() != head {
		t.Error("gleicher Inhalt noch einmal gespeichert")
	}
	e.attach("Ada", "karte.txt", "zwei")
	e.shows("Andere", versions.Hash([]byte("zwei"))[:16], true)
	if len(e.Versions.History(ids[0])) != 2 || e.onDisk("Ada.dateien/karte.txt") != "zwei" {
		t.Error("keine zweite Fassung")
	}
	// Ohne Ersetzen entsteht ein neuer Name, auch zweimal auf einmal.
	files, err := e.Attach(ctx, admin, "Ada", []Upload{e.upload("karte.txt", "a"), e.upload("karte.txt", "b")}, "", false)
	if err != nil || files[0].Name != "karte-2.txt" || files[1].Name != "karte-3.txt" {
		t.Fatal(files, err)
	}

	// Umbenennen passt Verweise auf beiden Seiten an, in einer Änderung.
	head = e.Versions.Head()
	if err := e.RenameFile(ctx, admin, ids[0], "alte karte.txt", "", true); err != nil {
		t.Fatal(err)
	}
	if e.Versions.Head() != head+1 || !strings.HasPrefix(e.text("Ada"), "[k](<alte karte.txt>)") || !strings.HasPrefix(e.text("Andere"), "[x](<Ada/alte karte.txt>)") {
		t.Error(e.text("Ada"), e.text("Andere"))
	}
	e.consistent()
	for _, name := range []string{"", "KARTE-2.txt", "alte karte.txt", "/"} {
		if err := e.RenameFile(ctx, admin, ids[0], name, "", false); !isUserError(err) {
			t.Errorf("%q: %v", name, err)
		}
	}
	if _, err := e.Revert(ctx, admin, head+1, ""); err != nil {
		t.Fatal(err)
	}
	e.consistent()

	// Beim Umbenennen der Seite ziehen die Anhänge mit.
	if _, err := e.Rename(ctx, admin, id, "Quellen/Ada", "", true); err != nil {
		t.Fatal(err)
	}
	e.consistent()
	if e.onDisk("Quellen/Ada.dateien/karte.txt") != "zwei" || e.onDisk("Ada.dateien/karte.txt") != "(fehlt)" {
		t.Error("Anhänge nicht mit umgezogen")
	}
	if !strings.HasPrefix(e.text("Andere"), "[x](Ada/karte.txt)") && !strings.HasPrefix(e.text("Andere"), "[x](Quellen/Ada/karte.txt)") {
		t.Error(e.text("Andere"))
	}
	e.shows("Andere", "/-/datei/1/karte.txt", true)

	// Löschen und zurücknehmen, dann eine alte Fassung zurückholen.
	c, err := e.DeleteFile(ctx, admin, ids[0], "")
	if err != nil {
		t.Fatal(err)
	}
	e.consistent()
	e.shows("Andere", "/-/datei/1/karte.txt", false)
	if _, err := e.Revert(ctx, admin, c.Nr, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.Restore(ctx, admin, ids[0], e.Versions.History(ids[0])[0], ""); err != nil {
		t.Fatal(err)
	}
	if e.onDisk("Quellen/Ada.dateien/karte.txt") != "eins" {
		t.Error("alte Fassung nicht zurück")
	}
	e.consistent()

	// Rechte.
	if _, err := e.DeleteFile(ctx, Author{Name: "x"}, ids[0], ""); err != ErrUpload {
		t.Error(err)
	}
	sys := e.save("_wiki/Hilfe", "x")
	if _, err := e.Attach(ctx, Author{Name: "x", Upload: true}, "_wiki/hilfe", []Upload{e.upload("a.txt", "a")}, "", true); err != ErrSystemPage {
		t.Error(sys, err)
	}
	// Nach einem Neustart stimmt alles, und niemand kann Anhänge als Seite ändern.
	e.reopen(nil)
	e.consistent()
	if _, c, err := e.Save(ctx, admin, SaveRequest{ID: ids[0], Base: e.Versions.Head(), Text: "x"}); err == nil && c == nil {
		t.Error("Anhang als Seite gespeichert")
	}
	if _, err := e.Delete(ctx, admin, ids[0], "", false, false); !isUserError(err) {
		t.Error(err)
	}
	if n, err := e.Versions.Verify(); err != nil || n == 0 {
		t.Error(n, err)
	}
}

func TestAttachmentsOfMissingPages(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	e.save("Andere", "[x](Neu/a.txt)")
	e.attach("Neu", "a.txt", "eins")
	e.attach("neu", "b.txt", "zwei")
	if len(e.Attachments("Neu")) != 2 || e.onDisk("Neu.dateien/a.txt") != "eins" {
		t.Fatal(e.Attachments("Neu"))
	}
	e.shows("Andere", "/-/datei/", true)
	id := e.save("Neu", "[x](a.txt)")
	e.shows("Neu", "/-/datei/", true)
	if len(e.Attachments("Neu")) != 2 {
		t.Error("die Seite kennt ihre Anhänge nicht")
	}
	e.consistent()

	// Seite löschen, Anhänge behalten: Sie warten auf eine neue Seite.
	if _, err := e.Delete(ctx, admin, id, "", true, false); err != nil {
		t.Fatal(err)
	}
	e.consistent()
	if len(e.Attachments("Neu")) != 2 {
		t.Error("Anhänge verloren")
	}
	other := e.save("B", "b")
	if _, err := e.Rename(ctx, admin, other, "Neu", "", false); !isUserError(err) {
		t.Error("Name mit fremden Anhängen vergeben", err)
	}
	if again := e.save("Neu", "wieder"); again != id || len(e.Attachments("Neu")) != 2 {
		t.Error("nicht wieder verbunden")
	}
	c, err := e.Delete(ctx, admin, id, "", true, true)
	if err != nil || len(c.Files) != 3 || e.onDisk("Neu.dateien/a.txt") != "(fehlt)" {
		t.Fatal(c, err)
	}
	if _, err := e.Revert(ctx, admin, c.Nr, ""); err != nil {
		t.Fatal(err)
	}
	if e.onDisk("Neu.dateien/a.txt") != "eins" {
		t.Error("Anhang nicht zurück")
	}
	e.consistent()
}

func TestAttachmentsChangedOutside(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	put := func(rel, text string) {
		t.Helper()
		full := filepath.Join(e.dir, "seiten", filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	all := func() (out []string) {
		if err := e.copy.scan(e.Versions); err != nil {
			t.Fatal(err)
		}
		e.findDeviations()
		for _, d := range e.Deviations() {
			out = append(out, d.Token())
		}
		return out
	}
	e.save("A", "a")
	ids := e.attach("A", "x.txt", "eins", "y.txt", "zwei")
	put("A.dateien/x.txt", "außen")
	put("A.dateien/notiz.md", "keine Seite")
	put("N.md", "neu")
	put("N.dateien/n.txt", "neu")
	put("Nirgends.dateien/n.txt", "neu")
	list := all()
	if len(list) != 5 {
		t.Fatalf("%+v", e.Deviations())
	}
	// Das Wiki überschreibt Fremdes nicht.
	if err := e.Replace(ctx, admin, ids[0], e.upload("", "drei"), ""); err != nil {
		t.Fatal(err)
	}
	if e.onDisk("A.dateien/x.txt") != "außen" {
		t.Error("fremde Änderung überschrieben")
	}
	if err := e.Adopt(ctx, admin, all(), ""); !isUserError(err) {
		t.Error("Anhang ohne Seite übernommen", err)
	}
	if err := os.RemoveAll(filepath.Join(e.dir, "seiten", "Nirgends.dateien")); err != nil {
		t.Fatal(err)
	}
	if err := e.Adopt(ctx, admin, all(), ""); err != nil {
		t.Fatal(err)
	}
	e.consistent()
	if len(e.Attachments("A")) != 3 || len(e.Attachments("N")) != 1 || e.Versions.History(ids[0])[2] != e.Versions.Head() {
		t.Error("nicht übernommen")
	}
	// Umbenannt und gelöscht außerhalb.
	if err := os.Rename(filepath.Join(e.dir, "seiten", "A.dateien", "y.txt"), filepath.Join(e.dir, "seiten", "A.dateien", "z.txt")); err != nil {
		t.Fatal(err)
	}
	if err := e.Adopt(ctx, admin, all(), ""); err != nil {
		t.Fatal(err)
	}
	if f, _ := e.Versions.FindAttachment(1, "z.txt"); f.ID != ids[1] {
		t.Error("Umbenennung nicht erkannt")
	}
	put("A.dateien/z.txt", "falsch")
	if err := e.Discard(all()); err != nil {
		t.Fatal(err)
	}
	e.consistent()
	if e.onDisk("A.dateien/z.txt") != "zwei" {
		t.Error("nicht verworfen")
	}
}

func TestImportWithAttachments(t *testing.T) {
	e := newEnv(t)
	_ = e.Close()
	if err := os.RemoveAll(filepath.Join(e.dir, "versionen")); err != nil {
		t.Fatal(err)
	}
	e.write("S/A", "![b](b.txt)")
	_ = os.MkdirAll(filepath.Join(e.dir, "seiten", "S", "A.dateien"), 0o755)
	_ = os.WriteFile(filepath.Join(e.dir, "seiten", "S", "A.dateien", "b.txt"), []byte("b"), 0o600)
	e.Service = nil
	e.reopen(nil)
	e.consistent()
	if len(e.Attachments("S/A")) != 1 || e.Versions.Head() != 2 {
		t.Error("Anhang nicht übernommen")
	}
}

func TestPageIndexFollowsPages(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	e.save("S", "{{PageIndex überschriften}}")
	e.shows("S", "Keine passenden", true)
	id := e.save("S/Eins", "## Kopf")
	e.shows("S", "Kopf</a>", true)
	e.save("S/Eins", "## Neuer Kopf")
	e.shows("S", "Neuer Kopf</a>", true)
	if _, err := e.Rename(ctx, admin, id, "S/T/Zwei", "", false); err != nil {
		t.Fatal(err)
	}
	e.shows("S", `/S/T/Zwei">Zwei`, true)
	if _, err := e.Delete(ctx, admin, id, "", false, false); err != nil {
		t.Fatal(err)
	}
	e.shows("S", "Keine passenden", true)
}

func picture(t *testing.T, w, h int, encode func(*bytes.Buffer, image.Image)) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{uint8(255 * x / w), 0, 0, 255})
		}
	}
	var b bytes.Buffer
	encode(&b, img)
	return b.String()
}

func TestThumbnails(t *testing.T) {
	e := newEnv(t)
	asPNG := picture(t, 400, 200, func(b *bytes.Buffer, i image.Image) { _ = png.Encode(b, i) })
	asJPEG := picture(t, 400, 200, func(b *bytes.Buffer, i image.Image) { _ = jpeg.Encode(b, i, nil) })
	// Eine Kamera, die auf der Seite lag: Orientierung 6.
	exif := []byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
	turned := asJPEG[:2] + "\xff\xe1" + string(binary.BigEndian.AppendUint16(nil, uint16(len(exif)+2))) + string(exif) + asJPEG[2:]
	e.save("A", "![|100](a.png) ![|100](c.jpg)")
	e.attach("A", "a.png", asPNG, "b.jpg", asJPEG, "c.jpg", turned, "kaputt.png", "kein Bild")
	e.shows("A", `width="100" height="50"`, true)
	e.shows("A", `width="100" height="200"`, true)
	for _, c := range []struct {
		name          string
		width, height int
	}{{"a.png", 120, 60}, {"b.jpg", 120, 60}, {"c.jpg", 120, 240}} {
		f, _ := e.Versions.FindAttachment(1, c.name)
		r, err := e.Thumb(f.Hash, c.name, 101)
		if err != nil {
			t.Fatal(c.name, err)
		}
		img, kind, err := image.Decode(r)
		_ = r.Close()
		if err != nil || img.Bounds().Dx() != c.width || img.Bounds().Dy() != c.height || kind != "jpeg" {
			t.Error(c.name, img.Bounds(), kind, err)
			continue
		}
		// Rot nimmt nach rechts zu, beim gedrehten Bild nach unten.
		first, _, _, _ := img.At(5, 5).RGBA()
		last, _, _, _ := img.At(c.width-5, c.height-5).RGBA()
		side, _, _, _ := img.At(c.width-5, 5).RGBA()
		if first > last || (side > last/2) == (c.name == "c.jpg") {
			t.Error(c.name, "falsch gedreht", first>>8, side>>8, last>>8)
		}
	}
	for _, name := range []string{"a.png", "kaputt.png"} {
		f, _ := e.Versions.FindAttachment(1, name)
		if _, err := e.Thumb(f.Hash, name, 400); err != ErrNoThumb {
			t.Error(name, err)
		}
	}
}
