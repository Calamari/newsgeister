package images

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/gen2brain/vpx/webp"
	xwebp "golang.org/x/image/webp"
)

func picture(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x * 255 / w), uint8(y * 255 / h), 90, 255})
		}
	}

	return img
}

func encoded(t *testing.T, kind string, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	var err error
	switch kind {
	case "jpeg":
		err = jpeg.Encode(&buf, img, nil)
	case "png":
		err = png.Encode(&buf, img)
	case "gif":
		err = gif.Encode(&buf, img, nil)
	case "webp":
		err = webp.Encode(&buf, img)
	}
	if err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

func TestEachFormatBecomesWebPInTheStoredWidths(t *testing.T) {
	for _, kind := range []string{"jpeg", "png", "gif", "webp"} {
		p, err := Process(context.Background(), encoded(t, kind, picture(1200, 675)), DefaultLimits())
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if p.Source != "image/"+kind || p.Width != 1200 || p.Height != 675 || len(p.Key) != 32 {
			t.Errorf("%s: %+v", kind, p)
		}
		if got := p.Widths(); len(got) != 2 || got[0] != 480 || got[1] != 960 {
			t.Errorf("%s: widths %v", kind, got)
		}
		for _, v := range p.Variants {
			if Sniff(v.Data) != "image/webp" {
				t.Errorf("%s: a variant is %s", kind, Sniff(v.Data))
			}
			cfg, err := xwebp.DecodeConfig(bytes.NewReader(v.Data))
			if err != nil || cfg.Width != v.Width || cfg.Height != v.Height || v.Height != v.Width*675/1200 {
				t.Errorf("%s: variant %d×%d decodes as %+v, %v", kind, v.Width, v.Height, cfg, err)
			}
		}
	}
}

func TestANarrowPictureIsNotScaledUp(t *testing.T) {
	p, err := Process(context.Background(), encoded(t, "png", picture(600, 400)), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Widths(); len(got) != 2 || got[0] != 480 || got[1] != 600 {
		t.Errorf("widths %v, want 480 and its own 600", got)
	}
	if p.Variants[0].Slot != 480 || p.Variants[1].Slot != 960 {
		t.Errorf("the 600 px variant is stored as %d, want in the 960 slot", p.Variants[1].Slot)
	}
	p, err = Process(context.Background(), encoded(t, "png", picture(560, 400)), DefaultLimits())
	if got := p.Widths(); err != nil || len(got) != 1 || got[0] != 480 {
		t.Errorf("a 560 px picture: widths %v, %v, want 480 only", got, err)
	}
	p, err = Process(context.Background(), encoded(t, "png", picture(320, 200)), DefaultLimits())
	if err != nil || len(p.Variants) != 1 || p.Variants[0].Width != 320 {
		t.Errorf("a 320 px picture: %+v, %v", p.Widths(), err)
	}
}

func TestTheSamePictureGetsTheSameKey(t *testing.T) {
	data := encoded(t, "jpeg", picture(1000, 600))
	a, errA := Process(context.Background(), data, DefaultLimits())
	b, errB := Process(context.Background(), data, DefaultLimits())
	c, errC := Process(context.Background(), encoded(t, "jpeg", picture(1000, 601)), DefaultLimits())
	if errors.Join(errA, errB, errC) != nil || a.Key != b.Key || a.Key == c.Key {
		t.Errorf("keys %s %s %s", a.Key, b.Key, c.Key)
	}
}

func TestPicturesThatCantBeUsed(t *testing.T) {
	limits := DefaultLimits()
	for _, tc := range []struct {
		name string
		data []byte
		want error
	}{
		{"html", []byte("<!doctype html><html><body>Forbidden</body></html>"), ErrType},
		{"svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="900" height="500"></svg>`), ErrType},
		{"avif", append([]byte{0, 0, 0, 0x1c}, []byte("ftypavif\x00\x00\x00\x00avifmif1miaf")...), ErrType},
		{"icon", encoded(t, "png", picture(64, 64)), ErrTooSmall},
		{"banner too low", encoded(t, "png", picture(900, 60)), ErrTooSmall},
		{"bomb", pngHeader(100_000, 100_000), ErrPixels},
		{"broken jpeg", encoded(t, "jpeg", picture(800, 600))[:300], ErrDecode},
	} {
		_, err := Process(context.Background(), tc.data, limits)
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}
}

// pngHeader is the start of a PNG that declares w×h pixels: what
// DecodeConfig reads, and all a decompression bomb needs to be caught.
func pngHeader(w, h uint32) []byte {
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 6
	chunk := append([]byte("IHDR"), ihdr...)
	_ = binary.Write(&b, binary.BigEndian, uint32(13))
	b.Write(chunk)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))

	return b.Bytes()
}

func TestDecodingHasATimeout(t *testing.T) {
	limits := DefaultLimits()
	limits.DecodeTimeout = time.Nanosecond
	_, err := Process(context.Background(), encoded(t, "png", picture(2000, 1200)), limits)
	if !errors.Is(err, ErrTimeout) || Reason(err) != "timeout" {
		t.Errorf("err = %v", err)
	}
}

func TestExtremeShapesAreCut(t *testing.T) {
	p, err := Process(context.Background(), encoded(t, "png", picture(600, 3000)), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if v := p.Variants[0]; v.Width != 480 || v.Height != 960 {
		t.Errorf("a long infographic became %d×%d, want 480×960", v.Width, v.Height)
	}
}

// exifJPEG is a JPEG with an EXIF segment that says orientation o and
// carries a GPS position.
func exifJPEG(t *testing.T, img image.Image, o uint16) []byte {
	t.Helper()
	data := encoded(t, "jpeg", img)
	var tiff bytes.Buffer
	tiff.WriteString("MM\x00\x2a")
	_ = binary.Write(&tiff, binary.BigEndian, uint32(8))
	_ = binary.Write(&tiff, binary.BigEndian, uint16(2))
	// Orientation, SHORT, 1 value.
	_ = binary.Write(&tiff, binary.BigEndian, []uint16{0x0112, 3})
	_ = binary.Write(&tiff, binary.BigEndian, uint32(1))
	_ = binary.Write(&tiff, binary.BigEndian, []uint16{o, 0})
	// GPSInfo pointer, LONG.
	_ = binary.Write(&tiff, binary.BigEndian, []uint16{0x8825, 4})
	_ = binary.Write(&tiff, binary.BigEndian, []uint32{1, 0})
	_ = binary.Write(&tiff, binary.BigEndian, uint32(0))
	tiff.WriteString("GPS 52.5200 N 13.4050 E")
	segment := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	app1 := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(app1[2:], uint16(len(segment)+2))
	out := append([]byte{}, data[:2]...)
	out = append(out, app1...)
	out = append(out, segment...)

	return append(out, data[2:]...)
}

func TestPhotosAreTurnedByTheirEXIFAndKeepNoMetadata(t *testing.T) {
	data := exifJPEG(t, picture(1000, 600), 6)
	if o := jpegOrientation(data); o != 6 {
		t.Fatalf("orientation %d, want 6", o)
	}
	p, err := Process(context.Background(), data, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	// Turned a quarter: 600×1000, so 480×800.
	if v := p.Variants[0]; p.Width != 600 || p.Height != 1000 || v.Width != 480 || v.Height != 800 {
		t.Errorf("source %d×%d, variant %d×%d", p.Width, p.Height, v.Width, v.Height)
	}
	for _, v := range p.Variants {
		if bytes.Contains(v.Data, []byte("Exif")) || bytes.Contains(v.Data, []byte("GPS")) ||
			bytes.Contains(v.Data, []byte("EXIF")) || bytes.Contains(v.Data, []byte("XMP")) {
			t.Error("a variant kept metadata")
		}
	}
}

func TestOrientMovesEachCorner(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 3, 2))
	red := color.RGBA{255, 0, 0, 255}
	src.Set(0, 0, red)
	for o, want := range map[int]image.Point{1: {0, 0}, 2: {2, 0}, 3: {2, 1}, 4: {0, 1}, 5: {0, 0}, 6: {1, 0}, 7: {1, 2}, 8: {0, 2}} {
		out := orient(src, o)
		if got := out.At(want.X, want.Y); got != red {
			t.Errorf("orientation %d: the top left corner isn't at %v", o, want)
		}
	}
}

func TestNamesAndPaths(t *testing.T) {
	key := strings.Repeat("ab", 16)
	if p, ok := PathOf(key + "-480.webp"); !ok || p != "images/ab/"+key+"-480.webp" {
		t.Errorf("PathOf = %q, %v", p, ok)
	}
	for _, bad := range []string{"../etc/passwd", key + "-480.jpg", key + ".webp", strings.ToUpper(key) + "-480.webp", key + "-480.webp/x",
		key + "-0960.webp", key + "-0480.webp", key + "-481.webp", key + "-600.webp", key + "-96.webp"} {
		if _, ok := PathOf(bad); ok {
			t.Errorf("PathOf(%q) took it", bad)
		}
	}
	if URL(key, 960) != "/img/"+key+"-960.webp" {
		t.Error(URL(key, 960))
	}
	if k, ok := KeyOf(Path(key, 960)); !ok || k != key {
		t.Errorf("KeyOf = %q, %v", k, ok)
	}
	for _, bad := range []string{"images/cd/" + key + "-960.webp", "images/ab/" + key + "-600.webp", "raw/" + key + "-480.webp", key + "-480.webp"} {
		if _, ok := KeyOf(bad); ok {
			t.Errorf("KeyOf(%q) took it", bad)
		}
	}
}
