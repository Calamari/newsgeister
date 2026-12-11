package domain

import (
	"strings"
	"unicode"
)

// quoteGram is the length of the runs LimitQuotes looks for in the
// sources; a quote is a chain of them.
const quoteGram = 40

// LimitQuotes cuts every passage of text that repeats more than limit
// characters of one of sources verbatim (whitespace aside) down to limit
// characters and "…", so that an answer written from an article never
// carries more of it than an excerpt (ExcerptLength; ADR 0009).
func LimitQuotes(text string, sources []string, limit int) string {
	if limit < quoteGram {
		limit = quoteGram
	}
	grams := map[string]bool{}
	for _, source := range sources {
		norm := []rune(strings.Join(strings.Fields(source), " "))
		for i := 0; i+quoteGram <= len(norm); i++ {
			grams[string(norm[i:i+quoteGram])] = true
		}
	}
	if len(grams) == 0 {
		return text
	}

	// The text with its whitespace collapsed, and where each of its runes
	// is in the original.
	original := []rune(text)
	var norm []rune
	var at []int
	space := false
	for i, r := range original {
		if unicode.IsSpace(r) {
			space = len(norm) > 0
			continue
		}
		if space {
			norm = append(norm, ' ')
			at = append(at, i-1)
			space = false
		}
		norm = append(norm, r)
		at = append(at, i)
	}

	// Runs of overlapping grams found in a source, as [start, end) of norm.
	type run struct{ start, end int }
	var runs []run
	for i := 0; i+quoteGram <= len(norm); i++ {
		if !grams[string(norm[i:i+quoteGram])] {
			continue
		}
		if n := len(runs); n > 0 && i <= runs[n-1].end {
			runs[n-1].end = i + quoteGram
		} else {
			runs = append(runs, run{i, i + quoteGram})
		}
	}

	var b strings.Builder
	next := 0
	for _, r := range runs {
		if r.end-r.start <= limit {
			continue
		}
		cut := at[r.start+limit-2] + 1
		end := at[r.end-1] + 1
		b.WriteString(string(original[next:cut]))
		b.WriteString("…")
		next = end
	}
	if next == 0 {
		return text
	}
	b.WriteString(string(original[next:]))

	return b.String()
}
