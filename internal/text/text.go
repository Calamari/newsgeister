// Package text writes the sentences the app puts together from parts, such
// as a rule's explanation, in the reader's language. Each language has a
// message file in locales/ (en.toml is the source); a sentence is a
// template with named values, and a count picks the language's plural form
// (CLDR rules), so a language can order and inflect it its own way. A new
// language is a new file. ADR 0011 explains the choice.
package text

import (
	"embed"
	"fmt"
	"io/fs"
	"strings"
	"text/template"
	"unicode"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
	"github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

//go:embed locales/*.toml
var locales embed.FS

// Source is the language every message is written in first, and the one a
// message falls back to.
const Source = "en"

var bundle = load()

func load() *i18n.Bundle {
	b := i18n.NewBundle(language.English)
	b.RegisterUnmarshalFunc("toml", toml.Unmarshal)
	files, err := fs.Glob(locales, "locales/*.toml")
	if err != nil {
		panic(err)
	}
	for _, f := range files {
		if _, err := b.LoadMessageFileFS(locales, f); err != nil {
			panic(fmt.Errorf("text: %s: %w", f, err))
		}
	}

	return b
}

// Languages are the languages with a message file, the source first.
func Languages() []string {
	out := []string{Source}
	for _, tag := range bundle.LanguageTags() {
		if code := tag.String(); code != Source {
			out = append(out, code)
		}
	}

	return out
}

// Lang writes messages in one language.
type Lang struct {
	code      string
	localizer *i18n.Localizer
}

var matcher = language.NewMatcher(bundle.LanguageTags())

// In is the language code ("en", "de-AT"); a language without a file, or
// an empty code, is the source language.
func In(code string) Lang {
	tag, err := language.Parse(code)
	if err != nil || code == "" {
		tag = language.English
	}
	_, index, confidence := matcher.Match(tag)
	matched := language.English
	if confidence >= language.High {
		matched = bundle.LanguageTags()[index]
	}
	base, _ := matched.Base()

	return Lang{code: base.String(), localizer: i18n.NewLocalizer(bundle, base.String(), Source)}
}

// Code is the language's code, such as "de".
func (l Lang) Code() string { return l.code }

// T is the message id with the values in data (a map or a struct), such
// as T("rule.hide", nil) or T("why.often", map[string]any{"Source": name}).
func (l Lang) T(id string, data any) string {
	return l.localize(&i18n.LocalizeConfig{MessageID: id, TemplateData: data})
}

// N is the message id in the plural form for count, which data gets as
// .Count unless it sets its own.
func (l Lang) N(id string, count int, data map[string]any) string {
	if data == nil {
		data = map[string]any{}
	}
	if _, ok := data["Count"]; !ok {
		data["Count"] = count
	}

	return l.localize(&i18n.LocalizeConfig{MessageID: id, PluralCount: count, TemplateData: data})
}

func (l Lang) localize(c *i18n.LocalizeConfig) string {
	if l.localizer == nil {
		l = In(Source)
	}
	c.Funcs = funcs
	s, err := l.localizer.Localize(c)
	if s != "" {
		// A message missing in the language comes back in the source
		// language, with an error that says so.
		return s
	}
	if err != nil {
		// A missing message is a bug the locale tests catch; show its id
		// rather than nothing.
		return c.MessageID
	}

	return s
}

// List joins items the language's way: "a, b and c".
func (l Lang) List(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}

	return l.T("list.and", map[string]any{"Head": strings.Join(items[:len(items)-1], l.T("list.comma", nil)), "Last": items[len(items)-1]})
}

// LanguageName is a language's name in this language: "German", "Deutsch".
func (l Lang) LanguageName(code string) string {
	tag, err := language.Parse(code)
	if err != nil {
		return code
	}
	name := display.Languages(language.Make(l.code)).Name(tag)
	if name == "" {
		return code
	}
	if base, _ := tag.Base(); base.String() == "no" {
		// CLDR names "no" after Bokmål; an article's language "no" is
		// Norwegian of either written form.
		name, _, _ = strings.Cut(name, " ")
	}

	return name
}

// Quote puts s in the language's quotation marks.
func (l Lang) Quote(s string) string {
	return l.T("quote", map[string]any{"Text": s})
}

// funcs are what message templates may call: {{lower .Label}} for a name
// that reads lowercased mid-sentence in the language.
var funcs = template.FuncMap{"lower": lowerFirst}

func lowerFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}

	return string(unicode.ToLower(r)) + s[n:]
}

// SentenceCase capitalises the first letter.
func SentenceCase(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}

	return string(unicode.ToUpper(r)) + s[n:]
}
