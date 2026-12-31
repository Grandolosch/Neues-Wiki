package wiki

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	_ "image/gif" // zum Lesen
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	scale "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // zum Lesen

	"github.com/Grandolosch/Neues-Wiki/internal/markup"
	"github.com/Grandolosch/Neues-Wiki/internal/versions"
)

// Größere Bilder würden beim Verkleinern zu viel Speicher brauchen.
const maxPixels = 60_000_000

// thumbs erzeugt verkleinerte Bilder und hebt sie auf. Der Ordner lässt sich
// jederzeit löschen.
type thumbs struct {
	dir   string
	sizes sync.Map      // Prüfsumme -> image.Point
	turns chan struct{} // so viele Bilder gleichzeitig
}

func newThumbs(dir string) *thumbs { return &thumbs{dir: dir, turns: make(chan struct{}, 2)} }

// dimensions liest die Maße eines Bilds so, wie es angezeigt wird. Sie sind 0,
// wenn sich das Bild nicht verkleinern lässt.
func (t *thumbs) dimensions(store *versions.Store, hash, name string) (width, height int) {
	if class, _ := markup.TypeOf(name); class != markup.Image || markup.Ext(name) == "svg" || markup.Ext(name) == "avif" {
		return 0, 0
	}
	if v, ok := t.sizes.Load(hash); ok {
		p := v.(image.Point)
		return p.X, p.Y
	}
	var size image.Point
	if f, err := store.OpenRaw(hash); err == nil {
		defer f.Close()
		if c, _, err := image.DecodeConfig(f); err == nil && c.Width*c.Height <= maxPixels {
			size = image.Pt(c.Width, c.Height)
			if _, err := f.Seek(0, io.SeekStart); err == nil && orientation(f) >= 5 {
				size = image.Pt(size.Y, size.X)
			}
		}
	}
	t.sizes.Store(hash, size)
	return size.X, size.Y
}

// ErrNoThumb meldet, dass sich ein Bild nicht verkleinern lässt.
var ErrNoThumb = errors.New("kein verkleinerbares Bild")

// Thumb öffnet ein Bild in der gewünschten Breite. Es wird nie vergrößert.
func (s *Service) Thumb(hash, name string, width int) (*os.File, error) {
	return s.thumbs.open(s.Versions, hash, name, width)
}

func (t *thumbs) open(store *versions.Store, hash, name string, width int) (*os.File, error) {
	full, _ := t.dimensions(store, hash, name)
	width = max(40, min((width+39)/40*40, 2*1400))
	if full == 0 || width >= full {
		return nil, ErrNoThumb
	}
	base := filepath.Join(t.dir, hash[:2], hash+"-"+strconv.Itoa(width))
	if f, err := findThumb(base); err == nil {
		return f, nil
	}
	t.turns <- struct{}{}
	defer func() { <-t.turns }()
	if f, err := findThumb(base); err == nil { // inzwischen von jemand anderem erzeugt
		return f, nil
	}
	raw, err := store.OpenRaw(hash)
	if err != nil {
		return nil, err
	}
	defer raw.Close()
	src, _, err := image.Decode(raw)
	if err != nil {
		return nil, ErrNoThumb
	}
	turn := 1
	if _, err := raw.Seek(0, io.SeekStart); err == nil {
		turn = orientation(raw)
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if turn >= 5 { // liegt auf der Seite, deshalb zählt hier die Höhe
		w, h = max(1, w*width/h), width
	} else {
		w, h = width, max(1, h*width/w)
	}
	small := image.NewNRGBA(image.Rect(0, 0, w, h))
	scale.BiLinear.Scale(small, small.Bounds(), src, b, draw.Src, nil)
	small = rotate(small, turn)

	var out bytes.Buffer
	ext := ".jpg"
	if small.Opaque() {
		err = jpeg.Encode(&out, small, &jpeg.Options{Quality: 82})
	} else {
		ext = ".png"
		err = png.Encode(&out, small)
	}
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(base), 0o755); err != nil {
		return nil, err
	}
	if err := versions.WriteFile(base+ext, out.Bytes(), nil); err != nil {
		return nil, err
	}
	return os.Open(base + ext)
}

func findThumb(base string) (*os.File, error) {
	f, err := os.Open(base + ".jpg")
	if err != nil {
		f, err = os.Open(base + ".png")
	}
	return f, err
}

// orientation liest aus einem JPEG, wie die Kamera gehalten wurde. 1 heißt
// aufrecht, 5 bis 8 heißt um 90 Grad gedreht.
func orientation(r io.Reader) int {
	head := make([]byte, 128<<10) // die Angabe steht immer weit vorn
	n, _ := io.ReadFull(r, head)
	head = head[:n]
	if len(head) < 4 || head[0] != 0xff || head[1] != 0xd8 {
		return 1
	}
	for at := 2; at+4 <= len(head) && head[at] == 0xff; {
		size := int(binary.BigEndian.Uint16(head[at+2:]))
		if head[at+1] == 0xda || size < 2 || at+2+size > len(head) {
			return 1
		}
		if part := head[at+4 : at+2+size]; head[at+1] == 0xe1 && bytes.HasPrefix(part, []byte("Exif\x00\x00")) {
			return exifOrientation(part[6:])
		}
		at += 2 + size
	}
	return 1
}

func exifOrientation(b []byte) int {
	if len(b) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if b[0] == 'I' {
		order = binary.LittleEndian
	}
	at := int64(order.Uint32(b[4:]))
	if at+2 > int64(len(b)) {
		return 1
	}
	count := int(order.Uint16(b[at:]))
	for i := range count {
		e := at + 2 + int64(i)*12
		if e+12 > int64(len(b)) {
			return 1
		}
		if order.Uint16(b[e:]) == 0x0112 {
			if v := int(order.Uint16(b[e+8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

func rotate(src *image.NRGBA, turn int) *image.NRGBA {
	if turn <= 1 || turn > 8 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	size := image.Rect(0, 0, w, h)
	if turn >= 5 {
		size = image.Rect(0, 0, h, w)
	}
	out := image.NewNRGBA(size)
	for y := range h {
		for x := range w {
			var a, b int
			switch turn {
			case 2:
				a, b = w-1-x, y
			case 3:
				a, b = w-1-x, h-1-y
			case 4:
				a, b = x, h-1-y
			case 5:
				a, b = y, x
			case 6:
				a, b = h-1-y, x
			case 7:
				a, b = h-1-y, w-1-x
			case 8:
				a, b = y, w-1-x
			}
			out.SetNRGBA(a, b, src.NRGBAAt(x, y))
		}
	}
	return out
}
