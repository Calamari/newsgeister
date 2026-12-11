// Package moderation tells the people involved in a report what happens
// to it (Art. 16 and 17 DSA; docs/how-to/moderation.md):
//
//   - the reporter gets a confirmation of receipt, and the decision with
//     the way to object to it;
//   - the author of content that is hidden gets a statement of reasons:
//     what was done, on which basis, the facts, that no automated means
//     decided, and the ways to object;
//   - the reporter and the author may each object once to each decision
//     (Art. 20, done although Art. 19 exempts small enterprises: it is
//     one form and one admin decision); the outcome is recorded and sent
//     to the objector, and a reversal is a new decision, which can be
//     objected to again;
//   - a decision is the content's: it applies to every report of the
//     same note or comment (store.DecideReport).
//
// A reporter's address is used for the confirmation and the decision
// only, then dropped from the report. Mail to an address the reporter
// typed in (not an account's, so never confirmed) carries nothing the
// reporter wrote: not the location, not the explanation; mail to an
// account carries the page's path on NewsGeister, nothing else of it.
package moderation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/mail"
	"go.laravel.com/urls"

	"app/internal/domain"
	"app/internal/store"
	"app/limits"
	"app/notices"
	"app/services"
)

// MailQueue is where the notifications go out (account mail).
const MailQueue = "mail"

// DecideWithin is the app's own target for a decision: the admin page
// marks reports older than this as overdue. The DSA asks for "timely"
// decisions without a number.
const DecideWithin = 7 * domain.Day

// ObjectionWindow is how long a decision can be objected to (Art. 20 (1)
// DSA: at least six months).
const ObjectionWindow = 183 * domain.Day

// Parties of a report who may object.
const (
	PartyReporter = "reporter"
	PartyAuthor   = "author"
)

// Grounds are the grounds an admin picks from for a decision, by basis:
// the law (illegal content) or the terms (section 4).
var Grounds = map[string][]string{
	"law": {
		"Insult, defamation or slander (§§ 185–187 StGB)",
		"Incitement to hatred (§ 130 StGB)",
		"Threats or calls to violence (§§ 111, 241 StGB)",
		"Copyright infringement (UrhG)",
		"Personal data published without a legal basis (GDPR)",
		"Other illegal content",
	},
	"terms": {
		"Spam or advertising (terms, section 4)",
		"Harassment or hate (terms, section 4)",
		"Other breach of the terms (section 4)",
	},
}

// ValidGround reports whether ground is one of the basis's grounds.
func ValidGround(basis, ground string) bool {
	for _, g := range Grounds[basis] {
		if g == ground {
			return true
		}
	}

	return false
}

// Received sends the reporter a confirmation of receipt (Art. 16 (4)
// DSA), to their account's address or the address they gave, at most
// limits.ReportReceiptsPerDay a day per address.
func Received(ctx context.Context, reportID int64, lang string) error {
	p, ok, err := services.From(ctx).Store.ReportParties(ctx, reportID)
	if err != nil || !ok {
		return err
	}
	to, err := reporterAddress(ctx, p)
	if err != nil || to == "" {
		return err
	}
	if !limits.Recipient(ctx, limits.ReportReceipts, to) {
		slog.InfoContext(ctx, "A report's confirmation wasn't sent: the address had enough today.", "report", reportID)
		return nil
	}
	t := texts(lang)
	lines := []string{
		t("We received your report and will look at it. We tell you our decision by email.",
			"Wir haben deine Meldung erhalten und sehen sie uns an. Unsere Entscheidung teilen wir dir per E-Mail mit."),
		fmt.Sprintf(t("Your report: %s", "Deine Meldung: %s"), p.Reason),
	}
	m := notices.Email{
		Language: lang,
		Subject:  t("We received your report", "Wir haben deine Meldung erhalten"),
		Heading:  t("Thanks for your report", "Danke für deine Meldung"),
		Lines:    append(lines, where(ctx, p, p.ReporterTo == "", t)...),
	}

	return mail.To(mail.Addr(to)).OnQueue(MailQueue).Queue(ctx, m)
}

// Decided notifies everyone of the reports decided together (the first
// is the one the admin decided, or whose objection was reversed): each
// reporter gets the decision with the way to object (Art. 16 (5) DSA),
// and the author of hidden content one statement of reasons (Art. 17),
// on the first report. skip is the party of the first report that
// ObjectionDecided tells instead ("" for none).
func Decided(ctx context.Context, ids []int64, skip string) error {
	st := services.From(ctx).Store
	var errs []error
	for i, id := range ids {
		p, ok, err := st.ReportParties(ctx, id)
		if err != nil || !ok {
			errs = append(errs, err)
			continue
		}
		if i == 0 && p.Status == store.ReportHidden && p.AuthorTo != "" && skip != PartyAuthor {
			if err := sendStatement(ctx, p); err != nil {
				errs = append(errs, err)
			}
		}
		if i == 0 && skip == PartyReporter {
			continue
		}
		if err := sendDecision(ctx, p); err != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

func sendDecision(ctx context.Context, p store.ReportParty) error {
	st := services.From(ctx).Store
	to, err := reporterAddress(ctx, p)
	if err != nil {
		return err
	}
	if to != "" {
		lang := p.ReporterLang
		link, err := objectionLink(ctx, p, PartyReporter)
		if err != nil {
			return err
		}
		t := texts(lang)
		outcome := t("We looked at it and decided to leave it as it is: we found no breach of the law or our terms.",
			"Wir haben sie geprüft und lassen den Inhalt stehen: Wir haben keinen Verstoß gegen das Gesetz oder unsere Nutzungsbedingungen gefunden.")
		if p.Status == store.ReportHidden {
			outcome = fmt.Sprintf(t("We looked at it and hid the content. Ground: %s.", "Wir haben sie geprüft und den Inhalt ausgeblendet. Grund: %s."), p.Ground)
		}
		m := notices.Email{
			Language: lang,
			Subject:  t("Our decision on your report", "Unsere Entscheidung zu deiner Meldung"),
			Heading:  t("We decided on your report", "Wir haben über deine Meldung entschieden"),
			Lines: append(append([]string{fmt.Sprintf(t("Your report: %s", "Deine Meldung: %s"), p.Reason)}, where(ctx, p, p.ReporterTo == "", t)...),
				outcome,
				t("A person decided this; no automated means were used.", "Ein Mensch hat entschieden; es wurden keine automatisierten Mittel eingesetzt.")),
			Button: t("Object to this decision", "Widerspruch einlegen"),
			URL:    link,
			After:  redress(t),
		}
		if err := mail.To(mail.Addr(to)).OnQueue(MailQueue).Queue(ctx, m); err != nil {
			return err
		}
	}
	if err := st.ForgetReporterContact(ctx, p.ID); err != nil {
		return err
	}

	return st.AddReportEvent(ctx, p.ID, "reporter-notified", 0, map[bool]string{true: "email", false: "no address"}[to != ""])
}

func sendStatement(ctx context.Context, p store.ReportParty) error {
	st := services.From(ctx).Store
	lang := p.AuthorLang
	t := texts(lang)
	link, err := objectionLink(ctx, p, PartyAuthor)
	if err != nil {
		return err
	}
	what := t("your note on a story", "deine Notiz zu einem Artikel")
	if p.Target == "comment" {
		what = t("your comment", "deinen Kommentar")
	}
	basis := t("our terms of service", "unseren Nutzungsbedingungen")
	if p.Basis == "law" {
		basis = t("the law: we consider it illegal content", "dem Gesetz: wir halten ihn für rechtswidrig")
	}
	m := notices.Email{
		Language: lang,
		Subject:  t("We hid content of yours", "Wir haben einen Inhalt von dir ausgeblendet"),
		Heading:  t("Statement of reasons", "Begründung"),
		Lines: []string{
			fmt.Sprintf(t("We hid %s. It now shows “Removed by NewsGeister” to everyone who could see it.",
				"Wir haben %s ausgeblendet. Alle, die ihn sehen konnten, sehen jetzt „Von NewsGeister entfernt“."), what),
			fmt.Sprintf(t("The content: %s", "Der Inhalt: %s"), shorten(p.Snapshot, 300)),
			fmt.Sprintf(t("Basis: %s.", "Grundlage: %s."), basis),
			fmt.Sprintf(t("Ground: %s.", "Grund: %s."), p.Ground),
			fmt.Sprintf(t("The facts: %s", "Der Sachverhalt: %s"), p.Statement),
			t("We acted on a report by someone else. A person decided; no automated means were used to find or decide it.",
				"Anlass war eine Meldung. Ein Mensch hat entschieden; es wurden keine automatisierten Mittel eingesetzt."),
		},
		Button: t("Object to this decision", "Widerspruch einlegen"),
		URL:    link,
		After:  redress(t),
	}
	if err := mail.To(mail.Addr(p.AuthorTo)).OnQueue(MailQueue).Queue(ctx, m); err != nil {
		return err
	}
	if err := st.MarkAuthorNotified(ctx, p.ID); err != nil {
		return err
	}

	return st.AddReportEvent(ctx, p.ID, "author-notified", 0, "")
}

// ObjectionDecided tells the objector the outcome, when they have an
// account (a signed-out reporter's address is gone by now; the objection
// page shows the outcome). After a reversal it offers to object to the
// new decision, where the party may.
func ObjectionDecided(ctx context.Context, id int64, party, outcome string) error {
	p, ok, err := services.From(ctx).Store.ReportParties(ctx, id)
	if err != nil || !ok {
		return err
	}
	to, lang := p.ReporterTo, p.ReporterLang
	if party == PartyAuthor {
		to, lang = p.AuthorTo, p.AuthorLang
	}
	if to == "" {
		return nil
	}
	t := texts(lang)
	m := notices.Email{
		Language: lang,
		Subject:  t("Our decision on your objection", "Unsere Entscheidung zu deinem Widerspruch"),
		Heading:  t("We decided on your objection", "Wir haben über deinen Widerspruch entschieden"),
		Lines: append([]string{t("We looked at the decision again and keep it.",
			"Wir haben die Entscheidung erneut geprüft und bleiben dabei.")}, where(ctx, p, false, t)...),
		After: redress(t)[1:],
	}
	if outcome == store.ObjectionReversed {
		now := t("We left the content as it is.", "Wir lassen den Inhalt stehen.")
		if p.Status == store.ReportHidden {
			now = t("We hid the content.", "Wir haben den Inhalt ausgeblendet.")
		}
		m.Lines[0] = t("We looked at the decision again and reversed it.", "Wir haben die Entscheidung erneut geprüft und sie aufgehoben.") +
			" " + now
		if party == PartyReporter || p.Status == store.ReportHidden {
			if m.URL, err = objectionLink(ctx, p, party); err != nil {
				return err
			}
			m.Button = t("Object to the new decision", "Der neuen Entscheidung widersprechen")
			m.After = redress(t)
		}
	}

	return mail.To(mail.Addr(to)).OnQueue(MailQueue).Queue(ctx, m)
}

// ObjectionUntil is until when a decision made at handled can be objected to.
func ObjectionUntil(handled time.Time) time.Time {
	return handled.Add(ObjectionWindow)
}

func objectionLink(ctx context.Context, p store.ReportParty, party string) (string, error) {
	if p.HandledAt == nil {
		return "", errors.New("moderation: the report isn't decided")
	}

	return urls.TemporarySignedRouteUntil(ctx, "reports.objection.show", ObjectionUntil(*p.HandledAt), "report", p.ID, "party", party)
}

func reporterAddress(ctx context.Context, p store.ReportParty) (string, error) {
	if p.ReporterTo != "" {
		return p.ReporterTo, nil
	}
	if p.ReporterEnc == "" {
		return "", nil
	}
	address, err := crypt.DecryptString(ctx, p.ReporterEnc)
	if err != nil {
		slog.WarnContext(ctx, "A reporter's address could not be decrypted (APP_KEY changed?).", "report", p.ID)
		return "", nil
	}

	return address, nil
}

// where is the "Where:" line of a mail about a report. A reporter who
// typed an address in (not an account's: never confirmed) gets none: the
// location is text the reporter chose, and the mail could go to anyone.
// Otherwise it is the page's path on NewsGeister (APP_URL), without query
// or fragment; for a report from a note's or comment's menu, the kind.
func where(ctx context.Context, p store.ReportParty, typedIn bool, t func(en, de string) string) []string {
	if typedIn {
		return nil
	}
	place := map[string]string{"note": t("a note", "eine Notiz"), "comment": t("a comment", "ein Kommentar"),
		"page": t("a page", "eine Seite")}[p.Target]
	if u, err := url.Parse(p.Location); err == nil && p.Location != "" && u.Path != "" {
		if base, err := url.Parse(config.From(ctx).App.URL); err == nil && base.Host != "" {
			place = (&url.URL{Scheme: base.Scheme, Host: base.Host, Path: u.Path}).String()
		}
	}

	return []string{fmt.Sprintf(t("Where: %s", "Wo: %s"), place)}
}

func redress(t func(en, de string) string) []string {
	return []string{
		t("You can object to this decision once, within six months, with the button above; a person looks at it again.",
			"Du kannst dieser Entscheidung einmal innerhalb von sechs Monaten über den Button oben widersprechen; ein Mensch prüft sie dann erneut."),
		t("You can also turn to a certified out-of-court dispute settlement body (Art. 21 DSA) or to the courts.",
			"Du kannst dich auch an eine zertifizierte außergerichtliche Streitbeilegungsstelle wenden (Art. 21 DSA) oder an die Gerichte."),
	}
}

func texts(lang string) func(en, de string) string {
	return func(en, de string) string { return notices.Pick(lang, en, de) }
}

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}

	return s
}
