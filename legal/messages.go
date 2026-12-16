package legal

import (
	"context"
	"errors"
	"regexp"

	"go.laravel.com/web"
)

// german holds the German for the messages the app shows that are written
// in English where the language isn't known: validation messages (the
// framework's, the rules' own and the handlers'), errors from packages
// that don't know the request, and the agent's stored notices. Text a
// handler writes for a toast or a prop uses Pick instead.
var german = map[string]string{
	// Laravel for Go.
	"These credentials do not match our records.": "Diese Zugangsdaten passen zu keinem Konto.",
	"This password reset token is invalid.":       "Dieser Link zum Zurücksetzen gilt nicht mehr.",

	// Accounts and sign-up.
	"Please accept the terms to create an account.":                                   "Bitte akzeptiere die Nutzungsbedingungen, um ein Konto anzulegen.",
	"This handle is taken.":                                                           "Dieser Handle ist vergeben.",
	"A handle has 3 to 30 characters.":                                                "Ein Handle hat 3 bis 30 Zeichen.",
	"A handle has only letters, digits and _.":                                        "Ein Handle besteht nur aus Buchstaben, Ziffern und _.",
	"This handle is reserved.":                                                        "Dieser Handle ist reserviert.",
	"This address belongs to another account.":                                        "Diese Adresse gehört zu einem anderen Konto.",
	"That isn't your current password.":                                               "Das ist nicht dein aktuelles Passwort.",
	"That isn't your password.":                                                       "Das ist nicht dein Passwort.",
	"This password is too easy to guess. Try a longer one, or a few unrelated words.": "Dieses Passwort ist zu leicht zu erraten. Nimm ein längeres oder ein paar Wörter, die nichts miteinander zu tun haben.",
	"Sign in with your provider again first.":                                         "Melde dich zuerst noch einmal bei deinem Anbieter an.",
	"Too many sign-in attempts. Please try again in a minute.":                        "Zu viele Anmeldeversuche. Bitte versuch es in einer Minute noch einmal.",

	// Friends, invites and recommendations.
	"This invite was already used, or has expired. Ask for a new one.":       "Diese Einladung wurde schon benutzt oder ist abgelaufen. Bitte um eine neue.",
	"You blocked this person. Unblock them in Settings first.":               "Du hast diese Person blockiert. Heb die Blockierung zuerst in den Einstellungen auf.",
	"There is no one with this handle.":                                      "Niemand hat diesen Handle.",
	"Enter the address to invite.":                                           "Gib die Adresse ein, die du einladen willst.",
	"Pick at least one friend or address, or make it public.":                "Wähl mindestens eine Person oder Adresse, oder mach es öffentlich.",
	"You can change your handle once a day.":                                 "Du kannst deinen Handle einmal am Tag ändern.",
	"You have checked many addresses in a short time. Please wait a little.": "Du hast in kurzer Zeit viele Adressen geprüft. Bitte warte ein wenig.",

	// Contact, reports and objections.
	"Give your email address, so we can answer.":                                       "Gib deine E-Mail-Adresse an, damit wir antworten können.",
	"The contact form isn't set up: LEGAL_EMAIL is not set.":                           "Das Kontaktformular ist nicht eingerichtet: LEGAL_EMAIL fehlt.",
	"Say why the decision is wrong.":                                                   "Schreib, warum die Entscheidung falsch ist.",
	"Explain why the content is illegal or breaks the terms.":                          "Erkläre, warum der Inhalt rechtswidrig ist oder gegen die Nutzungsbedingungen verstößt.",
	"Give the address of the page.":                                                    "Gib die Adresse der Seite an.",
	"Give the address of a page on NewsGeister.":                                       "Gib die Adresse einer Seite auf NewsGeister an.",
	"Confirm that your report is accurate and complete to the best of your knowledge.": "Bestätige, dass deine Meldung nach bestem Wissen richtig und vollständig ist.",

	// Adding a source: the discovery job's messages.
	"This address points to a private or local network. NewsGeister only reads public websites.":        "Diese Adresse zeigt in ein privates oder lokales Netz. NewsGeister liest nur öffentliche Websites.",
	"That is not a web address. It should start with https:// or http://.":                              "Das ist keine Webadresse. Sie sollte mit https:// oder http:// beginnen.",
	"The site's robots.txt asks robots not to read this address, so we leave it alone.":                 "Die robots.txt der Seite bittet Robots, diese Adresse nicht zu lesen, also lassen wir sie in Ruhe.",
	"We found no RSS or Atom feed at this address. If you know the feed's address, paste that instead.": "Unter dieser Adresse haben wir keinen RSS- oder Atom-Feed gefunden. Wenn du die Adresse des Feeds kennst, füg stattdessen die ein.",
	"The page is too large for us to read.":                                                             "Die Seite ist zu groß für uns.",
	"We couldn't reach this address. Check it and try again.":                                           "Wir konnten diese Adresse nicht erreichen. Prüf sie und versuch es noch einmal.",
	"We couldn't check this address just now. Please try again.":                                        "Wir konnten diese Adresse gerade nicht prüfen. Bitte versuch es noch einmal.",

	// Settings, rules and the agent.
	"Pick a time from the list.":                                            "Wähl eine Uhrzeit aus der Liste.",
	"Pick a time between 05:00 and 11:00.":                                  "Wähl eine Uhrzeit zwischen 05:00 und 11:00.",
	"Pick 5, 7 or 10 stories.":                                              "Wähl 5, 7 oder 10 Artikel.",
	"Pick a timezone from the list.":                                        "Wähl eine Zeitzone aus der Liste.",
	"The Digest isn't in your plan.":                                        "Der Digest ist nicht in deinem Tarif.",
	"This presentation style comes with the paid plan.":                     "Diese Darstellung gibt es im bezahlten Tarif.",
	"Recommending to only some people by default comes with the paid plan.": "Standardmäßig nur an einige Leute zu empfehlen, gibt es im bezahlten Tarif.",
	"The rule needs a name.":                                                "Die Regel braucht einen Namen.",
	"Write a message, or pick a quick answer.":                              "Schreib eine Nachricht oder wähl eine schnelle Antwort.",
	"The agent is still answering your last message.":                       "Der Agent beantwortet noch deine letzte Nachricht.",
	"That was a lot of messages in a short time. Please wait a little.":     "Das waren viele Nachrichten in kurzer Zeit. Bitte warte ein wenig.",
	"Please confirm this first.":                                            "Bitte bestätige das zuerst.",
	"You no longer follow this source.":                                     "Du folgst dieser Quelle nicht mehr.",
	"Written messages need the language model agent, which isn't set up here. The quick answers work without it.":                                                         "Geschriebene Nachrichten brauchen den Agenten mit Sprachmodell, der hier nicht eingerichtet ist. Die schnellen Antworten gehen ohne ihn.",
	"The agent couldn't answer just now. Try again in a moment, or use the quick answers.":                                                                                "Der Agent konnte gerade nicht antworten. Versuch es gleich noch einmal oder nimm die schnellen Antworten.",
	"The agent can't help with that. The quick answers still work.":                                                                                                       "Dabei kann der Agent nicht helfen. Die schnellen Antworten gehen weiterhin.",
	"The agent's answer got too long and was cut off. Try asking for less at once, or use the quick answers.":                                                             "Die Antwort des Agenten wurde zu lang und abgeschnitten. Frag nach weniger auf einmal oder nimm die schnellen Antworten.",
	"The assistant is unavailable right now. The quick answers still work.":                                                                                               "Der Assistent ist gerade nicht erreichbar. Die schnellen Antworten gehen weiterhin.",
	"Thanks. The story goes to the score review, where an admin looks at its scores again. If you like, write what seems wrong and send it: it goes along with the flag.": "Danke. Der Artikel geht in die Bewertungsprüfung, wo sich jemand aus dem Admin-Team seine Werte noch einmal ansieht. Wenn du magst, schreib, was falsch wirkt, und schick es ab: Es geht mit der Markierung mit.",
	"Your note goes along with the flag. Thanks.":                                                                                                                         "Deine Notiz geht mit der Markierung mit. Danke.",
	"Too much hype":         "Zu viel Hype",
	"Looks machine-written": "Wirkt maschinell geschrieben",
	"Not my topic":          "Nicht mein Thema",
	"The score seems wrong": "Die Bewertung wirkt falsch",
	"Bad source":            "Schlechte Quelle",

	// Admin.
	"All active labels are in use; turn another one off first.": "Alle aktiven Labels sind belegt; schalte zuerst ein anderes ab.",
	"This label was merged already.":                            "Dieses Label wurde schon zusammengeführt.",
	"Choose another active label to merge into.":                "Wähl ein anderes aktives Label zum Zusammenführen.",
	"A title is plain words, without links.":                    "Ein Titel besteht aus einfachen Wörtern, ohne Links.",
	"A translation needs a description.":                        "Eine Übersetzung braucht eine Beschreibung.",
	"The rubric's own labels can't be merged away.":             "Die Labels der Rubrik selbst lassen sich nicht in ein anderes zusammenführen.",
	"Pick a ground for this basis.":                             "Wähl einen Tatbestand für diese Rechtsgrundlage.",
	"Write the facts: the author gets them.":                    "Schreib den Sachverhalt auf: Die Person, die es geschrieben hat, bekommt ihn.",
	"The label is unknown.":                                     "Das Label ist unbekannt.",
	"The article doesn't exist.":                                "Den Artikel gibt es nicht.",

	// Admin: expanders (ADR 0012).
	"A pattern starts with the site's host, such as tldr.tech/tech/.":    "Ein Muster beginnt mit dem Host der Seite, etwa tldr.tech/tech/.",
	"Try this version on a page first.":                                  "Probier diese Version zuerst an einer Seite aus.",
	"Pick a version of this expander.":                                   "Wähl eine Version dieses Expanders.",
	"Pick a stored page.":                                                "Wähl eine gespeicherte Seite.",
	"Enter the page's full address, starting with https://.":             "Gib die vollständige Adresse der Seite ein, beginnend mit https://.",
	"Pick a stored page or enter an address.":                            "Wähl eine gespeicherte Seite oder gib eine Adresse ein.",
	"This page reserves text and data mining, so it isn’t read.":         "Diese Seite behält sich Text- und Data-Mining vor, darum wird sie nicht gelesen.",
	"This address isn’t a web page.":                                     "Diese Adresse ist keine Webseite.",
	"This page is no longer stored.":                                     "Diese Seite ist nicht mehr gespeichert.",
	"Switch a version on first.":                                         "Schalte zuerst eine Version ein.",
	"The assistant’s model is not configured.":                           "Das Modell des Assistenten ist nicht eingerichtet.",
	"You asked the assistant for many drafts today. Try again tomorrow.": "Du hast den Assistenten heute um viele Entwürfe gebeten. Versuch es morgen wieder.",
	"The assistant is still writing the last draft.":                     "Der Assistent schreibt noch am letzten Entwurf.",
	"Pick the version to adapt.":                                         "Wähl die Version, die angepasst werden soll.",
}

type pattern struct {
	re     *regexp.Regexp
	german string
}

// patterns are messages with a value in them. The framework's messages name
// the field; the form shows them next to the field, so the German leaves
// the name out.
var patterns = []pattern{
	{regexp.MustCompile(`^The .+ field is required\.$`), "Bitte ausfüllen."},
	{regexp.MustCompile(`^The .+ field must be accepted\.$`), "Bitte bestätigen."},
	{regexp.MustCompile(`^The .+ field must be a valid email address\.$`), "Bitte gib eine gültige E-Mail-Adresse ein."},
	{regexp.MustCompile(`^The .+ field must be at least (\d+) characters\.$`), "Mindestens $1 Zeichen."},
	{regexp.MustCompile(`^The .+ field must not be greater than (\d+) characters\.$`), "Höchstens $1 Zeichen."},
	{regexp.MustCompile(`^The .+ field must be between (\d+) and (\d+) characters\.$`), "$1 bis $2 Zeichen."},
	{regexp.MustCompile(`^The .+ field must be at least (\d+)\.$`), "Mindestens $1."},
	{regexp.MustCompile(`^The .+ field must not be greater than (\d+)\.$`), "Höchstens $1."},
	{regexp.MustCompile(`^The .+ field must be between (\d+) and (\d+)\.$`), "Zwischen $1 und $2."},
	{regexp.MustCompile(`^The .+ field must have at least (\d+) items\.$`), "Mindestens $1 Einträge."},
	{regexp.MustCompile(`^The .+ field must not have more than (\d+) items\.$`), "Höchstens $1 Einträge."},
	{regexp.MustCompile(`^The .+ field must have between (\d+) and (\d+) items\.$`), "$1 bis $2 Einträge."},
	{regexp.MustCompile(`^The selected .+ is invalid\.$`), "Diese Auswahl gibt es nicht."},
	{regexp.MustCompile(`^The .+ field is invalid\.$`), "Diese Angabe passt nicht."},
	{regexp.MustCompile(`^The .+ field must be (?:an integer|a number)\.$`), "Bitte gib eine Zahl ein."},
	{regexp.MustCompile(`^The .+ field must be true or false\.$`), "Bitte wähl Ja oder Nein."},
	{regexp.MustCompile(`^The .+ field must be a string\.$`), "Bitte gib einen Text ein."},
	{regexp.MustCompile(`^The site answered (.+)\.$`), "Die Seite hat mit $1 geantwortet."},
	{regexp.MustCompile(`^The .+ field must not be greater than (\d+) bytes\.$`), "Höchstens $1 Bytes."},
	{regexp.MustCompile(`^You can send (\d+) more recommendations for now: at most (\d+) in 24 hours\.$`), "Du kannst gerade noch $1 Empfehlungen schicken: höchstens $2 in 24 Stunden."},
	{regexp.MustCompile(`^You can send (\d+) more emails for now: at most (\d+) in 24 hours\.$`), "Du kannst gerade noch $1 E-Mails schicken: höchstens $2 in 24 Stunden."},
	{regexp.MustCompile(`^You can send (\d+) more friend requests for now: at most (\d+) in 24 hours\.$`), "Du kannst gerade noch $1 Freundschaftsanfragen schicken: höchstens $2 in 24 Stunden."},
	{regexp.MustCompile(`^You can send (\d+) more comments for now: at most (\d+) in 24 hours\.$`), "Du kannst gerade noch $1 Kommentare schreiben: höchstens $2 in 24 Stunden."},
	{regexp.MustCompile(`^That's the most recommendations for 24 hours \((\d+)\)\. Try again later\.$`), "Mehr Empfehlungen gehen in 24 Stunden nicht ($1). Versuch es später noch einmal."},
	{regexp.MustCompile(`^That's the most emails for 24 hours \((\d+)\)\. Try again later\.$`), "Mehr E-Mails gehen in 24 Stunden nicht ($1). Versuch es später noch einmal."},
	{regexp.MustCompile(`^That's the most friend requests for 24 hours \((\d+)\)\. Try again later\.$`), "Mehr Freundschaftsanfragen gehen in 24 Stunden nicht ($1). Versuch es später noch einmal."},
	{regexp.MustCompile(`^That's the most comments for 24 hours \((\d+)\)\. Try again later\.$`), "Mehr Kommentare gehen in 24 Stunden nicht ($1). Versuch es später noch einmal."},
	{regexp.MustCompile(`^Too many attempts\. Try again in (\d+) seconds\.$`), "Zu viele Versuche. Versuch es in $1 Sekunden noch einmal."},
	{regexp.MustCompile(`^You sent a lot of messages\. Try again in (\d+) seconds\.$`), "Du hast viele Nachrichten geschickt. Versuch es in $1 Sekunden noch einmal."},
	{regexp.MustCompile(`^We sent you a few links already\. Try again in (\d+) seconds\.$`), "Wir haben dir schon ein paar Links geschickt. Versuch es in $1 Sekunden noch einmal."},
	{regexp.MustCompile(`^Send it to at most (\d+) email addresses\.$`), "Schick es an höchstens $1 E-Mail-Adressen."},
	{regexp.MustCompile(`^Send it to at most (\d+) addresses at once\.$`), "Schick es an höchstens $1 Adressen auf einmal."},
	{regexp.MustCompile(`^“(.+)” isn't an email address\.$`), "„$1“ ist keine E-Mail-Adresse."},
	{regexp.MustCompile(`^A note has at most (\d+) characters\.$`), "Eine Notiz hat höchstens $1 Zeichen."},
	{regexp.MustCompile(`^You wrote a lot of comments\. Try again in (\d+) seconds\.$`), "Du hast viele Kommentare geschrieben. Versuch es in $1 Sekunden noch einmal."},
	{regexp.MustCompile(`^You sent a lot of reports\. Try again in (\d+) seconds\.$`), "Du hast viele Meldungen geschickt. Versuch es in $1 Sekunden noch einmal."},
	{regexp.MustCompile(`^You have (\d+) open links\. Take one back first\.$`), "Du hast $1 offene Links. Nimm zuerst einen zurück."},
	{regexp.MustCompile(`^A comment has 1 to (\d+) characters\.$`), "Ein Kommentar hat 1 bis $1 Zeichen."},
	{regexp.MustCompile(`^Type your handle, (.+), to confirm\.$`), "Tipp zur Bestätigung deinen Handle ein: $1."},
	{regexp.MustCompile(`^You can ask for your data once a day\. Try again after (.+) UTC\.$`), "Du kannst deine Daten einmal am Tag anfordern. Versuch es wieder nach $1 UTC."},
	{regexp.MustCompile(`^You've sent the agent (\d+) messages today, the most there can be\. The quick answers still work\.$`), "Du hast dem Agenten heute $1 Nachrichten geschickt, mehr geht nicht. Die schnellen Antworten gehen weiterhin."},
	{regexp.MustCompile(`^Your rules can add at most (\d+) new labels a day; use an existing label for now\.$`), "Deine Regeln können höchstens $1 neue Labels am Tag anlegen; nimm vorerst ein vorhandenes Label."},
	{regexp.MustCompile(`^No new labels can be added right now \(at most (\d+)\); use an existing label\.$`), "Gerade können keine neuen Labels dazukommen (höchstens $1); nimm ein vorhandenes Label."},
	{regexp.MustCompile(`^You have (\d+) rules, the most there can be; delete one first\.$`), "Du hast $1 Regeln, mehr geht nicht; lösch zuerst eine."},
	{regexp.MustCompile(`^Your rule “(.+)” already does this\.$`), "Deine Regel „$1“ macht das schon."},
	{regexp.MustCompile(`^The label (\S+) is turned off\.$`), "Das Label $1 ist abgeschaltet."},
	{regexp.MustCompile(`^The label (\S+) doesn't exist; a new label needs a one-sentence definition\.$`), "Das Label $1 gibt es nicht; ein neues Label braucht eine Definition in einem Satz."},
	{regexp.MustCompile(`^The name is longer than (\d+) characters\.$`), "Der Name ist länger als $1 Zeichen."},
}

// Translate returns message in the request's language: the German from the
// catalog, or message itself when the request is English or the catalog
// has no German for it.
func Translate(ctx context.Context, message string) string {
	if Lang(ctx) != "de" {
		return message
	}

	return German(message)
}

// German is the catalog's German for message, or message itself.
func German(message string) string {
	if de, ok := german[message]; ok {
		return de
	}
	for _, p := range patterns {
		if p.re.MatchString(message) {
			return p.re.ReplaceAllString(message, p.german)
		}
	}

	return message
}

// Known reports whether the catalog has German for message.
func Known(message string) bool {
	return German(message) != message
}

// TranslateErrors is the app's web.Errors.Render: it puts a validation
// error's messages into the request's language before the framework shows
// them, and leaves the rendering to the framework.
func TranslateErrors(r *web.Request, err error) *web.Response {
	var invalid *web.InputError
	if Lang(r) != "de" || !errors.As(err, &invalid) {
		return nil
	}
	for i, field := range invalid.Fields {
		messages := make([]string, len(field.Messages))
		for j, m := range field.Messages {
			messages[j] = German(m)
		}
		invalid.Fields[i].Messages = messages
	}

	return nil
}
