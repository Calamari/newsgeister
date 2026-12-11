package social

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"go.laravel.com/mail"
)

// SubjectTitleLength is the most characters of the article's title an
// invite's subject carries; the email shows the whole title.
const SubjectTitleLength = 80

// InviteEmail is the one email an invite sends: personal content only (the
// sender's handle, the article, their note, one line about NewsGeister),
// the link to accept and the opt-out, in the sender's summary language.
// The List-Unsubscribe headers (RFC 8058) let mail clients opt out in one
// click.
type InviteEmail struct {
	Language  string
	Sender    string
	Title     string
	Source    string
	Note      string
	AcceptURL string
	OptOutURL string
}

type inviteTexts struct {
	SubjectStory, SubjectPlain string
	HeadingStory, HeadingPlain string
	NoteLabel                  string
	About                      string
	Accept                     string
	OptOutText                 string
	OptOut                     string
	Expires                    string
}

var inviteLanguages = map[string]inviteTexts{
	"en": {
		SubjectStory: "@%s recommends “%s”",
		SubjectPlain: "@%s invites you to NewsGeister",
		HeadingStory: "@%s recommends this to you",
		HeadingPlain: "@%s invites you to NewsGeister",
		NoteLabel:    "@%s wrote:",
		About:        "NewsGeister is a news reader that scores stories for facts, hype and AI. Friends there recommend stories to each other.",
		Accept:       "Open the invite",
		OptOutText:   "Don't want email like this? One click and NewsGeister never emails this address again.",
		OptOut:       "Stop emails to this address",
		Expires:      "The invite works for 30 days.",
	},
	"de": {
		SubjectStory: "@%s empfiehlt dir „%s“",
		SubjectPlain: "@%s lädt dich zu NewsGeister ein",
		HeadingStory: "@%s empfiehlt dir das",
		HeadingPlain: "@%s lädt dich zu NewsGeister ein",
		NoteLabel:    "@%s schreibt:",
		About:        "NewsGeister ist ein Nachrichtenleser, der Artikel nach Fakten, Hype und KI bewertet. Freunde empfehlen sich dort gegenseitig Artikel.",
		Accept:       "Einladung öffnen",
		OptOutText:   "Du willst solche E-Mails nicht? Ein Klick, und NewsGeister schreibt dieser Adresse nie wieder.",
		OptOut:       "Keine E-Mails mehr an diese Adresse",
		Expires:      "Die Einladung gilt 30 Tage.",
	},
}

// inviteView is what the view mails.invite shows.
type inviteView struct {
	Lang      string
	Heading   string
	Title     string
	Source    string
	NoteLabel string
	Note      string
	About     string
	Accept    string
	AcceptURL string
	Expires   string
	OptOut    string
	OptOutTxt string
	OptOutURL string
}

func (m InviteEmail) texts() (string, inviteTexts) {
	if t, ok := inviteLanguages[m.Language]; ok {
		return m.Language, t
	}

	return "en", inviteLanguages["en"]
}

func (m InviteEmail) Build() mail.Message {
	lang, t := m.texts()
	subject := fmt.Sprintf(t.SubjectPlain, m.Sender)
	heading := fmt.Sprintf(t.HeadingPlain, m.Sender)
	if m.Title != "" {
		subject = fmt.Sprintf(t.SubjectStory, m.Sender, shorten(m.Title, SubjectTitleLength))
		heading = fmt.Sprintf(t.HeadingStory, m.Sender)
	}

	return mail.Message{
		Subject: subject,
		View:    "mails.invite",
		Data: inviteView{
			Lang: lang, Heading: heading, Title: m.Title, Source: m.Source,
			NoteLabel: fmt.Sprintf(t.NoteLabel, m.Sender), Note: m.Note,
			About: t.About, Accept: t.Accept, AcceptURL: m.AcceptURL, Expires: t.Expires,
			OptOut: t.OptOut, OptOutTxt: t.OptOutText, OptOutURL: m.OptOutURL,
		},
		Headers: map[string]string{
			"List-Unsubscribe":      "<" + m.OptOutURL + ">",
			"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
		},
	}
}

// shorten puts s on one line and cuts it to n characters, the last of
// them an ellipsis.
func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	runes := []rune(s)

	return strings.TrimRight(string(runes[:n-1]), " ,.;:-") + "…"
}
