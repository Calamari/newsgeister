package domain

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLimitQuotesCutsLongVerbatimRuns(t *testing.T) {
	article := strings.Repeat("Der Gemeinderat hat am Dienstag beschlossen, die Brücke zu sanieren. ", 10)
	quote := article[:400]
	answer := "Kurz gesagt: " + strings.ReplaceAll(quote, " ", "\n ") + " Mehr weiß ich nicht."

	got := LimitQuotes(answer, []string{article}, ExcerptLength)
	if !strings.HasPrefix(got, "Kurz gesagt: ") || !strings.HasSuffix(got, "… Mehr weiß ich nicht.") {
		t.Fatalf("the text around the quote changed: %q", got)
	}
	kept := strings.TrimSuffix(strings.TrimPrefix(got, "Kurz gesagt: "), "… Mehr weiß ich nicht.")
	if n := utf8.RuneCountInString(strings.Join(strings.Fields(kept), " ")); n > ExcerptLength {
		t.Errorf("kept %d characters of the article", n)
	}

	short := "It says: " + article[:150]
	if LimitQuotes(short, []string{article}, ExcerptLength) != short {
		t.Error("a short quote was cut")
	}
	if LimitQuotes(answer, nil, ExcerptLength) != answer {
		t.Error("without sources the text changed")
	}
}

// The limit is for all of an answer's quotes from one source together:
// quoting an article in pieces just under any length, joined by a marker,
// doesn't get around it.
func TestLimitQuotesCountsEveryPieceOfASource(t *testing.T) {
	var words []string
	for i := range 300 {
		words = append(words, []string{"alpha", "beta", "gamma", "delta", "epsilon", "zeta", "eta", "theta"}[i%8]+string(rune('a'+i%26)))
	}
	article := strings.Join(words, " ")
	runes := []rune(article)
	for _, size := range []int{150, 60, 30} {
		var pieces []string
		for i := 0; i < len(runes); i += size {
			pieces = append(pieces, string(runes[i:min(i+size, len(runes))]))
		}
		got := LimitQuotes(strings.Join(pieces, " [...] "), []string{article}, ExcerptLength)
		kept := 0
		for _, piece := range strings.Split(got, " [...] ") {
			for _, part := range strings.Split(piece, "…") {
				if part = strings.TrimSpace(part); len([]rune(part)) >= quoteGram && strings.Contains(article, part) {
					kept += len([]rune(part))
				}
			}
		}
		if kept > ExcerptLength {
			t.Errorf("pieces of %d: the answer keeps %d of the article's %d characters verbatim (limit %d)",
				size, kept, len(runes), ExcerptLength)
		}
	}

	// Two sources have a limit each.
	other := strings.Repeat("Ein ganz anderer Artikel über den Hafen und seine Erweiterung. ", 5)
	answer := article[:150] + " und " + other[:150]
	if got := LimitQuotes(answer, []string{article, other}, ExcerptLength); got != answer {
		t.Errorf("150 characters of each of two sources were cut: %q", got)
	}
}
