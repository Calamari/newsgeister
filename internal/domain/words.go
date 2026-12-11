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

// CleanLine takes control characters (C0 and DEL) out of a one-line text
// such as a title: tabs and line breaks become spaces, the others go.
func CleanLine(s string) string {
	if !hasControl(s) {
		return s
	}

	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			return ' '
		case r < 0x20 || r == 0x7f:
			return -1
		}
		return r
	}, s)
}

// CleanText takes control characters (C0 and DEL) out of a text, keeping
// tabs and line breaks.
func CleanText(s string) string {
	if !hasControl(s) {
		return s
	}

	return strings.Map(func(r rune) rune {
		if (r < 0x20 && r != '\t' && r != '\n' && r != '\r') || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

func hasControl(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c == 0x7f {
			return true
		}
	}

	return false
}

// MatchWords are the words topics and rules match in a story: its title
// and summaries, each normalized (Normalize), so that a phrase doesn't run
// from one into the next.
func MatchWords(title string, summaries ...string) string {
	var b strings.Builder
	b.WriteString(Normalize(title))
	for _, s := range summaries {
		if strings.TrimSpace(s) != "" {
			b.WriteString(Normalize(s))
		}
	}

	return b.String()
}
