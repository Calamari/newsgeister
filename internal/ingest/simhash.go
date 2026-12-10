package ingest

import (
	"hash/fnv"
	"math"
	"math/bits"
	"strings"
	"unicode"
)

// Simhash is a 64-bit Charikar simhash over the distinct words of text.
// Texts that differ in a few words land a few bits apart. Measured on the
// 867 articles of the first smoke run (375,000 pairs):
//   - word 3-shingles: one edited word moved 40% of copies past three bits;
//   - words weighted by frequency: robust to edits, but the shared function
//     words made 13 pairs of unrelated articles land within three bits;
//   - distinct words (this): no unrelated pair within five bits, and a copy
//     with a teaser line and one edited word stays within three bits 68% of
//     the time (88% within five).
//
// Our own code: the Go simhash packages are unmaintained, and this is twenty
// lines.
func Simhash(text string) uint64 {
	words := Words(text)
	if len(words) == 0 {
		return 0
	}

	var weights [64]int
	seen := make(map[string]bool, len(words))
	for _, word := range words {
		if seen[word] {
			continue
		}
		seen[word] = true
		h := fnv.New64a()
		h.Write([]byte(word))
		sum := mix(h.Sum64())
		for bit := range 64 {
			if sum&(1<<bit) != 0 {
				weights[bit]++
			} else {
				weights[bit]--
			}
		}
	}

	var hash uint64
	for bit, weight := range weights {
		if weight > 0 {
			hash |= 1 << bit
		}
	}

	return hash
}

// mix is the 64-bit finalizer of MurmurHash3. FNV-1a alone spreads short
// inputs poorly over the high bits, which makes those bits flip together.
func mix(h uint64) uint64 {
	h ^= h >> 33
	h *= 0xff51afd7ed558ccd
	h ^= h >> 33
	h *= 0xc4ceb9fe1a85ec53
	h ^= h >> 33

	return h
}

// HammingDistance is the number of bits in which two simhashes differ.
func HammingDistance(a, b uint64) int {
	return bits.OnesCount64(a ^ b)
}

// Words splits text into lowercase words of letters and digits.
func Words(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// ReadingMinutes estimates reading time at 220 words a minute, at least one.
func ReadingMinutes(words int) int {
	return max(1, int(math.Round(float64(words)/220)))
}
