package social

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// A title of any length makes a subject of a few dozen characters, on one
// line.
func TestTheInviteSubjectCarriesAShortTitle(t *testing.T) {
	m := InviteEmail{Language: "de", Sender: "lea", Title: strings.Repeat("Brücken\nüber den Fluss ", 200)}
	subject := m.Build().Subject
	if n := utf8.RuneCountInString(subject); n > SubjectTitleLength+30 || strings.ContainsAny(subject, "\r\n") {
		t.Errorf("subject of %d characters: %q", n, subject)
	}
	if !strings.HasPrefix(subject, "@lea empfiehlt dir „Brücken über den Fluss") || !strings.HasSuffix(subject, "…“") {
		t.Errorf("subject %q", subject)
	}
	short := InviteEmail{Language: "en", Sender: "lea", Title: "Bridges"}
	if got := short.Build().Subject; got != "@lea recommends “Bridges”" {
		t.Errorf("subject %q", got)
	}
}
