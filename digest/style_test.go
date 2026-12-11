package digest

import (
	"os"
	"strings"
	"testing"

	core "app/internal/digest"
)

// The generated colours and type match tokens.json; run `go generate
// ./digest` after changing the tokens.
func TestTheEmailStyleIsGeneratedFromTheCurrentTokens(t *testing.T) {
	tokens, err := os.ReadFile("../resources/design-system/tokens.json")
	if err != nil {
		t.Fatal(err)
	}
	want, err := core.GenerateEmailStyle(tokens, "digest")
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("email_style_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Error("digest/email_style_gen.go is out of date: run go generate ./digest")
	}
}

func TestTheDarkStylesOverrideEveryColourRole(t *testing.T) {
	css := string(darkCSS)
	for _, colour := range []string{darkPalette.Page, darkPalette.Title, darkPalette.Body, darkPalette.Meta, darkPalette.Link} {
		if !strings.Contains(css, colour+" !important") {
			t.Errorf("the dark styles lack %s", colour)
		}
	}
	if !strings.HasPrefix(css, "@media (prefers-color-scheme: dark)") {
		t.Errorf("dark css %q", css)
	}
}
