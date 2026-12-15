package rules_test

import (
	"strings"
	"testing"

	"app/internal/rules"
)

func TestALabelTitleIsPlainWords(t *testing.T) {
	for in, want := range map[string]string{
		"  Funding \n announcement ": "Funding announcement",
		"Night\x1fbus":                "Nightbus",
		"Finanzierungsrunde":          "Finanzierungsrunde",
	} {
		if got, ok := rules.LabelTitle(in); !ok || got != want {
			t.Errorf("LabelTitle(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "   ", "Visit https://spam.example", "www.spam.example deals", "<b>Bold</b>", strings.Repeat("long ", 13)} {
		if got, ok := rules.LabelTitle(in); ok {
			t.Errorf("LabelTitle(%q) = %q, accepted", in, got)
		}
	}
}
