package digest

import (
	"fmt"
	"html/template"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/mail"

	"app/internal/domain"
)

// Email is The Digest email: the person's top new stories in the
// order of their stream, the recommendations that reached them, and a
// footer that says why they get it, with links to change the time and to
// unsubscribe in one click (RFC 8058).
type Email struct {
	Language string
	// Now is when it is made, in the person's timezone.
	Now     time.Time
	Stories []EmailStory
	// Recommendations are up to three of the RecommendationCount new ones.
	Recommendations     []EmailRecommendation
	RecommendationCount int
	FriendsURL          string
	SettingsURL         string
	UnsubscribeURL      string
	// LegalURLs are the Impressum, the privacy policy and the terms, for
	// the footer.
	LegalURLs []string
}

// EmailStory is a story of the email.
type EmailStory struct {
	Title, Source string
	// At is when it was published, in the person's timezone.
	At time.Time
	// What is the summary, or the excerpt when there is none. Language is
	// the article's ("" when unknown), WhatLanguage What's.
	What                   string
	Language, WhatLanguage string
	Signals                domain.Signals
	// Why is empty when the person turned "Show Why?" off.
	Why string
	URL string
}

// EmailRecommendation is a recommendation the email mentions.
type EmailRecommendation struct {
	From, Title string
}

type emailTexts struct {
	SubjectMore, SubjectOne string
	// SubjectRecsOne and SubjectRecsMany are the subject when no story is
	// new but friends recommended something.
	SubjectRecsOne, SubjectRecsMany string
	Heading                         string
	Intro                           string
	NoStories                       string
	WhyLabel                        string
	Facts, Hype, AI                 string
	NotScored, Unsure               string
	Yesterday                       string
	RecsHeading                     string
	RecsOne, RecsMany               string
	RecsMore                        string
	RecsLink                        string
	Reason                          string
	ChangeTime                      string
	Unsubscribe                     string
	Weekdays                        [7]string
	Months                          [12]string
	// ShortMonths are the months' usual short forms (German ones carry
	// their own dot where they have one: "Jan.", "Mai").
	ShortMonths [12]string
	// Legal are the footer's labels of the Impressum, privacy and terms.
	Legal      [3]string
	DateFormat string
	ShortDate  string
}

var emailLanguages = map[string]emailTexts{
	"en": {
		SubjectMore:     "The Digest: %s and %d more",
		SubjectOne:      "The Digest: %s",
		SubjectRecsOne:  "The Digest: 1 new recommendation from a friend",
		SubjectRecsMany: "The Digest: %d new recommendations from friends",
		Heading:         "The Digest",
		Intro:           "The top new stories from your sources, in the order your stream ranks them.",
		NoStories:       "No new stories from your sources since your last digest.",
		WhyLabel:        "Why?",
		Facts:           "Facts", Hype: "Hype", AI: "AI",
		NotScored: "not scored", Unsure: "unsure",
		Yesterday:   "yesterday",
		RecsHeading: "Recommended to you",
		RecsOne:     "1 new recommendation from a friend.",
		RecsMany:    "%d new recommendations from friends.",
		RecsMore:    "and %d more",
		RecsLink:    "Open Friends",
		Reason:      "You get this email because you turned on The Digest.",
		ChangeTime:  "Change the time",
		Unsubscribe: "Unsubscribe",
		Weekdays:    [7]string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"},
		Months:      [12]string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
		ShortMonths: [12]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"},
		Legal:       [3]string{"Legal notice", "Privacy", "Terms"},
		DateFormat:  "%[1]s, %[2]d %[3]s",
		ShortDate:   "%d %s, %s",
	},
	"de": {
		SubjectMore:     "Der Digest: %s und %d weitere",
		SubjectOne:      "Der Digest: %s",
		SubjectRecsOne:  "Der Digest: 1 neue Empfehlung von einem Freund",
		SubjectRecsMany: "Der Digest: %d neue Empfehlungen von Freunden",
		Heading:         "Der Digest",
		Intro:           "Die neuen Top-Artikel deiner Quellen, in der Reihenfolge deines Streams.",
		NoStories:       "Seit deinem letzten Digest gibt es keine neuen Artikel aus deinen Quellen.",
		WhyLabel:        "Warum?",
		Facts:           "Fakten", Hype: "Hype", AI: "KI",
		NotScored: "nicht bewertet", Unsure: "unsicher",
		Yesterday:   "gestern",
		RecsHeading: "Für dich empfohlen",
		RecsOne:     "1 neue Empfehlung von einem Freund.",
		RecsMany:    "%d neue Empfehlungen von Freunden.",
		RecsMore:    "und %d weitere",
		RecsLink:    "Freunde öffnen",
		Reason:      "Du bekommst diese E-Mail, weil du den Digest eingeschaltet hast.",
		ChangeTime:  "Uhrzeit ändern",
		Unsubscribe: "Abbestellen",
		Weekdays:    [7]string{"Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"},
		Months:      [12]string{"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"},
		ShortMonths: [12]string{"Jan.", "Feb.", "März", "Apr.", "Mai", "Juni", "Juli", "Aug.", "Sept.", "Okt.", "Nov.", "Dez."},
		Legal:       [3]string{"Impressum", "Datenschutz", "Nutzungsbedingungen"},
		DateFormat:  "%[1]s, %[2]d. %[3]s",
		ShortDate:   "%d. %s, %s",
	},
}

// SubjectTitleLength is the most characters of the top story's title the
// subject carries.
const SubjectTitleLength = 80

// emailView is what the views mails.digest (HTML and text) show.
type emailView struct {
	Lang      string
	Preheader string
	Heading   string
	Date      string
	Intro     string
	WhyLabel  string
	Stories   []storyView
	Recs      *recsView
	Reason    string
	Change    string
	Settings  string
	Unsub     string
	UnsubURL  string
	Legal     []legalLink
	S         styles
	Dark      template.CSS
}

type legalLink struct{ Label, URL string }

type storyView struct {
	Title, Source, Time, What, Why, URL string
	// Lang and WhatLang are the languages of the title and of What, for
	// their lang attributes.
	Lang, WhatLang string
	Signals        []signalView
	// SignalText is the signals as one line, for the text part.
	SignalText string
}

type signalView struct {
	Label string
	// Width is the bar's length in percent, 0 without a known value.
	Width  int
	Rest   int
	Fill   template.CSS
	Class  string
	Text   string
	Scored bool
}

type recsView struct {
	Heading string
	Count   string
	Items   []EmailRecommendation
	More    string
	Link    string
	URL     string
}

func (m Email) texts() (string, emailTexts) {
	if t, ok := emailLanguages[m.Language]; ok {
		return m.Language, t
	}

	return "en", emailLanguages["en"]
}

// Subject is the email's subject: the top story's title and how many more
// follow, or how many recommendations came when no story is new. Plain
// words, no emoji.
func (m Email) Subject() string {
	_, t := m.texts()
	if len(m.Stories) == 0 {
		switch {
		case m.RecommendationCount == 1:
			return t.SubjectRecsOne
		case m.RecommendationCount > 1:
			return fmt.Sprintf(t.SubjectRecsMany, m.RecommendationCount)
		}

		return t.Heading
	}
	title := shorten(m.Stories[0].Title, SubjectTitleLength)
	if len(m.Stories) == 1 {
		return fmt.Sprintf(t.SubjectOne, title)
	}

	return fmt.Sprintf(t.SubjectMore, title, len(m.Stories)-1)
}

// oneLine collapses the runs of white space in s (line breaks and tabs
// from feeds) into single spaces, so the text part keeps its layout.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	runes := []rune(s)

	return strings.TrimRight(string(runes[:n-1]), " ,.;:-") + "…"
}

func (m Email) Build() mail.Message {
	lang, t := m.texts()
	view := emailView{
		Lang:     lang,
		Heading:  t.Heading,
		Date:     fmt.Sprintf(t.DateFormat, t.Weekdays[m.Now.Weekday()], m.Now.Day(), t.Months[m.Now.Month()-1]),
		Intro:    t.Intro,
		WhyLabel: t.WhyLabel,
		Reason:   t.Reason,
		Change:   t.ChangeTime,
		Settings: m.SettingsURL,
		Unsub:    t.Unsubscribe,
		UnsubURL: m.UnsubscribeURL,
		S:        emailStyles,
		Dark:     darkCSS,
	}
	for i, url := range m.LegalURLs {
		if i < len(t.Legal) {
			view.Legal = append(view.Legal, legalLink{Label: t.Legal[i], URL: url})
		}
	}
	var titles []string
	for _, s := range m.Stories {
		view.Stories = append(view.Stories, m.story(t, s))
		titles = append(titles, s.Title)
	}
	view.Preheader = shorten(strings.Join(titles, " · "), 140)
	if m.RecommendationCount > 0 {
		r := &recsView{Heading: t.RecsHeading, Count: t.RecsOne, Link: t.RecsLink, URL: m.FriendsURL}
		for _, rec := range m.Recommendations {
			r.Items = append(r.Items, EmailRecommendation{From: oneLine(rec.From), Title: oneLine(rec.Title)})
		}
		if m.RecommendationCount > 1 {
			r.Count = fmt.Sprintf(t.RecsMany, m.RecommendationCount)
		}
		if more := m.RecommendationCount - len(m.Recommendations); more > 0 {
			r.More = fmt.Sprintf(t.RecsMore, more)
		}
		view.Recs = r
	}
	if len(m.Stories) == 0 {
		view.Intro = t.NoStories
		if view.Recs != nil {
			view.Preheader = view.Recs.Count
		}
	}

	return mail.Message{
		Subject:  m.Subject(),
		View:     "mails.digest",
		TextView: "mails.digest",
		Data:     view,
		Headers: map[string]string{
			"List-Unsubscribe":      "<" + m.UnsubscribeURL + ">",
			"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
		},
	}
}

func (m Email) story(t emailTexts, s EmailStory) storyView {
	v := storyView{Title: oneLine(s.Title), Source: oneLine(s.Source), What: oneLine(s.What), Lang: s.Language, WhatLang: s.WhatLanguage, Why: oneLine(s.Why), URL: s.URL, Time: m.clock(t, s.At)}
	bars := []struct {
		label  string
		value  *int
		unsure bool
		fill   template.CSS
		class  string
	}{
		{t.Facts, s.Signals.Facts, false, emailStyles.FillFacts, "ng-facts"},
		{t.Hype, s.Signals.Hype, false, emailStyles.FillHype, "ng-hype"},
		{t.AI, s.Signals.AI, s.Signals.AIUnsure, emailStyles.FillAI, "ng-ai"},
	}
	var texts []string
	for _, b := range bars {
		sv := signalView{Label: b.label, Fill: b.fill, Class: b.class, Rest: 100}
		switch {
		case b.value == nil:
			sv.Text = t.NotScored
		case b.unsure:
			sv.Text = t.Unsure
		default:
			sv.Scored = true
			sv.Width = max(1, min(100, *b.value))
			sv.Rest = 100 - sv.Width
			sv.Text = fmt.Sprint(*b.value)
		}
		v.Signals = append(v.Signals, sv)
		texts = append(texts, b.label+" "+sv.Text)
	}
	v.SignalText = strings.Join(texts, " · ")

	return v
}

// clock says when a story was published: the time for today, "yesterday"
// and the time, or the date and the time.
func (m Email) clock(t emailTexts, at time.Time) string {
	at = at.In(m.Now.Location())
	hm := at.Format("15:04")
	ny, nm, nd := m.Now.Date()
	y, mo, d := at.Date()
	switch {
	case y == ny && mo == nm && d == nd:
		return hm
	case at.Format(time.DateOnly) == m.Now.AddDate(0, 0, -1).Format(time.DateOnly):
		return t.Yesterday + " " + hm
	}

	return fmt.Sprintf(t.ShortDate, d, t.ShortMonths[mo-1], hm)
}
