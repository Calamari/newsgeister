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
	"net/http"
	"time"

	"github.com/gen2brain/webp"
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
)

// Limits are what a picture may be.
type Limits struct {
	// MaxPixels bounds width × height before anything is decoded, against
	// decompression bombs: a small file can declare a huge picture.
	MaxPixels int
	// MinWidth and MinHeight: anything smaller is an icon, a logo or a
	// tracking pixel, not a cover.
	MinWidth, MinHeight int
	// Widths are the widths stored, smallest first; a picture narrower
	// than one isn't scaled up.
	Widths []int
	// Quality is the WebP quality (0–100).
	Quality int
	// DecodeTimeout bounds decoding, scaling and encoding together.
	DecodeTimeout time.Duration
}

// DefaultLimits suit the stream's tiles: the widest (the feature tile at
// 1920 px) is about 1,250 CSS px, a phone tile about 400.
func DefaultLimits() Limits {
	return Limits{
		MaxPixels:     32_000_000,
		MinWidth:      200,
		MinHeight:     100,
		Widths:        []int{480, 960},
		Quality:       75,
		DecodeTimeout: 15 * time.Second,
	}
}

// Variant is one stored size of a picture.
type Variant struct {
	Width, Height int
	Data          []byte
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

// Widths are the widths of the picture's variants.
func (p Picture) Widths() []int {
	widths := make([]int, len(p.Variants))
	for i, v := range p.Variants {
		widths[i] = v.Width
	}

	return widths
}

type format struct {
	config func([]byte) (image.Config, error)
	decode func([]byte) (image.Image, error)
}

func reader[T any](f func(r *bytes.Reader) (T, error)) func([]byte) (T, error) {
	return func(b []byte) (T, error) { return f(bytes.NewReader(b)) }
}

// formats are the pictures we read, by the media type their first bytes
// show (http.DetectContentType): never by what the server said. A GIF
// gives its first frame; AVIF is left out (its only Go decoder would add
// about 7 MB to the binary, and no source of ours sends it to us).
var formats = map[string]format{
	"image/jpeg": {reader(func(r *bytes.Reader) (image.Config, error) { return jpeg.DecodeConfig(r) }),
		reader(func(r *bytes.Reader) (image.Image, error) { return jpeg.Decode(r) })},
	"image/png": {reader(func(r *bytes.Reader) (image.Config, error) { return png.DecodeConfig(r) }),
		reader(func(r *bytes.Reader) (image.Image, error) { return png.Decode(r) })},
	"image/gif": {reader(func(r *bytes.Reader) (image.Config, error) { return gif.DecodeConfig(r) }),
		reader(func(r *bytes.Reader) (image.Image, error) { return gif.Decode(r) })},
	"image/webp": {reader(func(r *bytes.Reader) (image.Config, error) { return xwebp.DecodeConfig(r) }),
		reader(func(r *bytes.Reader) (image.Image, error) { return xwebp.Decode(r) })},
}

// Sniff is the media type of a picture's bytes, as Process reads it.
func Sniff(data []byte) string {
	return http.DetectContentType(data)
}

// Process checks, decodes, crops, scales and encodes a picture. Only
// pixels make it through: EXIF (GPS included), ICC profiles, comments and
// XMP stay behind, as the encoder only ever sees the decoded image.
func Process(ctx context.Context, data []byte, limits Limits) (Picture, error) {
	kind := Sniff(data)
	f, ok := formats[kind]
	if !ok {
		return Picture{}, fmt.Errorf("%w (%s)", ErrType, kind)
	}
	cfg, err := f.config(data)
	if err != nil {
		return Picture{}, fmt.Errorf("%w: %w", ErrDecode, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > limits.MaxPixels ||
		cfg.Width > 1<<15 || cfg.Height > 1<<15 {
		return Picture{}, fmt.Errorf("%w (%d×%d)", ErrPixels, cfg.Width, cfg.Height)
	}
	orientation := 1
	if kind == "image/jpeg" {
		orientation = jpegOrientation(data)
	}
	w, h := cfg.Width, cfg.Height
	if orientation >= 5 {
		w, h = h, w
	}
	if w < limits.MinWidth || h < limits.MinHeight {
		return Picture{}, fmt.Errorf("%w (%d×%d)", ErrTooSmall, w, h)
	}

	ctx, cancel := context.WithTimeout(ctx, limits.DecodeTimeout)
	defer cancel()
	type result struct {
		picture Picture
		err     error
	}
	done := make(chan result, 1)
	// Decoding can't be interrupted; a picture past the timeout finishes
	// in the background within the pixel limit and is dropped.
	go func() {
		picture, err := encode(f, data, orientation, limits)
		done <- result{picture, err}
	}()
	select {
	case r := <-done:
		r.picture.Source, r.picture.Width, r.picture.Height = kind, w, h
		return r.picture, r.err
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return Picture{}, ErrTimeout
		}
		return Picture{}, ctx.Err()
	}
}

func encode(f format, data []byte, orientation int, limits Limits) (Picture, error) {
	img, err := f.decode(data)
	if err != nil {
		return Picture{}, fmt.Errorf("%w: %w", ErrDecode, err)
	}
	if orientation > 1 {
		// Turning reads every pixel one by one: do it on a picture
		// already shrunk near the largest width.
		img = orient(shrink(img, 2*limits.Widths[len(limits.Widths)-1]), orientation)
	}
	img = crop(img)
	b := img.Bounds()

	var picture Picture
	for _, width := range widths(b.Dx(), limits) {
		height := max(1, (b.Dy()*width+b.Dx()/2)/b.Dx())
		dst := image.NewRGBA(image.Rect(0, 0, width, height))
		scale(dst, img)
		var buf bytes.Buffer
		if err := webp.Encode(&buf, dst, webp.Options{Quality: limits.Quality}); err != nil {
			return Picture{}, fmt.Errorf("encode: %w", err)
		}
		picture.Variants = append(picture.Variants, Variant{Width: width, Height: height, Data: buf.Bytes()})
	}
	sum := sha256.Sum256(picture.Variants[len(picture.Variants)-1].Data)
	picture.Key = hex.EncodeToString(sum[:16])

	return picture, nil
}

// widths are the widths to store for a picture width px wide: each of
// limits.Widths it reaches, or its own width when it reaches none. A
// picture between two of them also keeps its own width when that is at
// least a quarter wider than the last reached (a 900 px picture gets 480
// and 900), so a wide tile on a sharp screen isn't left with the smaller.
func widths(width int, limits Limits) []int {
	var out []int
	for _, w := range limits.Widths {
		if w <= width {
			out = append(out, w)
		}
	}
	switch {
	case len(out) == 0:
		out = []int{width}
	case len(out) < len(limits.Widths) && width*4 >= out[len(out)-1]*5:
		out = append(out, width)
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
