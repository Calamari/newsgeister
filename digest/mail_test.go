package digest

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// n3: line breaks and tabs from a feed don't break the text part's lines.
func TestTheEmailPutsEachFieldOnOneLine(t *testing.T) {
	now := time.Date(2026, 12, 10, 7, 0, 0, 0, time.UTC)
	m := Email{Language: "en", Now: now, RecommendationCount: 1,
		Stories: []EmailStory{{Title: "Ferry\napproved\t by  council", Source: "Hafen\r\npost", At: now,
			What: "  The council\n\nvoted. ", Why: "Matches\n your sources"}},
		Recommendations: []EmailRecommendation{{From: "ana", Title: "A\nlong\n\nread"}}}
	view := m.Build().Data.(emailView)
	s := view.Stories[0]
	if s.Title != "Ferry approved by council" || s.Source != "Hafen post" || s.What != "The council voted." || s.Why != "Matches your sources" {
		t.Errorf("%+v", s)
	}
	if r := view.Recs.Items[0]; r.Title != "A long read" {
		t.Errorf("%+v", r)
	}
	if got := m.Subject(); got != "Your morning: Ferry approved by council" {
		t.Errorf("subject %q", got)
	}
}

// A title of any length makes a subject of a few dozen characters.
func TestTheSubjectCarriesAShortTitle(t *testing.T) {
	now := time.Date(2026, 12, 10, 7, 0, 0, 0, time.UTC)
	m := Email{Language: "en", Now: now, Stories: []EmailStory{{Title: strings.Repeat("Ünïcödé story title ", 200), At: now}, {Title: "Two", At: now}}}
	subject := m.Subject()
	if n := utf8.RuneCountInString(subject); n > SubjectTitleLength+40 || !strings.Contains(subject, "…") {
		t.Errorf("subject of %d characters: %q", n, subject)
	}
}

// n8: German says one friend for one recommendation, and short months the
// way German writes them.
func TestGermanCopy(t *testing.T) {
	now := time.Date(2026, 5, 20, 7, 0, 0, 0, time.UTC)
	one := Email{Language: "de", Now: now, RecommendationCount: 1}
	if got := one.Subject(); got != "Dein Morgen: 1 neue Empfehlung von einem Freund" {
		t.Errorf("subject %q", got)
	}
	if got := one.Build().Data.(emailView).Recs.Count; got != "1 neue Empfehlung von einem Freund." {
		t.Errorf("count %q", got)
	}
	many := Email{Language: "de", Now: now, RecommendationCount: 3}
	if got := many.Subject(); got != "Dein Morgen: 3 neue Empfehlungen von Freunden" {
		t.Errorf("subject %q", got)
	}
	_, de := one.texts()
	_, en := Email{Language: "en", Now: now}.texts()
	for _, c := range []struct {
		texts emailTexts
		at    time.Time
		want  string
	}{
		{de, time.Date(2026, 5, 2, 9, 30, 0, 0, time.UTC), "2. Mai, 09:30"},
		{de, time.Date(2026, 3, 2, 9, 30, 0, 0, time.UTC), "2. März, 09:30"},
		{de, time.Date(2026, 1, 2, 9, 30, 0, 0, time.UTC), "2. Jan., 09:30"},
		{de, time.Date(2026, 9, 2, 9, 30, 0, 0, time.UTC), "2. Sept., 09:30"},
		{en, time.Date(2026, 5, 2, 9, 30, 0, 0, time.UTC), "2 May, 09:30"},
		{en, time.Date(2025, 12, 2, 9, 30, 0, 0, time.UTC), "2 Dec, 09:30"},
	} {
		if got := one.clock(c.texts, c.at); got != c.want {
			t.Errorf("%s: %q, want %q", c.at, got, c.want)
		}
	}
}
