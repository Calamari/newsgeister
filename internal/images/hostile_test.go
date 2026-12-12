package images

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"io"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// decodes counts the decodes Process starts, by media type, and lets a
// test put a decoder of its own in place of one.
type decodes struct {
	mu sync.Mutex
	n  map[string]int
}

func countDecodes(t *testing.T) *decodes {
	t.Helper()
	d := &decodes{n: map[string]int{}}
	saved := map[string]format{}
	for kind, f := range formats {
		saved[kind] = f
		decode := f.decode
		formats[kind] = format{config: f.config, decode: func(r io.Reader) (image.Image, error) {
			d.mu.Lock()
			d.n[kind]++
			d.mu.Unlock()
			return decode(r)
		}}
	}
	t.Cleanup(func() {
		for kind, f := range saved {
			formats[kind] = f
		}
	})

	return d
}

func (d *decodes) total() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, c := range d.n {
		n += c
	}

	return n
}

// replaceDecoder puts decode in place of kind's decoder for the test.
func replaceDecoder(t *testing.T, kind string, decode func(io.Reader) (image.Image, error)) {
	t.Helper()
	saved := formats[kind]
	formats[kind] = format{config: saved.config, decode: decode}
	t.Cleanup(func() { formats[kind] = saved })
}

// jpegHeaders is the start of a JPEG: its frame header (progressive or
// baseline, with the given sampling of each component) and scans start
// of scan segments, each with a byte of entropy-coded data. That is all a
// decoder reads before it allocates for the whole picture.
func jpegHeaders(progressive bool, w, h int, sampling []byte, scans int) []byte {
	var b bytes.Buffer
	b.Write([]byte{0xFF, 0xD8})
	sof := byte(0xC0)
	if progressive {
		sof = 0xC2
	}
	frame := []byte{8, byte(h >> 8), byte(h), byte(w >> 8), byte(w), byte(len(sampling))}
	for i, s := range sampling {
		frame = append(frame, byte(i+1), s, 0)
	}
	segment := func(marker byte, body []byte) {
		b.Write([]byte{0xFF, marker})
		_ = binary.Write(&b, binary.BigEndian, uint16(len(body)+2))
		b.Write(body)
	}
	if len(sampling) == 4 {
		// Adobe APP14: a four-component JPEG is CMYK or YCCK.
		segment(0xEE, []byte("Adobe\x00\x64\x00\x00\x00\x00\x02"))
	}
	segment(sof, frame)
	for range scans {
		segment(0xDA, []byte{1, 1, 0, 0, 63, 0})
		b.Write([]byte{0x12, 0xFF, 0x00, 0x34})
	}
	b.Write([]byte{0xFF, 0xD9})

	return b.Bytes()
}

// pngHeaderOf is pngHeader with a depth, a colour type and interlacing.
func pngHeaderOf(w, h uint32, depth, colour byte, interlaced bool) []byte {
	data := pngHeader(w, h)
	data[24], data[25] = depth, colour
	if interlaced {
		data[28] = 1
	}
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))

	return data
}

// losslessWebP is the header of a lossless (VP8L) WebP of w×h pixels.
func losslessWebP(w, h int) []byte {
	bits := uint32(w-1) | uint32(h-1)<<14
	chunk := []byte{0x2F, byte(bits), byte(bits >> 8), byte(bits >> 16), byte(bits >> 24), 0, 0, 0}
	var b bytes.Buffer
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(4+8+len(chunk)))
	b.WriteString("WEBPVP8L")
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(chunk)))
	b.Write(chunk)

	return b.Bytes()
}

// gifHeader is the start of a GIF whose logical screen is w×h.
func gifHeader(w, h int) []byte {
	return []byte{'G', 'I', 'F', '8', '9', 'a', byte(w), byte(w >> 8), byte(h), byte(h >> 8), 0, 0, 0, ';'}
}

// Each kind of hostile picture is refused from its headers, before a
// decoder allocates anything for it.
func TestHostilePicturesAreRefusedBeforeTheyAreDecoded(t *testing.T) {
	d := countDecodes(t)
	s420 := []byte{0x22, 0x11, 0x11}
	s444 := []byte{0x11, 0x11, 0x11}
	for _, tc := range []struct {
		name string
		data []byte
		want error
	}{
		{"over the pixel limit", jpegHeaders(false, 5000, 3300, s420, 1), ErrPixels},
		{"a GIF over the pixel limit", gifHeader(5000, 3300), ErrPixels},
		{"more than 64 scans", jpegHeaders(true, 800, 600, s420, 65), ErrScans},
		{"a progressive JPEG over the dense limit", jpegHeaders(true, 4000, 3000, s420, 10), ErrPixels},
		{"a CMYK JPEG over the dense limit", jpegHeaders(false, 4000, 3000, []byte{0x11, 0x11, 0x11, 0x11}, 1), ErrPixels},
		{"progressive 4:4:4 coefficients", jpegHeaders(true, 3000, 2600, s444, 10), ErrMemory},
		{"a progressive CMYK JPEG", jpegHeaders(true, 2400, 2000, []byte{0x11, 0x11, 0x11, 0x11}, 10), ErrMemory},
		{"a 16-bit PNG", pngHeaderOf(3600, 3600, 16, 6, false), ErrMemory},
		{"an interlaced PNG", pngHeaderOf(4160, 3120, 8, 6, true), ErrMemory},
		{"a lossless WebP", losslessWebP(5000, 3200), ErrMemory},
	} {
		_, err := Process(context.Background(), tc.data, DefaultLimits())
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}
	if n := d.total(); n != 0 {
		t.Errorf("%d hostile pictures were decoded", n)
	}

	// Their ordinary kin at a size news pictures have are let through to
	// the decoder (here a stub: the headers have no pixels).
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"a progressive 4:2:0 JPEG of 10 MP", jpegHeaders(true, 4000, 2500, s420, 10)},
		{"a baseline JPEG of 16 MP", jpegHeaders(false, 5000, 3200, s420, 1)},
		{"an 8-bit PNG of 16 MP", pngHeaderOf(5000, 3200, 8, 6, false)},
		{"a lossless WebP of 11 MP", losslessWebP(3800, 2900)},
	} {
		before := d.total()
		_, err := Process(context.Background(), tc.data, DefaultLimits())
		if d.total() != before+1 || errors.Is(err, ErrMemory) || errors.Is(err, ErrPixels) {
			t.Errorf("%s: not decoded (%v)", tc.name, err)
		}
	}
}

func TestTheEstimateGrowsWithWhatTheDecoderKeeps(t *testing.T) {
	estimate := func(data []byte, w, h int) int64 {
		kind := Sniff(data)
		s, err := inspect(kind, data, w, h, 64)
		if err != nil {
			t.Fatal(err)
		}
		return s.estimate(len(data))
	}
	baseline := estimate(jpegHeaders(false, 2000, 1000, []byte{0x22, 0x11, 0x11}, 1), 2000, 1000)
	progressive := estimate(jpegHeaders(true, 2000, 1000, []byte{0x22, 0x11, 0x11}, 1), 2000, 1000)
	full := estimate(jpegHeaders(true, 2000, 1000, []byte{0x11, 0x11, 0x11}, 1), 2000, 1000)
	cmyk := estimate(jpegHeaders(true, 2000, 1000, []byte{0x11, 0x11, 0x11, 0x11}, 1), 2000, 1000)
	if baseline >= progressive || progressive >= full || full >= cmyk {
		t.Errorf("baseline %d, progressive %d, 4:4:4 %d, CMYK %d", baseline, progressive, full, cmyk)
	}
	png8 := estimate(pngHeaderOf(2000, 1000, 8, 6, false), 2000, 1000)
	png16 := estimate(pngHeaderOf(2000, 1000, 16, 6, false), 2000, 1000)
	interlaced := estimate(pngHeaderOf(2000, 1000, 16, 6, true), 2000, 1000)
	if png8 >= png16 || png16 >= interlaced {
		t.Errorf("PNG 8-bit %d, 16-bit %d, interlaced %d", png8, png16, interlaced)
	}
}

// A decode that runs over its time keeps its slot until it has really
// ended: no new decode starts meanwhile, and the goroutines don't pile up.
func TestATimedOutDecodeHoldsItsSlotUntilItEnds(t *testing.T) {
	release := make(chan struct{})
	var running, most, started atomic.Int32
	replaceDecoder(t, "image/png", func(r io.Reader) (image.Image, error) {
		started.Add(1)
		n := running.Add(1)
		for {
			m := most.Load()
			if n <= m || most.CompareAndSwap(m, n) {
				break
			}
		}
		<-release // a step that can't be cut short
		running.Add(-1)
		return picture(800, 600), nil
	})
	limits := DefaultLimits()
	limits.DecodeTimeout = 20 * time.Millisecond
	limits.SlotWait = 50 * time.Millisecond
	p := NewProcessor(limits, 2)
	data := encoded(t, "png", picture(800, 600))
	goroutines := runtime.NumGoroutine()

	for range 2 {
		if _, err := p.Process(context.Background(), data); !errors.Is(err, ErrTimeout) {
			t.Fatalf("err = %v, want a timeout", err)
		}
	}
	if p.InFlight() != 2 {
		t.Fatalf("%d decodes in flight after two timeouts, want both still holding their slots", p.InFlight())
	}
	// Both slots are taken by decodes that are still running: the next
	// picture waits, then gives up without starting a third.
	if _, err := p.Process(context.Background(), data); !errors.Is(err, ErrBusy) || Reason(err) != "busy" {
		t.Fatalf("err = %v, want busy", err)
	}
	if started.Load() != 2 {
		t.Fatalf("%d decodes started, want 2", started.Load())
	}

	close(release)
	waitFor(t, func() bool { return p.InFlight() == 0 && runtime.NumGoroutine() <= goroutines })
	p.Limits.DecodeTimeout = time.Minute
	if _, err := p.Process(context.Background(), data); err != nil {
		t.Fatalf("after the slow decodes ended: %v", err)
	}
	if most.Load() > 2 {
		t.Errorf("%d decodes ran at once on 2 slots", most.Load())
	}
}

// Many pictures at once, some timing out: never more decodes than slots.
func TestDecodesNeverOutnumberTheSlots(t *testing.T) {
	var running, most atomic.Int32
	replaceDecoder(t, "image/png", func(r io.Reader) (image.Image, error) {
		n := running.Add(1)
		for {
			m := most.Load()
			if n <= m || most.CompareAndSwap(m, n) {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
		running.Add(-1)
		return picture(800, 600), nil
	})
	limits := DefaultLimits()
	limits.DecodeTimeout = 5 * time.Millisecond
	p := NewProcessor(limits, 2)
	data := encoded(t, "png", picture(800, 600))
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() { _, _ = p.Process(context.Background(), data) })
	}
	wg.Wait()
	waitFor(t, func() bool { return p.InFlight() == 0 })
	if most.Load() > 2 {
		t.Errorf("%d decodes ran at once on 2 slots", most.Load())
	}
}

// A real decode stops at its next read once its time is up.
func TestATimedOutDecodeStopsReading(t *testing.T) {
	limits := DefaultLimits()
	limits.DecodeTimeout = time.Millisecond
	p := NewProcessor(limits, 1)
	data := encoded(t, "png", picture(3000, 2000))
	if _, err := p.Process(context.Background(), data); !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v", err)
	}
	waitFor(t, func() bool { return p.InFlight() == 0 })
}

func waitFor(t *testing.T, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
