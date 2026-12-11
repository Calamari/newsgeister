package domain_test

import (
	"strings"
	"testing"

	"app/internal/domain"
)

func TestCleaningTakesOutControlCharacters(t *testing.T) {
	if got := domain.CleanLine("Rent\x1e caps\x1fnow\tin\nforce\x7f"); got != "Rent capsnow in force" {
		t.Errorf("CleanLine = %q", got)
	}
	if got := domain.CleanText("One\x00 line\nand\tanother\x1e"); got != "One line\nand\tanother" {
		t.Errorf("CleanText = %q", got)
	}
	if s := "Plain title"; domain.CleanLine(s) != s || domain.CleanText(s) != s {
		t.Error("a clean text changed")
	}
}

func TestMatchWordsKeepPhrasesWithinOneText(t *testing.T) {
	words := domain.MatchWords("Night bus", "Buses run later. Night trams too.")
	if !strings.Contains(words, " night bus ") || !strings.Contains(words, " night trams ") {
		t.Errorf("words %q miss a phrase", words)
	}
	if strings.Contains(words, " bus buses ") {
		t.Errorf("words %q run from the title into the summary", words)
	}
}
