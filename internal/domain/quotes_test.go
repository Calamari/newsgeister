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
