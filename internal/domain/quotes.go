package domain

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
)

// quoteGram is the length of the runs LimitQuotes looks for in the
// sources; a quote is a chain of them. Shorter runs (a few words) are not
// counted: they are common phrases as often as quotes.
const quoteGram = 24

// LimitQuotes keeps the characters text repeats verbatim (whitespace
// aside) from each of sources to at most limit in all, however many
// passages they are spread over: the passages are kept in order until a
// source's limit is used up, the passage that reaches it is cut there, and
// the rest are cut out, each cut marked "…". So an answer written from an
// article never carries more of it than an excerpt (ExcerptLength; ADR
// 0009), also when it quotes in short pieces.
func LimitQuotes(text string, sources []string, limit int) string {
	limit = max(limit, 0)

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

	// The parts of norm to cut, [start, end), from every source.
	type span struct{ start, end int }
	var cuts []span
	for _, source := range sources {
		grams := map[string]bool{}
		src := []rune(strings.Join(strings.Fields(source), " "))
		for i := 0; i+quoteGram <= len(src); i++ {
			grams[string(src[i:i+quoteGram])] = true
		}
		if len(grams) == 0 {
			continue
		}
		// Runs of overlapping grams found in this source.
		var runs []span
		for i := 0; i+quoteGram <= len(norm); i++ {
			if !grams[string(norm[i:i+quoteGram])] {
				continue
			}
			if n := len(runs); n > 0 && i <= runs[n-1].end {
				runs[n-1].end = i + quoteGram
			} else {
				runs = append(runs, span{i, i + quoteGram})
			}
		}
		left := limit
		for _, r := range runs {
			if n := r.end - r.start; n <= left {
				left -= n
				continue
			}
			cuts = append(cuts, span{r.start + left, r.end})
			left = 0
		}
	}
	if len(cuts) == 0 {
		return text
	}

	// Overlapping cuts (passages of several sources) are one.
	slices.SortFunc(cuts, func(a, b span) int { return cmp.Compare(a.start, b.start) })
	merged := cuts[:1]
	for _, c := range cuts[1:] {
		if last := &merged[len(merged)-1]; c.start <= last.end {
			last.end = max(last.end, c.end)
		} else {
			merged = append(merged, c)
		}
	}

	var b strings.Builder
	next := 0
	for _, c := range merged {
		from := 0
		if c.start > 0 {
			from = at[c.start-1] + 1
		}
		b.WriteString(string(original[next:max(from, next)]))
		b.WriteString("…")
		next = at[c.end-1] + 1
	}
	b.WriteString(string(original[next:]))

	return b.String()
}
