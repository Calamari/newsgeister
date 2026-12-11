// Package privacy builds a person's data export (GDPR Art. 15 and 20): a
// ZIP of JSON files and a README that says what each file holds and what
// the export leaves out, and why.
//
// The export holds the person's own data. Other people appear only by
// their handle, never with an email address, a note or a comment of
// theirs; an email address the person invited is never stored, so it
// isn't in the export either (docs/how-to/accounts.md).
package privacy

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"app/internal/domain"
)

// Rows runs a query whose rows have one JSON column and calls fn with
// each row's JSON (store.Store.ExportRows).
type Rows interface {
	ExportRows(ctx context.Context, query string, args []any, fn func(row []byte) error) error
}

// Section is one file of the export.
type Section struct {
	// File is the file's name in the ZIP.
	File string
	// One is a file of one object (the account) rather than a list.
	One bool
	// About says what the file holds, in English and German.
	About, AboutDE string
	// Query selects the file's rows, one JSON object each, for person $1.
	Query string
}

// item is the story a row is about, by its title and address.
const item = `i.title as story_title, coalesce(i.canonical_url, i.url) as story_url`

// friendOfPerson is true when user u is a friend of person $1 now.
const friendOfPerson = `exists (select from connections f where f.from_user_id = $1 and f.to_user_id = u.id
	and f.kind = 'friend' and f.status = 'accepted')`

// Sections are the export's files in order. Every query names its columns:
// a column added to a table later is not exported until it is added here
// (tests/feature/export_test.go checks that no other person's data and no
// secret is in an export).
var Sections = []Section{
	{File: "account.json", One: true,
		About:   "Your account: handle, email address, sign-in provider (its name only), plan, settings, and when you accepted which version of the terms.",
		AboutDE: "Dein Konto: Handle, E-Mail-Adresse, Anmeldeanbieter (nur der Name), Tarif, Einstellungen und wann du welche Fassung der Nutzungsbedingungen angenommen hast.",
		Query: `select row_to_json(t) from (select u.id, u.handle, u.email, u.pending_email as email_waiting_for_confirmation,
			u.email_verified_at, u.created_at, u.provider as sign_in_provider, u.plan, u.plan_paid_through,
			u.settings, u.terms_version, u.terms_accepted_at from users u where u.id = $1) t`},
	{File: "previous_handles.json",
		About:   "Handles you used before a rename, which stay reserved for you until the date shown.",
		AboutDE: "Handles, die du vor einer Umbenennung hattest; sie bleiben bis zum genannten Datum für dich reserviert.",
		Query: `select row_to_json(t) from (select h.handle, h.reserved_until from handle_reservations h
			where h.user_id = $1 order by h.reserved_until, h.handle) t`},
	{File: "subscriptions.json",
		About:   "The sources you follow, with their feed address, how you follow them and the topics you picked.",
		AboutDE: "Die Quellen, denen du folgst, mit Feed-Adresse, Art des Folgens und den gewählten Themen.",
		Query: `select row_to_json(t) from (select s.title as source, s.url as feed_url, s.site_url, sub.mode, sub.paused,
			sub.topics, sub.created_at from subscriptions sub join sources s on s.id = sub.source_id
			where sub.user_id = $1 order by sub.created_at, sub.id) t`},
	{File: "source_searches.json",
		About:   "Addresses you asked NewsGeister to find a feed for, and the outcome.",
		AboutDE: "Adressen, für die NewsGeister einen Feed suchen sollte, und das Ergebnis.",
		Query: `select row_to_json(t) from (select d.url, d.status, d.created_at from source_discoveries d
			where d.user_id = $1 order by d.id) t`},
	{File: "rules.json",
		About:   "Your stream rules as the agent wrote them, and whether each is on.",
		AboutDE: "Deine Stream-Regeln, wie der Agent sie geschrieben hat, und ob sie aktiv sind.",
		Query: `select row_to_json(t) from (select r.name, r.dsl as rule, r.enabled, r.created_at, r.updated_at
			from rules r where r.user_id = $1 order by r.id) t`},
	{File: "agent_conversations.json",
		About:   "Your conversations with the agent: your messages, its answers and the rules it proposed.",
		AboutDE: "Deine Gespräche mit dem Agenten: deine Nachrichten, seine Antworten und die vorgeschlagenen Regeln.",
		Query: `select row_to_json(t) from (select c.id, c.created_at, ` + item + `,
			(select coalesce(json_agg(json_build_object('role', m.role, 'text', m.body, 'proposals', m.proposals,
				'at', m.created_at) order by m.id), '[]') from agent_messages m where m.conversation_id = c.id) as messages
			from agent_conversations c left join items i on i.id = c.item_id where c.user_id = $1 order by c.id) t`},
	{File: "votes.json",
		About:   "Stories you voted on (1 up, -1 down) and the reason you gave.",
		AboutDE: "Artikel, die du bewertet hast (1 hoch, -1 runter), und der angegebene Grund.",
		Query: `select row_to_json(t) from (select ` + item + `, v.value, v.reason, v.created_at, v.updated_at
			from votes v join items i on i.id = v.item_id where v.user_id = $1 order by v.created_at, v.item_id) t`},
	{File: "saved.json",
		About:   "Stories you saved.",
		AboutDE: "Gespeicherte Artikel.",
		Query: `select row_to_json(t) from (select ` + item + `, s.created_at from saves s join items i on i.id = s.item_id
			where s.user_id = $1 order by s.created_at, s.item_id) t`},
	{File: "history.json",
		About:   "What you did with stories: shown to you (impression), opened, voted, saved, recommended.",
		AboutDE: "Was du mit Artikeln getan hast: angezeigt (impression), geöffnet, bewertet, gespeichert, empfohlen.",
		Query: `select row_to_json(t) from (select e.kind, e.at, ` + item + `, e.meta from events e
			left join items i on i.id = e.item_id where e.user_id = $1 order by e.at) t`},
	{File: "stats.json",
		About:   "Your daily numbers per source, as the stats page shows them.",
		AboutDE: "Deine Tageszahlen je Quelle, wie die Statistikseite sie zeigt.",
		Query: `select row_to_json(t) from (select d.day, s.title as source, d.arrived, d.shown, d.opened, d.liked,
			d.disliked from stats_daily d left join sources s on s.id = d.source_id where d.user_id = $1
			order by d.day, d.source_id) t`},
	{File: "taste.json",
		About:   "The taste profile your votes made: a list of numbers the stream ranks with, and how many votes went into it.",
		AboutDE: "Das Geschmacksprofil aus deinen Bewertungen: eine Zahlenliste, mit der der Stream sortiert, und wie viele Bewertungen eingeflossen sind.",
		Query: `select row_to_json(t) from (select ut.votes, ut.updated_at, ut.vector::text as vector
			from user_tastes ut where ut.user_id = $1) t`},
	{File: "label_requests.json",
		About:   "Labels you asked for.",
		AboutDE: "Labels, die du dir gewünscht hast.",
		Query: `select row_to_json(t) from (select l.key as label, lr.created_at from label_requests lr
			join labels l on l.id = lr.label_id where lr.user_id = $1 order by lr.created_at) t`},
	{File: "friends.json",
		About:   "Your friends, by handle, and since when.",
		AboutDE: "Deine Freunde, mit Handle, und seit wann.",
		Query: `select row_to_json(t) from (select u.handle, c.accepted_at as friends_since from connections c
			join users u on u.id = c.to_user_id where c.from_user_id = $1 and c.kind = 'friend' and c.status = 'accepted'
			order by u.handle) t`},
	{File: "friend_requests.json",
		About:   "Friend requests you sent and got, by handle. A request you sent shows as waiting, as the app shows it to you.",
		AboutDE: "Gesendete und erhaltene Freundschaftsanfragen, mit Handle. Eine gesendete Anfrage steht als wartend da, wie die App sie dir zeigt.",
		Query: `select row_to_json(t) from (
			select 'sent' as direction, u.handle, 'waiting' as status, c.created_at from connections c
				join users u on u.id = c.to_user_id
				where c.from_user_id = $1 and c.kind = 'friend' and c.status in ('pending', 'declined') and not c.hidden_from_sender
			union all
			select 'received', u.handle, case c.status when 'pending' then 'waiting' else 'declined by you' end, c.created_at
				from connections c join users u on u.id = c.from_user_id
				where c.to_user_id = $1 and c.kind = 'friend' and c.status in ('pending', 'declined')
			order by 4, 2) t`},
	{File: "blocks.json",
		About:   "People you blocked, by handle.",
		AboutDE: "Personen, die du blockiert hast, mit Handle.",
		Query: `select row_to_json(t) from (select u.handle, c.updated_at as blocked_at from connections c
			join users u on u.id = c.to_user_id where c.from_user_id = $1 and c.status = 'blocked' order by u.handle) t`},
	{File: "recommendations_sent.json",
		About:   "Stories you recommended, your note, whether it was public, and the friends (by handle) it went to.",
		AboutDE: "Von dir empfohlene Artikel, deine Notiz, ob sie öffentlich war, und an welche Freunde (Handle) sie ging.",
		Query: `select row_to_json(t) from (select r.id, ` + item + `, r.note, r.note_hidden_at, r.public, r.created_at,
			(select coalesce(json_agg(u.handle order by u.handle), '[]') from recommendation_recipients rr
				join users u on u.id = rr.user_id where rr.recommendation_id = r.id and ` + friendOfPerson + `) as to_friends
			from recommendations r join items i on i.id = r.item_id where r.from_user_id = $1 order by r.created_at, r.id) t`},
	{File: "recommendations_received.json",
		About:   "Stories recommended to you: who (by handle), when, and when you read it.",
		AboutDE: "Dir empfohlene Artikel: von wem (Handle), wann und wann du sie gelesen hast.",
		Query: `select row_to_json(t) from (select u.handle as from_handle, ` + item + `, rr.created_at as received_at,
			rr.read_at from recommendation_recipients rr join recommendations r on r.id = rr.recommendation_id
			join users u on u.id = r.from_user_id join items i on i.id = r.item_id where rr.user_id = $1
			order by rr.created_at, r.id) t`},
	{File: "comments.json",
		About:   "Your comments, with the recommendation they are on.",
		AboutDE: "Deine Kommentare, mit der Empfehlung, unter der sie stehen.",
		Query: `select row_to_json(t) from (select c.recommendation_id, c.body, c.hidden_at, c.created_at from comments c
			where c.user_id = $1 order by c.created_at, c.id) t`},
	{File: "reports.json",
		About:   "Reports you filed: what kind of content, your reason and explanation, and what became of it.",
		AboutDE: "Von dir eingereichte Meldungen: welche Art Inhalt, dein Grund und deine Erläuterung, und was daraus wurde.",
		Query: `select row_to_json(t) from (select r.target, r.reason, r.location, r.explanation, r.status, r.created_at,
			r.handled_at, (select coalesce(json_agg(json_build_object('decision', o.decision, 'text', o.text,
				'objected_at', o.created_at, 'outcome', o.outcome, 'decided_at', o.decided_at) order by o.id), '[]')
				from report_objections o where o.report_id = r.id and o.party = 'reporter') as your_objections
			from reports r where r.reporter_id = $1 order by r.created_at, r.id) t`},
	{File: "reports_about_you.json",
		About:   "Reports about your notes and comments, and our decisions on them: the reported text, the kind of report, the decision with its basis, ground and facts, and your objections. Who reported, and what they wrote, is left out.",
		AboutDE: "Meldungen zu deinen Notizen und Kommentaren und unsere Entscheidungen dazu: der gemeldete Text, die Art der Meldung, die Entscheidung mit Grundlage, Grund und Sachverhalt, und deine Widersprüche. Wer gemeldet hat und was diese Person schrieb, ist nicht enthalten.",
		Query: `select row_to_json(t) from (select r.target, r.snapshot as reported_text, r.reason, r.status, r.created_at,
			r.handled_at, r.basis, r.ground, r.statement, (select coalesce(json_agg(json_build_object('decision', o.decision,
				'text', o.text, 'objected_at', o.created_at, 'outcome', o.outcome, 'decided_at', o.decided_at) order by o.id), '[]')
				from report_objections o where o.report_id = r.id and o.party = 'author') as your_objections
			from reports r where r.author_id = $1 order by r.created_at, r.id) t`},
	{File: "invites.json",
		About:   "Invites you made: invite links, and invites by email (whose address NewsGeister never stored), when they expire and whether someone accepted (by handle).",
		AboutDE: "Deine Einladungen: Einladungslinks und Einladungen per E-Mail (deren Adresse NewsGeister nie gespeichert hat), wann sie ablaufen und ob jemand angenommen hat (Handle).",
		Query: `select row_to_json(t) from (select case when i.email_hmac is null then 'link' else 'email' end as kind,
			i.created_at, i.expires_at, i.accepted_at, u.handle as accepted_by from invites i
			left join users u on u.id = i.accepted_by where i.inviter_id = $1 order by i.created_at, i.id) t`},
	{File: "invite_emails.json",
		About:   "When you sent an invite email. Only a keyed hash of each address is stored, which can't be turned back into the address.",
		AboutDE: "Wann du eine Einladungs-E-Mail verschickt hast. Von jeder Adresse ist nur ein verschlüsselter Hash gespeichert, aus dem sich die Adresse nicht zurückgewinnen lässt.",
		Query: `select row_to_json(t) from (select s.created_at as sent_at from invite_sends s where s.inviter_id = $1
			order by s.created_at) t`},
	{File: "digest_settings.json",
		About:   "Your morning digest settings.",
		AboutDE: "Deine Einstellungen für den Morgen-Digest.",
		Query: `select row_to_json(t) from (select d.enabled, d.minute as minute_of_day, d.weekdays_only, d.stories,
			d.timezone, d.suppressed_reason, d.suppressed_at, d.created_at, d.updated_at from digest_settings d
			where d.user_id = $1) t`},
	{File: "digest_sends.json",
		About:   "The morning digests sent to you (or skipped, and why).",
		AboutDE: "Die Morgen-Digests, die an dich gingen (oder ausfielen, und warum).",
		Query: `select row_to_json(t) from (select d.local_date, d.status, d.reason, d.stories, d.recommendations,
			d.sent_at, d.created_at from digest_sends d where d.user_id = $1 order by d.local_date, d.id) t`},
	{File: "billing_customer.json",
		About:   "Your customer record at the payment provider, as NewsGeister keeps it.",
		AboutDE: "Dein Kundendatensatz beim Zahlungsdienst, wie NewsGeister ihn speichert.",
		Query: `select row_to_json(t) from (select c.provider, c.created_at, c.paid_until, c.plan_paid_through,
			c.payment_method, c.closed_at from billing_customers c where c.user_id = $1 order by c.id) t`},
	{File: "billing_subscriptions.json",
		About:   "Your subscriptions to the paid plan.",
		AboutDE: "Deine Abonnements des bezahlten Tarifs.",
		Query: `select row_to_json(t) from (select s.provider, s.status, s.interval, s.amount_cents, s.currency, s.start_date,
			s.next_payment_date, s.canceled_at, s.created_at from billing_subscriptions s where s.user_id = $1
			order by s.created_at, s.id) t`},
	{File: "billing_payments.json",
		About:   "Your payments, refunds and charge-backs.",
		AboutDE: "Deine Zahlungen, Erstattungen und Rückbuchungen.",
		Query: `select row_to_json(t) from (select p.provider, p.provider_payment_id, p.purpose, p.interval, p.status,
			p.amount_cents, p.currency, p.refunded_cents, p.charged_back_cents, p.method, p.paid_at, p.failed_at,
			p.period_start, p.period_end, p.vat_country, p.net_cents, p.tax_cents, p.tax_mode, p.created_at
			from billing_payments p where p.user_id = $1 order by p.created_at, p.id) t`},
	{File: "billing_receipts.json",
		About:   "Your receipts.",
		AboutDE: "Deine Belege.",
		Query: `select row_to_json(t) from (select r.number, r.provider_payment_id, r.email, r.amount_cents, r.currency,
			r.net_cents, r.tax_cents, r.vat_rate_basis_points, r.vat_country, r.tax_mode, r.interval, r.period_start,
			r.period_end, r.paid_at from billing_receipts r where r.user_id = $1 order by r.number) t`},
	{File: "sessions.json",
		About:   "Where you are signed in: the address and browser of each session, and when it was last used.",
		AboutDE: "Wo du angemeldet bist: Adresse und Browser jeder Sitzung und wann sie zuletzt genutzt wurde.",
		Query: `select row_to_json(t) from (select s.ip_address, s.user_agent, s.last_activity from sessions s
			where s.user_id = $1 order by s.last_activity) t`},
	{File: "eval_flags.json",
		About:   "Stories you flagged for the scoring evaluation (admins only).",
		AboutDE: "Artikel, die du für die Bewertungs-Evaluation markiert hast (nur Admins).",
		Query: `select row_to_json(t) from (select ` + item + `, f.note, f.created_at, f.handled_at from eval_flags f
			join items i on i.id = f.item_id where f.user_id = $1 order by f.created_at, f.id) t`},
}

// Meta is what the README says about the export as a whole.
type Meta struct {
	AppName string
	Handle  string
	At      time.Time
	// Retention is how long the download link and the file last.
	Retention time.Duration
}

// Write writes person userID's export as a ZIP to w: README.md first,
// then one file per section, each streamed row by row.
func Write(ctx context.Context, w io.Writer, rows Rows, userID int64, meta Meta) error {
	z := zip.NewWriter(w)
	if err := file(z, "README.md", meta.At, func(w io.Writer) error {
		_, err := io.WriteString(w, Readme(meta))
		return err
	}); err != nil {
		return err
	}
	for _, s := range Sections {
		err := file(z, s.File, meta.At, func(w io.Writer) error {
			return writeSection(ctx, w, rows, s, userID)
		})
		if err != nil {
			return fmt.Errorf("%s: %w", s.File, err)
		}
	}

	return z.Close()
}

func file(z *zip.Writer, name string, at time.Time, write func(io.Writer) error) error {
	w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: at})
	if err != nil {
		return err
	}

	return write(w)
}

// writeSection writes a list as "[\n row,\n row\n]\n", one row a line, or
// the one object (null when there is none).
func writeSection(ctx context.Context, w io.Writer, rows Rows, s Section, userID int64) error {
	n := 0
	if !s.One {
		if _, err := io.WriteString(w, "["); err != nil {
			return err
		}
	}
	err := rows.ExportRows(ctx, s.Query, []any{userID}, func(row []byte) error {
		sep := ",\n"
		switch {
		case s.One && n > 0:
			return fmt.Errorf("more than one row")
		case s.One:
			sep = ""
		case n == 0:
			sep = "\n"
		}
		n++
		if _, err := io.WriteString(w, sep); err != nil {
			return err
		}
		_, err := w.Write(row)
		return err
	})
	if err != nil {
		return err
	}
	end := "\n]\n"
	switch {
	case s.One && n == 0:
		end = "null\n"
	case s.One:
		end = "\n"
	case n == 0:
		end = "]\n"
	}
	_, err = io.WriteString(w, end)

	return err
}

// Readme is the export's README.md, in English and German.
func Readme(m Meta) string {
	var b strings.Builder
	days := int(m.Retention / domain.Day)
	at := m.At.UTC().Format("2006-01-02 15:04 UTC")
	fmt.Fprintf(&b, "# Your data from %s\n\n", m.AppName)
	fmt.Fprintf(&b, "The data of @%s as of %s. Times are UTC. Each file is JSON: a list of objects, "+
		"or one object for account.json. An empty list means there is nothing of that kind.\n\n", m.Handle, at)
	for _, s := range Sections {
		fmt.Fprintf(&b, "- `%s`: %s\n", s.File, s.About)
	}
	logDays := strconv.Itoa(int(domain.RetainLogs / domain.Day))
	b.WriteString(strings.ReplaceAll(`
## What is not in here, and why

- Other people's data. Other people appear by their handle only: never with their email address, and
  without their notes on stories recommended to you and their comments.
- Recommendations you sent by email: the people they reached are not listed, since that would tell
  whether an address has an account. Their email addresses were never stored; only a keyed hash of each
  address is kept, for the limits on invites and for opt-outs.
- Reports about your content: they hold what the reporter wrote. You got each decision and its reasons by
  email.
- Your password: only a hash of it is stored, which can't be turned back into the password.
- Bookkeeping that is not about you as a person: rate limit counters, job queues, logs (kept LOGDAYS days).
- The stories' texts: they are the publishers', not yours. Each row names the story by title and address.

`, "LOGDAYS", logDays))
	fmt.Fprintf(&b, "The download link works for %d days; then the file is deleted. You can ask for a new export once a day, "+
		"in Settings.\n\n", days)
	fmt.Fprintf(&b, "# Deine Daten von %s\n\n", m.AppName)
	fmt.Fprintf(&b, "Die Daten von @%s, Stand %s. Zeiten sind in UTC. Jede Datei ist JSON: eine Liste von Objekten "+
		"oder, bei account.json, ein Objekt. Eine leere Liste heißt: davon gibt es nichts.\n\n", m.Handle, at)
	for _, s := range Sections {
		fmt.Fprintf(&b, "- `%s`: %s\n", s.File, s.AboutDE)
	}
	b.WriteString(strings.ReplaceAll(`
## Was fehlt, und warum

- Daten anderer Personen. Andere erscheinen nur mit ihrem Handle: nie mit ihrer E-Mail-Adresse und ohne ihre
  Notizen zu Artikeln, die sie dir empfohlen haben, und ohne ihre Kommentare.
- Empfehlungen, die du per E-Mail verschickt hast: wen sie erreicht haben, steht nicht drin, denn das würde
  verraten, ob zu einer Adresse ein Konto gehört. Die Adressen selbst wurden nie gespeichert; von jeder Adresse
  bleibt nur ein verschlüsselter Hash, für die Grenzen bei Einladungen und für Abmeldungen.
- Meldungen über deine Inhalte: sie enthalten, was die meldende Person geschrieben hat. Jede Entscheidung und
  ihre Gründe hast du per E-Mail bekommen.
- Dein Passwort: gespeichert ist nur ein Hash, aus dem sich das Passwort nicht zurückgewinnen lässt.
- Verwaltungsdaten, die nicht dich als Person betreffen: Zähler für Ratenbegrenzungen, Warteschlangen, Logs
  (LOGDAYS Tage aufbewahrt).
- Die Texte der Artikel: sie gehören den Verlagen, nicht dir. Jede Zeile nennt den Artikel mit Titel und Adresse.

`, "LOGDAYS", logDays))
	fmt.Fprintf(&b, "Der Download-Link gilt %d Tage, danach wird die Datei gelöscht. Einen neuen Export kannst du einmal "+
		"am Tag in den Einstellungen anfordern.\n", days)

	return b.String()
}
