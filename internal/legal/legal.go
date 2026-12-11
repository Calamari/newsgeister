// Package legal renders the legal pages (Impressum, privacy policy, terms)
// from their Markdown sources, knows the version of the terms, and picks
// the language of the guest pages. Framework-free; the root package legal
// adapts it to requests and config.
package legal

import (
	"bytes"
	"fmt"
	"io/fs"
	"strings"
	"text/template"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"golang.org/x/text/language"
)

// Languages are the languages of the guest pages, the first the default.
var Languages = []string{"en", "de"}

var matcher = language.NewMatcher([]language.Tag{language.English, language.German})

// Match picks the guest pages' language for an Accept-Language header.
func Match(acceptLanguage string) string {
	tags, _, err := language.ParseAcceptLanguage(acceptLanguage)
	if err != nil || len(tags) == 0 {
		return Languages[0]
	}
	_, index, confidence := matcher.Match(tags...)
	if confidence == language.No {
		return Languages[0]
	}

	return Languages[index]
}

// Supported reports whether lang is one of Languages.
func Supported(lang string) bool {
	for _, l := range Languages {
		if l == lang {
			return true
		}
	}

	return false
}

// Terms is a version of the terms of service.
type Terms struct {
	// Version is stored with each person's acceptance.
	Version string
	// Changes says what changed from the version before, per language; the
	// banner shows it to people who accepted an older version.
	Changes map[string]string
	// Blocking makes people who accepted an older version accept this one
	// before they go on (needed for a change to the paid terms only).
	Blocking bool
}

// CurrentTerms is the version in force. To publish new terms, change the
// Markdown in resources/legal and give this a new Version and Changes
// (docs/how-to/legal.md).
var CurrentTerms = Terms{
	Version: "2026-12-11",
	Changes: map[string]string{
		"en": "The first terms of NewsGeister.",
		"de": "Die ersten Nutzungsbedingungen von NewsGeister.",
	},
}

// Pages are the legal pages, by their path.
var Pages = []string{"impressum", "privacy", "terms"}

// Plain makes s plain text inside the pages' Markdown: every ASCII
// punctuation character is escaped, so a value from config can't become a
// link, emphasis, a heading or a list, and each line break becomes a hard
// line break, so an address keeps its lines.
func Plain(s string) string {
	var b strings.Builder
	for i, line := range strings.Split(s, "\n") {
		if i > 0 {
			b.WriteString("\\\n")
		}
		for _, r := range line {
			if r < utf8.RuneSelf && (unicode.IsPunct(r) || unicode.IsSymbol(r)) {
				b.WriteByte('\\')
			}
			b.WriteRune(r)
		}
	}

	return b.String()
}

// Placeholder marks a value that config doesn't set, so a local page shows
// clearly what is missing. Production renders no placeholder: the required
// values must be set, and an optional one that isn't is left out.
func Placeholder(name string) string {
	return "[" + name + " is not set]"
}

// stubMarker is the front matter that marks a page whose real text isn't
// written yet. Production refuses to start while a page has it, unless
// LEGAL_ALLOW_STUBS is true (docs/how-to/legal.md).
const stubMarker = "---\nstub: true\n---\n"

// source reads a page and strips its front matter, and reports whether
// it is marked as a stub.
func source(files fs.FS, lang, name string) (string, bool, error) {
	b, err := fs.ReadFile(files, lang+"/"+name+".md")
	if err != nil {
		return "", false, err
	}
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	if rest, ok := strings.CutPrefix(text, stubMarker); ok {
		return rest, true, nil
	}
	if strings.HasPrefix(text, "---\n") {
		return "", false, fmt.Errorf("legal: %s/%s.md has front matter other than %q", lang, name, strings.TrimSpace(stubMarker))
	}

	return text, false, nil
}

// Stubs are the pages in files, as "lang/name", that are still marked as
// stubs (or can't be read).
func Stubs(files fs.FS) []string {
	var stubs []string
	for _, lang := range Languages {
		for _, name := range Pages {
			if _, stub, err := source(files, lang, name); stub || err != nil {
				stubs = append(stubs, lang+"/"+name)
			}
		}
	}

	return stubs
}

// Render renders the page name in lang from the Markdown sources in files
// (resources/legal/<lang>/<name>.md), filling in data with text/template,
// and returns its HTML. Raw HTML in the sources is not passed through.
func Render(files fs.FS, lang, name string, data any) (string, error) {
	source, _, err := source(files, lang, name)
	if err != nil {
		return "", err
	}
	t, err := template.New(name).Funcs(funcs(lang)).Option("missingkey=error").Parse(string(source))
	if err != nil {
		return "", err
	}
	var md bytes.Buffer
	if err := t.Execute(&md, data); err != nil {
		return "", err
	}
	var out bytes.Buffer
	if err := goldmark.New(goldmark.WithExtensions(extension.Table)).Convert(md.Bytes(), &out); err != nil {
		return "", err
	}

	return out.String(), nil
}

// Title is a page's title: the first heading of its source.
func Title(files fs.FS, lang, name string) string {
	source, _, err := source(files, lang, name)
	if err != nil {
		return name
	}
	for line := range strings.Lines(source) {
		if title, ok := strings.CutPrefix(line, "# "); ok {
			return strings.TrimSpace(title)
		}
	}

	return name
}

func funcs(lang string) template.FuncMap {
	return template.FuncMap{
		"period": func(d time.Duration) string { return Period(lang, d) },
		"years":  func(n int) string { return plural(lang, n, "year", "years", "Jahr", "Jahre") },
	}
}

// Period writes a retention period in lang: "30 days", "1 hour", "1 Tag".
func Period(lang string, d time.Duration) string {
	switch {
	case d >= 24*time.Hour && d%(24*time.Hour) == 0:
		return plural(lang, int(d/(24*time.Hour)), "day", "days", "Tag", "Tage")
	case d >= time.Hour && d%time.Hour == 0:
		return plural(lang, int(d/time.Hour), "hour", "hours", "Stunde", "Stunden")
	default:
		return plural(lang, int(d/time.Minute), "minute", "minutes", "Minute", "Minuten")
	}
}

func plural(lang string, n int, one, many, eins, mehrere string) string {
	word := many
	if lang == "de" {
		word = mehrere
		if n == 1 {
			word = eins
		}
	} else if n == 1 {
		word = one
	}

	return fmt.Sprintf("%d %s", n, word)
}
