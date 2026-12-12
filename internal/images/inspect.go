package images

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// Why a picture is refused before it is decoded, beyond its size.
var (
	ErrScans  = errors.New("JPEG has too many scans")
	ErrMemory = errors.New("decoding the picture would take too much memory")
)

// shape is what a picture's headers say about decoding it, read before a
// single pixel is: the decoders of the standard library and x/image take
// memory in proportion to the pixels, by a factor that depends on the
// format and its mode, and a progressive JPEG takes time in proportion to
// its scans, which a file can repeat without limit.
type shape struct {
	width, height int
	// dense: a progressive or a four-component (CMYK, YCCK) JPEG, whose
	// decoder keeps much more per pixel (see Limits.MaxDensePixels).
	dense bool
	scans int
	// decodeBytes is what the decoder itself allocates.
	decodeBytes int64
}

// The estimate of a picture's working memory, fitted to the peak heap of
// every kind of input at and over the limits (the follow-up's result
// file) and above each of them:
//
//   - the decoder's own allocation, half again for the buffers and
//     garbage it leaves until the collector runs;
//   - 3 bytes a source pixel for the halved copies scale makes on the
//     way down (about 1.33) and their garbage;
//   - the file itself, which is in memory throughout;
//   - 32 MiB for the target images, the WebP encoder and the rest.
const (
	decodeFactor          = 1.5
	pipelineBytesPerPixel = 3
	fixedBytes            = 32 << 20
)

// estimate is the working memory of processing a picture of shape s from
// a file of size bytes.
func (s shape) estimate(size int) int64 {
	px := float64(s.width) * float64(s.height)

	return int64(decodeFactor*float64(s.decodeBytes)+pipelineBytesPerPixel*px) + int64(size) + fixedBytes
}

// inspect reads the shape of a picture of media type kind from its
// headers. It returns ErrScans for a JPEG with more than maxScans scans
// and ErrDecode for headers it can't make sense of.
func inspect(kind string, data []byte, width, height, maxScans int) (shape, error) {
	s := shape{width: width, height: height}
	px := int64(width) * int64(height)
	switch kind {
	case "image/jpeg":
		return jpegShape(data, s, maxScans)
	case "image/png":
		bpp, interlaced, err := pngLayout(data)
		if err != nil {
			return s, err
		}
		s.decodeBytes = px * bpp
		if interlaced {
			// Each of the seven passes is decoded into a picture of its
			// own and then copied into the whole one.
			s.decodeBytes *= 2
		}
	case "image/gif":
		// The first frame, one byte a pixel (a palette index), at most
		// the logical screen's size.
		s.decodeBytes = px
	case "image/webp":
		lossless, alpha, err := webpLayout(data)
		if err != nil {
			return s, err
		}
		switch {
		case lossless:
			// x/image's VP8L decoder keeps the ARGB pixels and the
			// transforms' work buffers beside the NRGBA result.
			s.decodeBytes = 6 * px
		case alpha:
			s.decodeBytes = px*3/2 + px
		default:
			s.decodeBytes = px * 3 / 2
		}
	default:
		return s, ErrType
	}

	return s, nil
}

// jpegShape walks the JPEG's markers: the frame header (SOF) gives the
// mode and the components' sampling, each start of scan (SOS) is counted,
// and the entropy-coded data after it is skipped without decoding.
func jpegShape(data []byte, s shape, maxScans int) (shape, error) {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return s, fmt.Errorf("%w: no JPEG start", ErrDecode)
	}
	var frame []byte
	progressive := false
	p := 2
	for p < len(data) {
		if data[p] != 0xFF {
			p++
			continue
		}
		for p < len(data) && data[p] == 0xFF {
			p++
		}
		if p >= len(data) {
			break
		}
		marker := data[p]
		p++
		switch {
		case marker == 0xD9:
			p = len(data)
			continue
		case marker == 0x00, marker == 0x01, marker >= 0xD0 && marker <= 0xD8:
			continue
		}
		if p+2 > len(data) {
			return s, fmt.Errorf("%w: truncated marker", ErrDecode)
		}
		n := int(binary.BigEndian.Uint16(data[p:]))
		if n < 2 || p+n > len(data) {
			return s, fmt.Errorf("%w: truncated segment", ErrDecode)
		}
		segment := data[p+2 : p+n]
		p += n
		switch marker {
		case 0xC0, 0xC1, 0xC2:
			if frame != nil {
				return s, fmt.Errorf("%w: more than one frame", ErrDecode)
			}
			frame, progressive = segment, marker == 0xC2
		case 0xC3, 0xC5, 0xC6, 0xC7, 0xC9, 0xCA, 0xCB, 0xCD, 0xCE, 0xCF:
			// Lossless, hierarchical and arithmetic-coded JPEGs: Go's
			// decoder reads none of them.
			return s, fmt.Errorf("%w: unsupported JPEG mode", ErrDecode)
		case 0xDA:
			s.scans++
			if s.scans > maxScans {
				return s, fmt.Errorf("%w (more than %d)", ErrScans, maxScans)
			}
			p = skipEntropyData(data, p)
		}
	}
	if len(frame) < 6 {
		return s, fmt.Errorf("%w: no frame header", ErrDecode)
	}
	components := int(frame[5])
	if components != 1 && components != 3 && components != 4 || len(frame) < 6+3*components {
		return s, fmt.Errorf("%w: %d components", ErrDecode, components)
	}
	hmax, vmax := 1, 1
	sampling := make([][2]int, components)
	for i := range components {
		hv := frame[6+3*i+1]
		h, v := int(hv>>4), int(hv&0x0F)
		if h < 1 || h > 4 || v < 1 || v > 4 {
			return s, fmt.Errorf("%w: sampling %d×%d", ErrDecode, h, v)
		}
		sampling[i] = [2]int{h, v}
		hmax, vmax = max(hmax, h), max(vmax, v)
	}
	// Go's decoder allocates per component in 8×8 blocks of the MCU grid:
	// one byte a sample for the result, and for a progressive JPEG 64
	// int32 coefficients a block (4 bytes a sample) kept until the end.
	mcux := int64((s.width + 8*hmax - 1) / (8 * hmax))
	mcuy := int64((s.height + 8*vmax - 1) / (8 * vmax))
	var blocks int64
	for _, hv := range sampling {
		blocks += mcux * mcuy * int64(hv[0]*hv[1])
	}
	s.decodeBytes = blocks * 64
	if progressive {
		s.decodeBytes += blocks * 64 * 4
	}
	if components == 4 {
		// CMYK and YCCK are converted into a CMYK picture of their own,
		// four bytes a pixel, beside the planes.
		s.decodeBytes += 4 * int64(s.width) * int64(s.height)
	}
	s.dense = progressive || components == 4

	return s, nil
}

// skipEntropyData returns the position of the marker that ends the
// entropy-coded data starting at p: a 0xFF that isn't a stuffed 0xFF00, a
// restart marker or fill.
func skipEntropyData(data []byte, p int) int {
	for p+1 < len(data) {
		if data[p] != 0xFF {
			p++
			continue
		}
		next := data[p+1]
		switch {
		case next == 0x00, next >= 0xD0 && next <= 0xD7:
			p += 2
		case next == 0xFF:
			p++
		default:
			return p
		}
	}

	return len(data)
}

// pngLayout reads the IHDR chunk: the bytes a pixel takes in the picture
// Go's decoder returns for its colour type and depth, and whether it is
// interlaced.
func pngLayout(data []byte) (bpp int64, interlaced bool, err error) {
	if len(data) < 33 || string(data[12:16]) != "IHDR" {
		return 0, false, fmt.Errorf("%w: no PNG header", ErrDecode)
	}
	depth, colour := data[24], data[25]
	wide := depth == 16
	switch colour {
	case 3: // paletted
		bpp = 1
	case 0, 2, 4, 6: // grey (with a transparent colour it becomes NRGBA), RGB, grey and alpha, RGBA
		bpp = 4
		if wide {
			bpp = 8
		}
	default:
		return 0, false, fmt.Errorf("%w: colour type %d", ErrDecode, colour)
	}

	return bpp, data[28] == 1, nil
}

// webpLayout finds the picture's bitstream chunk: VP8L is lossless, VP8
// lossy, with an ALPH chunk (VP8X flag) for transparency.
func webpLayout(data []byte) (lossless, alpha bool, err error) {
	if len(data) < 20 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return false, false, fmt.Errorf("%w: no WebP header", ErrDecode)
	}
	for p := 12; p+8 <= len(data); {
		fourcc := string(data[p : p+4])
		size := int(binary.LittleEndian.Uint32(data[p+4:]))
		switch fourcc {
		case "VP8L":
			return true, alpha, nil
		case "VP8 ":
			return false, alpha, nil
		case "VP8X":
			if p+8 < len(data) {
				alpha = data[p+8]&0x10 != 0
			}
		}
		if size < 0 || size > len(data) {
			break
		}
		p += 8 + size + size%2
	}

	return false, false, fmt.Errorf("%w: no WebP bitstream", ErrDecode)
}
