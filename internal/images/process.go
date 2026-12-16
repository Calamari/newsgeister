// Package images turns an article's picture (its og:image or feed
// enclosure) into the small pictures the stream shows from our own host:
// fetched once by the bot with the fetcher's rules, checked, decoded under
// limits, cut to a sane shape, scaled to a few widths and encoded as WebP
// without any of the source's metadata. The browser never asks a
// publisher for anything (docs/how-to/security.md, ADR 0009).
package images

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"time"

	"github.com/gen2brain/vpx/webp"
	xdraw "golang.org/x/image/draw"
	xwebp "golang.org/x/image/webp"
)

// Why a picture can't be used. Each is a reason on its own (Reason).
var (
	ErrType     = errors.New("not a JPEG, PNG, GIF or WebP picture")
	ErrTooSmall = errors.New("picture too small for a cover")
	ErrPixels   = errors.New("picture has too many pixels")
	ErrDecode   = errors.New("picture can't be decoded")
	ErrTimeout  = errors.New("decoding the picture took too long")
	// ErrBusy: every decode slot stayed taken while the picture waited;
	// another try later will do.
	ErrBusy = errors.New("all picture decoders are busy")
)

// Slots are the sizes a picture is stored in, by the name of its file
// (-480.webp, -960.webp): the 480 file is at most 480 px wide, the 960
// file at most 960. The stream's widest tile (the feature at 1920 px) is
// about 1,250 CSS px, a phone tile about 400.
var Slots = [2]int{480, 960}

// Limits are what a picture may be.
type Limits struct {
	// MaxPixels bounds width × height before anything is decoded, against
	// decompression bombs: a small file can declare a huge picture.
	MaxPixels int
	// MaxDensePixels is the stricter bound for progressive and CMYK/YCCK
	// JPEGs, whose decoder keeps 4 bytes per sample of coefficients (12 a
	// pixel at 4:4:4) or converts to CMYK besides; their memory then
	// stays near an ordinary picture's at MaxPixels.
	MaxDensePixels int
	// MaxScans bounds a JPEG's scans. Each progressive scan is a pass
	// over every coefficient (about 45 ms at 32 MP), and a file may repeat
	// them without limit; real progressive JPEGs have about 10.
	MaxScans int
	// MaxMemory bounds the estimated working memory of one picture
	// (shape.estimate), whatever the format.
	MaxMemory int64
	// MinWidth and MinHeight: anything smaller is an icon, a logo or a
	// tracking pixel, not a cover.
	MinWidth, MinHeight int
	// Quality is the WebP quality (0–100).
	Quality int
	// DecodeTimeout bounds decoding, scaling and encoding together.
	DecodeTimeout time.Duration
	// SlotWait is how long a picture waits for a decode slot before
	// Process gives up with ErrBusy.
	SlotWait time.Duration
}

// DefaultLimits suit the stream's tiles. With them no accepted picture
// takes more than MaxMemory (192 MiB) while it is processed (measured in
// the follow-up's result file).
func DefaultLimits() Limits {
	return Limits{
		MaxPixels:      16_000_000,
		MaxDensePixels: 10_000_000,
		MaxScans:       64,
		MaxMemory:      192 << 20,
		MinWidth:       200,
		MinHeight:      100,
		Quality:        75,
		DecodeTimeout:  15 * time.Second,
		SlotWait:       10 * time.Second,
	}
}

// Variant is one stored size of a picture: Slot names its file, Width
// and Height are its real size (at most the slot's width).
type Variant struct {
	Slot, Width, Height int
	Data                []byte
}

// Picture is a processed picture: its key (a hash of the largest
// variant, so the same picture is stored once) and its variants.
type Picture struct {
	Key      string
	Variants []Variant
	// Source is the media type the picture came as, Width and Height its
	// size there.
	Source        string
	Width, Height int
}

// Bytes is what the picture's variants take up in all.
func (p Picture) Bytes() int {
	n := 0
	for _, v := range p.Variants {
		n += len(v.Data)
	}

	return n
}

// Widths are the real widths of the picture's variants, in slot order.
func (p Picture) Widths() []int {
	widths := make([]int, len(p.Variants))
	for i, v := range p.Variants {
		widths[i] = v.Width
	}

	return widths
}

type format struct {
	config func(io.Reader) (image.Config, error)
	decode func(io.Reader) (image.Image, error)
}

// formats are the pictures we read, by the media type their first bytes
// show (http.DetectContentType): never by what the server said. A GIF
// gives its first frame; AVIF is left out (its only Go decoder would add
// about 7 MB to the binary, and no source of ours sends it to us).
var formats = map[string]format{
	"image/jpeg": {jpeg.DecodeConfig, jpeg.Decode},
	"image/png":  {png.DecodeConfig, png.Decode},
	"image/gif":  {gif.DecodeConfig, gif.Decode},
	"image/webp": {xwebp.DecodeConfig, xwebp.Decode},
}

// Sniff is the media type of a picture's bytes, as Process reads it.
func Sniff(data []byte) string {
	return http.DetectContentType(data)
}

// Processor checks, decodes, crops, scales and encodes pictures, at most
// as many at a time as it has slots. A decode holds its slot until it has
// really ended, also when Process has long returned ErrTimeout: so the
// decodes in flight never outnumber the slots, and their memory adds up
// to at most slots × Limits.MaxMemory.
type Processor struct {
	Limits Limits
	slots  chan struct{}
}

// NewProcessor returns a processor with n decode slots.
func NewProcessor(limits Limits, n int) *Processor {
	return &Processor{Limits: limits, slots: make(chan struct{}, max(n, 1))}
}

// InFlight is the number of decodes running, timed-out ones included.
func (p *Processor) InFlight() int {
	return len(p.slots)
}

// Process processes one picture on a processor of its own (one slot).
func Process(ctx context.Context, data []byte, limits Limits) (Picture, error) {
	return NewProcessor(limits, 1).Process(ctx, data)
}

// Process checks the picture's headers, waits for a decode slot and
// processes it. Only pixels make it through: EXIF (GPS included), ICC
// profiles, comments and XMP stay behind, as the encoder only ever sees
// the decoded image.
func (p *Processor) Process(ctx context.Context, data []byte) (Picture, error) {
	limits := p.Limits
	kind, f, orientation, w, h, err := check(data, limits)
	if err != nil {
		return Picture{}, err
	}

	wait := time.NewTimer(limits.SlotWait)
	defer wait.Stop()
	select {
	case p.slots <- struct{}{}:
	case <-wait.C:
		return Picture{}, ErrBusy
	case <-ctx.Done():
		return Picture{}, ctx.Err()
	}

	ctx, cancel := context.WithTimeout(ctx, limits.DecodeTimeout)
	defer cancel()
	type result struct {
		picture Picture
		err     error
	}
	done := make(chan result, 1)
	go func() {
		// The slot is the decode's, not the caller's: it is given back
		// only when the work has stopped.
		defer func() { <-p.slots }()
		picture, err := encode(ctx, f, data, orientation, limits)
		done <- result{picture, err}
	}()
	select {
	case r := <-done:
		r.picture.Source, r.picture.Width, r.picture.Height = kind, w, h
		return r.picture, r.err
	case <-ctx.Done():
		// The cancelled context stops the decoder at its next read of
		// the data and the work between steps; what can't be cut short
		// (one scan, one encode) ends on its own, still in its slot.
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return Picture{}, ErrTimeout
		}
		return Picture{}, ctx.Err()
	}
}

// check reads everything that can be known without decoding: the type,
// the size, the orientation, and the shape (scans, mode, memory), and
// refuses what is over the limits.
func check(data []byte, limits Limits) (kind string, f format, orientation, w, h int, err error) {
	kind = Sniff(data)
	f, ok := formats[kind]
	if !ok {
		return kind, f, 0, 0, 0, fmt.Errorf("%w (%s)", ErrType, kind)
	}
	cfg, err := f.config(bytes.NewReader(data))
	if err != nil {
		return kind, f, 0, 0, 0, fmt.Errorf("%w: %w", ErrDecode, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > limits.MaxPixels ||
		cfg.Width > 1<<15 || cfg.Height > 1<<15 {
		return kind, f, 0, 0, 0, fmt.Errorf("%w (%d×%d)", ErrPixels, cfg.Width, cfg.Height)
	}
	s, err := inspect(kind, data, cfg.Width, cfg.Height, limits.MaxScans)
	if err != nil {
		return kind, f, 0, 0, 0, err
	}
	if s.dense && cfg.Width*cfg.Height > limits.MaxDensePixels {
		return kind, f, 0, 0, 0, fmt.Errorf("%w (%d×%d, progressive or CMYK)", ErrPixels, cfg.Width, cfg.Height)
	}
	if need := s.estimate(len(data)); need > limits.MaxMemory {
		return kind, f, 0, 0, 0, fmt.Errorf("%w (about %d MB)", ErrMemory, need>>20)
	}
	orientation = 1
	if kind == "image/jpeg" {
		orientation = jpegOrientation(data)
	}
	w, h = cfg.Width, cfg.Height
	if orientation >= 5 {
		w, h = h, w
	}
	if w < limits.MinWidth || h < limits.MinHeight {
		return kind, f, 0, 0, 0, fmt.Errorf("%w (%d×%d)", ErrTooSmall, w, h)
	}

	return kind, f, orientation, w, h, nil
}

// ctxReader stops a decoder once ctx is done: its next read fails.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(b []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}

	return c.r.Read(b)
}

func encode(ctx context.Context, f format, data []byte, orientation int, limits Limits) (Picture, error) {
	img, err := f.decode(ctxReader{ctx, bytes.NewReader(data)})
	if ctx.Err() != nil {
		return Picture{}, ErrTimeout
	}
	if err != nil {
		return Picture{}, fmt.Errorf("%w: %w", ErrDecode, err)
	}
	if orientation > 1 {
		// Turning reads every pixel one by one: do it on a picture
		// already shrunk near the largest width.
		img = orient(shrink(img, 2*Slots[len(Slots)-1]), orientation)
	}
	img = crop(img)
	b := img.Bounds()
	var picture Picture
	for _, v := range variants(b.Dx()) {
		if ctx.Err() != nil {
			return Picture{}, ErrTimeout
		}
		height := max(1, (b.Dy()*v.Width+b.Dx()/2)/b.Dx())
		dst := image.NewRGBA(image.Rect(0, 0, v.Width, height))
		scale(dst, img)
		var buf bytes.Buffer
		// Method 0 is the fastest; one thread, as each decode slot is meant to
		// hold one core.
		if err := webp.Encode(&buf, dst, webp.EncodeOptions{Quality: limits.Quality, Method: 0, Threads: 1}); err != nil {
			return Picture{}, fmt.Errorf("encode: %w", err)
		}
		v.Height, v.Data = height, buf.Bytes()
		picture.Variants = append(picture.Variants, v)
	}
	sum := sha256.Sum256(picture.Variants[len(picture.Variants)-1].Data)
	picture.Key = hex.EncodeToString(sum[:16])

	return picture, nil
}

// variants are the slots a picture width px wide is stored in, with
// their widths: the 480 slot always, at most 480 wide (never scaled up);
// the 960 slot when the picture is at least a quarter wider than 480, at
// its own width up to 960 (a 900 px picture gets 480 and 900), so a wide
// tile on a sharp screen isn't left with the smaller.
func variants(width int) []Variant {
	out := []Variant{{Slot: Slots[0], Width: min(width, Slots[0])}}
	if width*4 >= Slots[0]*5 {
		out = append(out, Variant{Slot: Slots[1], Width: min(width, Slots[1])})
	}

	return out
}

// scale draws src into dst. A picture much larger than dst is first
// halved cheaply, so the slow, good kernel reads at most about three times
// dst's width (a 6,000 px original would otherwise take a second).
func scale(dst *image.RGBA, src image.Image) {
	src = shrink(src, 3*dst.Bounds().Dx())
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
}

// shrink halves img until neither side is more than limit px.
func shrink(img image.Image, limit int) image.Image {
	for b := img.Bounds(); b.Dx() > limit || b.Dy() > limit; b = img.Bounds() {
		half := image.NewRGBA(image.Rect(0, 0, (b.Dx()+1)/2, (b.Dy()+1)/2))
		xdraw.ApproxBiLinear.Scale(half, half.Bounds(), img, b, draw.Src, nil)
		img = half
	}

	return img
}

// Shapes beyond these are cut to them around the centre: a tile crops the
// picture to its own shape anyway, and a long infographic would otherwise
// be stored at full length.
const (
	maxWide = 3.0
	maxTall = 2.0
)

func crop(img image.Image) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	r := b
	switch {
	case float64(w) > maxWide*float64(h):
		cw := int(maxWide * float64(h))
		r.Min.X += (w - cw) / 2
		r.Max.X = r.Min.X + cw
	case float64(h) > maxTall*float64(w):
		ch := int(maxTall * float64(w))
		r.Min.Y += (h - ch) / 2
		r.Max.Y = r.Min.Y + ch
	default:
		return img
	}
	if sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	}); ok {
		return sub.SubImage(r)
	}
	out := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Bounds(), img, r.Min, draw.Src)

	return out
}
