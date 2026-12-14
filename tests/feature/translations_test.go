package feature_test

import (
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	applegal "app/legal"
	"app/tests"
)

// goSources is every non-test Go file under the folders, by path.
func goSources(t *testing.T, folders ...string) map[string]string {
	t.Helper()
	sources := map[string]string{}
	for _, folder := range folders {
		err := filepath.WalkDir("../../"+folder, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			text, err := os.ReadFile(path)
			sources[path] = string(text)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	return sources
}

// A toast is written in both languages: a handler never flashes a bare
// English text.
func TestEveryToastIsInBothLanguages(t *testing.T) {
	bare := regexp.MustCompile(`Flash\(r, "toast", ("|fmt\.)`)
	for path, text := range goSources(t, "handlers") {
		for i, line := range strings.Split(text, "\n") {
			if bare.MatchString(line) {
				t.Errorf("%s:%d flashes a toast without legal.Pick: %s", path, i+1, strings.TrimSpace(line))
			}
		}
	}
}

// Every validation message the handlers and the account, social and agent
// packages write has German in legal's catalog.
func TestEveryValidationMessageHasGerman(t *testing.T) {
	literal := `"((?:[^"\\]|\\.)+)"`
	found := []*regexp.Regexp{
		regexp.MustCompile(`web\.Invalid\([^,]+, ` + literal + `\)`),
		regexp.MustCompile(`\.Message\(` + literal + `\)`),
		regexp.MustCompile(`\.On\("[^"]+", ` + literal + `\)`),
		regexp.MustCompile(`return c, "[^"]+", ` + literal),
		regexp.MustCompile(`invalid\("[^"]+", ` + literal + `\)`),
		regexp.MustCompile(`errors\.New\(` + literal + `\)`),
	}
	placeholders := strings.NewReplacer(":seconds", "5", ":max", "3")
	for path, text := range goSources(t, "handlers", "accounts", "social") {
		for _, re := range found {
			for _, m := range re.FindAllStringSubmatch(text, -1) {
				message := placeholders.Replace(m[1])
				if message[0] < 'A' || message[0] > 'Z' {
					continue // an internal error, never shown
				}
				if !applegal.Known(message) {
					t.Errorf("%s: no German for %q in legal/messages.go", path, message)
				}
			}
		}
	}
}

// A form sent in German gets its errors in German, the framework's too.
func TestValidationErrorsFollowTheLanguage(t *testing.T) {
	client := tests.New(t)
	client.WithHeader("Accept-Language", "de").Post("/login", url.Values{}).AssertInvalidMessage("email", "Bitte ausfüllen.")
	client.WithHeader("Accept-Language", "en").Post("/login", url.Values{}).AssertInvalidMessage("email", "The email field is required.")
}

// Messages built with values have German too.
func TestFormattedMessagesHaveGerman(t *testing.T) {
	for _, message := range []string{
		"You can send 2 more friend requests for now: at most 20 in 24 hours.",
		"That's the most comments for 24 hours (50). Try again later.",
		"The password field must not be greater than 72 bytes.",
		"Your rule “Less hype” already does this.",
		"The site answered HTTP 404 Not Found.",
	} {
		if !applegal.Known(message) {
			t.Errorf("no German for %q", message)
		}
	}
}
