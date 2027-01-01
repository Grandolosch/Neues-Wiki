package web

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"mime/multipart"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/Grandolosch/Neues-Wiki/internal/accounts"
)

// send schickt ein Formular mit Dateien: Name und Inhalt im Wechsel.
func (s *site) send(path string, fields string, files ...string) *httptest.ResponseRecorder {
	s.t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	if fields != "" {
		_ = w.WriteField(fields, "ja")
	}
	for i := 0; i < len(files); i += 2 {
		p, err := w.CreateFormFile("datei", files[i])
		if err != nil {
			s.t.Fatal(err)
		}
		_, _ = p.Write([]byte(files[i+1]))
	}
	_ = w.Close()
	r := httptest.NewRequest("POST", path, &b)
	r.Header.Set("Content-Type", w.FormDataContentType())
	if c := s.cookies[s.who]; c != "" {
		r.Header.Add("Cookie", c)
	}
	out := httptest.NewRecorder()
	s.h.ServeHTTP(out, r)
	return out
}

func TestFiles(t *testing.T) {
	s := newSite(t)
	page := strconv.FormatInt(s.save("Ada", "![x|60](bild.png)"), 10)
	var img bytes.Buffer
	_ = png.Encode(&img, image.NewNRGBA(image.Rect(0, 0, 300, 200)))

	w := s.send("/-/anhaenge/Ada", "ersetzen", "bild.png", img.String(), `C:\x\böse.html`, "<script>alert(1)</script>", "bild.svg", "<svg/>")
	if w.Code != 303 || w.Header().Get("Location") != "/-/anhaenge/Ada?hinweis=hochgeladen" {
		t.Fatal(w.Code, w.Body)
	}
	body := s.do("GET", "/-/anhaenge/Ada", "").Body.String()
	for _, want := range []string{"böse.html", "![bild](bild.png)", "300 × 200", "admin", "Angehängt:"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q fehlt in %s", want, body)
		}
	}
	get := func(path, kind, cache string) *httptest.ResponseRecorder {
		t.Helper()
		w := s.do("GET", path, "")
		if w.Code != 200 || w.Header().Get("Content-Type") != kind || w.Header().Get("Cache-Control") != cache {
			t.Errorf("%s: %d %v", path, w.Code, w.Header())
		}
		return w
	}
	const fresh, forever = "private, no-cache", "private, max-age=31536000, immutable"
	base := "/-/datei/" + page + "/"
	if w := get(base+"bild.png", "image/png", fresh); w.Body.Len() != img.Len() {
		t.Error("Bild verändert")
	}
	if w := get(base+"b%C3%B6se.html", "application/octet-stream", fresh); !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") {
		t.Error("HTML darf nicht im Browser laufen", w.Header())
	}
	if w := get(base+"bild.svg", "image/svg+xml", fresh); !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Error("SVG ohne Schutz", w.Header())
	}
	html := s.do("GET", "/Ada", "").Body.String()
	i := strings.Index(html, `srcset="/-/datei/`)
	if i < 0 {
		t.Fatal(html)
	}
	src := strings.ReplaceAll(strings.Fields(html[i+8:])[0], "&amp;", "&")
	small := get(src, "image/png", forever) // durchsichtig, deshalb PNG
	if c, _, err := image.DecodeConfig(small.Body); err != nil || c.Width != 80 {
		t.Error(c, err)
	}
	if w := s.do("GET", base+"bild.png", "", "Range", "bytes=0-3"); w.Code != 206 || w.Body.Len() != 4 {
		t.Error("kein Teilabruf", w.Code)
	}

	// Der Editor bekommt die Namen, unter denen die Dateien liegen.
	if w := s.send("/-/api/anhaenge/Ada", "", "bild.png", "anders"); !strings.Contains(w.Body.String(), `"name":"bild-2.png"`) {
		t.Error(w.Body)
	}
	if w := s.do("GET", "/-/api/anhaenge/Ada", ""); strings.Count(w.Body.String(), `"name"`) != 4 {
		t.Error(w.Body)
	}
	s.save("Ärzte/Ada B", "x")
	if w := s.do("GET", "/-/api/seiten?suche=ad", ""); strings.TrimSpace(w.Body.String()) != `["Ada","Ärzte/Ada B"]` {
		t.Error(w.Body)
	}

	// Ersetzen, umbenennen, alte Fassung holen, löschen, zurücknehmen.
	f, _ := s.svc.Versions.FindAttachment(1, "bild.png")
	at := "/-/anhang/" + strconv.FormatInt(f.ID, 10)
	if w := s.send(at, "", "egal.png", "neu"); w.Code != 303 {
		t.Fatal(w.Code, w.Body)
	}
	if w := s.do("POST", at, form("tun", "umbenennen", "name", "neu.png", "verweise", "ja")); w.Code != 303 {
		t.Fatal(w.Code, w.Body)
	}
	if text := s.do("GET", "/-/quelltext/Ada", "").Body.String(); !strings.Contains(text, "![x|60](neu.png)") {
		t.Error(text)
	}
	if w := s.do("POST", at, form("tun", "wiederherstellen", "nr", strconv.Itoa(f.Nr))); w.Code != 303 {
		t.Fatal(w.Code, w.Body)
	}
	if w := get(base+"neu.png", "image/png", fresh); w.Body.Len() != img.Len() {
		t.Error("alte Fassung nicht zurück")
	}
	head := strconv.Itoa(s.svc.Versions.Head())
	for _, path := range []string{at, "/-/aenderung/" + head, "/-/aenderungen", "/-/benutzer/1/bearbeitungen", "/-/fassung/" + strconv.FormatInt(f.ID, 10) + "/" + strconv.Itoa(f.Nr) + "/bild.png"} {
		if w := s.do("GET", path, ""); w.Code != 200 {
			t.Error(path, w.Code, w.Body)
		}
	}
	// Ansichten für Seiten zeigen keine Anhänge.
	for _, path := range []string{"/-/version/" + at[10:] + "/" + head, "/-/vergleich/" + at[10:] + "?von=2&bis=" + head, "/-/fassung/" + page + "/1/x"} {
		if w := s.do("GET", path, ""); w.Code != 404 {
			t.Error(path, w.Code)
		}
	}
	if w := s.do("GET", "/-/loeschen/Ada", ""); !strings.Contains(w.Body.String(), "4 Dateien") {
		t.Error(w.Body)
	}
	if w := s.do("POST", at, form("tun", "loeschen")); w.Code != 303 {
		t.Fatal(w.Code, w.Body)
	}
	if w := s.do("GET", at, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "gelöscht") {
		t.Error(w.Code)
	}
	if w := s.do("GET", base+"neu.png", ""); w.Code != 404 {
		t.Error(w.Code)
	}
}

func TestFileLimitsAndRights(t *testing.T) {
	s := newSite(t)
	s.srv.cfg().MaxUploadMB = 1 // gilt für die Meldung, die Grenze selbst setzt der Dienst
	s.save("Ada", "x")
	s.save("_wiki/Impressum", "x")
	count := func(page string) int { return len(s.svc.Attachments(page)) }
	for level, who := range roles {
		s.who = who
		before := count("Ada")
		s.send("/-/anhaenge/Ada", "", "a.txt", who)
		if got := count("Ada") > before; got != (level >= 2) {
			t.Errorf("hochladen als %q: %t", who, got)
		}
		before = count("_wiki/Impressum")
		s.send("/-/anhaenge/_wiki/Impressum", "", "a.txt", who)
		if got := count("_wiki/Impressum") > before; got != (level >= 3) {
			t.Errorf("hochladen an Systemseite als %q: %t", who, got)
		}
	}
	set := s.users.Settings()
	set.Upload, set.Read = accounts.Admin, accounts.Registered
	if err := s.users.SetSettings(context.Background(), set); err != nil {
		t.Fatal(err)
	}
	s.who = "frei"
	if w := s.send("/-/api/anhaenge/Ada", "", "b.txt", "b"); w.Code != 403 {
		t.Error("trotz eigener Stufe hochgeladen", w.Code)
	}
	// Eine Änderung an Anhängen zurücknehmen braucht dasselbe Recht.
	head := s.svc.Versions.Head()
	if s.do("POST", "/-/aenderung/"+strconv.Itoa(head), ""); s.svc.Versions.Head() != head {
		t.Error("Anhang ohne Recht zurückgenommen")
	}
	s.who = ""
	ada, _ := s.svc.Versions.Find("Ada")
	imprint, _ := s.svc.Versions.Find("_wiki/Impressum")
	if w := s.do("GET", "/-/datei/"+strconv.FormatInt(ada.ID, 10)+"/a.txt", ""); !denied(w) {
		t.Error("Anhang ohne Leserecht", w.Code)
	}
	if w := s.do("GET", "/-/datei/"+strconv.FormatInt(imprint.ID, 10)+"/a.txt", ""); w.Code != 200 {
		t.Error("Anhang im Impressum nicht sichtbar", w.Code)
	}
}
