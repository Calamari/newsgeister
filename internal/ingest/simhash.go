package ingest

import (
	"hash/fnv"
	"math"
	"math/bits"
	"strings"
	"unicode"
)

// Simhash is a 64-bit Charikar simhash over the words of text, each word
// weighted by how often it occurs. Texts that differ in a few words land a few
// bits apart. Words rather than word shingles: with shingles one edited word
// changes several features, and on a 300-word article a single edit already
// moved a fifth of the copies past three bits; with words it is none, while
// unrelated stories stay about 25 bits apart. Our own code: the Go simhash
// packages are unmaintained, and this is twenty lines.
func Simhash(text string) uint64 {
	words := Words(text)
	if len(words) == 0 {
		return 0
	}

	var weights [64]int
	for _, word := range words {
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
