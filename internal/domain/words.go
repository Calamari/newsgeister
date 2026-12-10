package domain

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Normalize lowercases s and turns every run of other characters than
// letters and digits (such as the underscores of labels) into one space,
// with a space at either end, so that " word " finds whole words.
func Normalize(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte(' ')
	space := true
	for i := 0; i < len(s); {
		var word bool
		if c := s[i]; c < utf8.RuneSelf {
			word = 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || 'A' <= c && c <= 'Z'
			if word {
				if 'A' <= c && c <= 'Z' {
					c += 'a' - 'A'
				}
				b.WriteByte(c)
			}
			i++
		} else {
			r, size := utf8.DecodeRuneInString(s[i:])
			word = unicode.IsLetter(r) || unicode.IsDigit(r)
			if word {
				b.WriteRune(unicode.ToLower(r))
			}
			i += size
		}
		if word {
			space = false
		} else if !space {
			b.WriteByte(' ')
			space = true
		}
	}
	if !space {
		b.WriteByte(' ')
	}

	return b.String()
}
