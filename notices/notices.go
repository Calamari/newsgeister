// Package notices is the plain account email the privacy and moderation
// flows send: a heading, a few paragraphs and at most one button, in the
// person's language. The mail layout's footer carries the legal links.
package notices

import "go.laravel.com/mail"

// Email is one notice. Lines and After are paragraphs before and after the
// button; Button and URL may be empty.
type Email struct {
	Language string
	Subject  string
	Heading  string
	Lines    []string
	Button   string
	URL      string
	After    []string
}

type view struct {
	Lang    string
	Heading string
	Lines   []string
	Button  string
	URL     string
	After   []string
}

func (m Email) Build() mail.Message {
	lang := m.Language
	if lang != "de" {
		lang = "en"
	}

	return mail.Message{
		Subject: m.Subject,
		View:    "mails.notice",
		Data:    view{Lang: lang, Heading: m.Heading, Lines: m.Lines, Button: m.Button, URL: m.URL, After: m.After},
	}
}

// Pick returns de for German and en otherwise.
func Pick(lang, en, de string) string {
	if lang == "de" {
		return de
	}

	return en
}
