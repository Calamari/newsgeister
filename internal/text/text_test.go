package text_test

import (
	"io/fs"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"

	"app/internal/text"
)

// messages flattens a message file to its ids, each with its forms
// ("other" for a plain message) and their text.
func messages(t *testing.T, file string) map[string]map[string]string {
	t.Helper()
	var raw map[string]any
	if _, err := toml.DecodeFile(file, &raw); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]string{}
	plural := []string{"zero", "one", "two", "few", "many", "other"}
	var walk func(prefix string, m map[string]any)
	walk = func(prefix string, m map[string]any) {
		forms := map[string]string{}
		for key, value := range m {
			switch v := value.(type) {
			case string:
				if slices.Contains(plural, key) {
					forms[key] = v
				} else {
					out[prefix+key] = map[string]string{"other": v}
				}
			case map[string]any:
				walk(prefix+key+".", v)
			}
		}
		if len(forms) > 0 {
			out[strings.TrimSuffix(prefix, ".")] = forms
		}
	}
	walk("", raw)

	return out
}

var field = regexp.MustCompile(`\{\{\s*\.(\w+)`)

func fields(s string) []string {
	var out []string
	for _, m := range field.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	slices.Sort(out)

	return slices.Compact(out)
}

// Every language has every message of the source, with "other" for a
// plural one, and uses only the values the source passes.
func TestEveryLanguageHasEveryMessage(t *testing.T) {
	source := messages(t, "locales/en.toml")
	files, err := fs.Glob(os.DirFS("."), "locales/*.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file == "locales/en.toml" {
			continue
		}
		other := messages(t, file)
		for _, id := range slices.Sorted(maps.Keys(source)) {
			forms, ok := other[id]
			if !ok {
				t.Errorf("%s has no %s", file, id)
				continue
			}
			if forms["other"] == "" {
				t.Errorf("%s: %s has no other form", file, id)
			}
			allowed := map[string]bool{"Count": true}
			for _, s := range source[id] {
				for _, f := range fields(s) {
					allowed[f] = true
				}
			}
			for _, s := range forms {
				for _, f := range fields(s) {
					if !allowed[f] {
						t.Errorf("%s: %s uses .%s, which the source doesn't pass", file, id, f)
					}
				}
			}
		}
		for id := range other {
			if _, ok := source[id]; !ok {
				t.Errorf("%s has %s, which en.toml doesn't", file, id)
			}
		}
	}
}

func TestLanguagesFallBackToTheSource(t *testing.T) {
	if got := text.In("fr").T("signal.ai", nil); got != "AI" {
		t.Errorf("fr signal.ai = %q, want the English", got)
	}
	if got := text.In("de-AT").T("signal.ai", nil); got != "KI" {
		t.Errorf("de-AT signal.ai = %q, want the German", got)
	}
	if got := text.In("").T("signal.ai", nil); got != "AI" {
		t.Errorf("empty language signal.ai = %q", got)
	}
}

func TestPluralsListsAndNames(t *testing.T) {
	en, de := text.In("en"), text.In("de")
	for _, tc := range []struct{ got, want string }{
		{en.N("agent.stories", 1, nil), "1 story"},
		{en.N("agent.stories", 3, nil), "3 stories"},
		{de.N("agent.stories", 3, nil), "3 Artikel"},
		{en.List([]string{"a", "b", "c"}), "a, b and c"},
		{de.List([]string{"a", "b"}), "a und b"},
		{de.LanguageName("en"), "Englisch"},
		{en.LanguageName("de"), "German"},
		{de.Quote("x"), "„x“"},
		{de.LanguageName("no"), "Norwegisch"},
		{text.In("fr").LanguageName("de"), "German"},
		{de.N("agent.storiesDative", 3, nil), "3 Artikeln"},
	} {
		if tc.got != tc.want {
			t.Errorf("got %q, want %q", tc.got, tc.want)
		}
	}
	if langs := text.Languages(); langs[0] != "en" || !slices.Contains(langs, "de") {
		t.Errorf("Languages = %v", langs)
	}
}
