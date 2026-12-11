package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"
)

// Report statuses.
const (
	ReportOpen      = "open"
	ReportHidden    = "hidden"
	ReportDismissed = "dismissed"
)

// NewReport is a report (a notice, Art. 16 DSA) as it comes in.
type NewReport struct {
	// ReporterID is 0 for someone signed out.
	ReporterID int64
	// RecommendationID is the reported note's recommendation, or the
	// comment's; 0 for a notice about a page that names no note or comment.
	RecommendationID int64
	CommentID        *int64
	Reason           string
	// Location is where the content is (the page's address).
	Location    string
	Explanation string
	// ReporterName and ReporterEmail are what a reporter chose to give;
	// the address arrives encrypted with the application key.
	ReporterName, ReporterEmail string
	GoodFaith                   bool
	// Lang is the reporter's language, for the emails they get.
	Lang string
}

// CreateReport stores a report of a recommendation's note, or of a comment
// on it, with a copy of the reported text and its author: the report
// outlives the comment or recommendation, and the admin sees what was
// reported, not what it became. A notice that names no note or comment
// (target "page") keeps the location only. It records the "received"
// event.
func (s *Store) CreateReport(ctx context.Context, n NewReport) (int64, error) {
	var reporter, recommendation any
	if n.ReporterID != 0 {
		reporter = n.ReporterID
	}
	if n.RecommendationID != 0 {
		recommendation = n.RecommendationID
	}
	var id int64
	err := s.db(ctx).QueryRowContext(ctx, `
		insert into reports (reporter_id, recommendation_id, comment_id, target, snapshot, author_id, reason, created_at,
			location, explanation, reporter_name, reporter_email, good_faith)
		select $1, r.id, c.id, case when r.id is null then 'page' when c.id is null then 'note' else 'comment' end,
			coalesce(c.body, r.note, ''), coalesce(c.user_id, r.from_user_id), $4, $5, $6, $7, $8, $9, $10
		from (select 1) one
		left join recommendations r on r.id = $2
		left join comments c on c.id = $3 and c.recommendation_id = r.id
		where ($2::bigint is null or r.id is not null) and ($3::bigint is null or c.id is not null)
		returning id`, reporter, recommendation, n.CommentID, n.Reason, s.now(ctx), n.Location, n.Explanation,
		text(n.ReporterName), text(n.ReporterEmail), n.GoodFaith).Scan(&id)
	if err != nil {
		return 0, err
	}

	return id, s.AddReportEvent(ctx, id, "received", 0, n.Lang)
}

// AddReportEvent records a step in a report's history; actorID is the
// admin, 0 for the app.
func (s *Store) AddReportEvent(ctx context.Context, reportID int64, kind string, actorID int64, note string) error {
	var actor any
	if actorID != 0 {
		actor = actorID
	}
	_, err := s.exec(ctx, `insert into report_events (report_id, kind, actor_id, note, created_at) values ($1, $2, $3, $4, $5)`,
		reportID, kind, actor, note, s.now(ctx))

	return err
}

// AdminReport is a report as /admin/reports lists it: the reported text as
// it was reported and whose it is, the notice's explanation and location,
// the decision and an objection to it, and its history; never who
// reported it.
type AdminReport struct {
	ID               int64     `json:"id"`
	RecommendationID int64     `json:"recommendationId"`
	CommentID        *int64    `json:"commentId"`
	Kind             string    `json:"kind"`
	Author           string    `json:"author"`
	Text             string    `json:"text"`
	Reason           string    `json:"reason"`
	Status           string    `json:"status"`
	Removed          bool      `json:"removed"`
	Deleted          bool      `json:"deleted"`
	ItemTitle        string    `json:"itemTitle"`
	CreatedAt        time.Time `json:"createdAt"`
	SignedOut        bool      `json:"signedOut"`
	Location         string    `json:"location"`
	Explanation      string    `json:"explanation"`
	GoodFaith        bool      `json:"goodFaith"`
	// Named is whether the reporter gave a name or an address (they are
	// not shown).
	Named     bool       `json:"named"`
	Basis     string     `json:"basis"`
	Ground    string     `json:"ground"`
	Statement string     `json:"statement"`
	HandledAt *time.Time `json:"handledAt"`
	// Decision numbers the report's decisions: 1 for the first, one more
	// for each reversal (0 while open).
	Decision int `json:"decision"`
	// Others counts the other reports of the same note or comment, which
	// a decision on this one applies to as well.
	Others     int           `json:"others"`
	Objections []Objection   `json:"objections"`
	Events     []ReportEvent `json:"events"`
}

// Objection is one party's objection to one decision on a report (Art.
// 20 DSA): the reporter and the author may each object once to each
// decision.
type Objection struct {
	ID       int64     `json:"id"`
	Party    string    `json:"party"`
	Decision int       `json:"decision"`
	Text     string    `json:"text"`
	At       time.Time `json:"at"`
	// Outcome is ObjectionUpheld, ObjectionReversed, ObjectionSuperseded
	// (a later decision on the content replaced the one objected to), or
	// "" while it waits.
	Outcome   string     `json:"outcome"`
	DecidedAt *time.Time `json:"decidedAt"`
}

// ReportEvent is one step in a report's history.
type ReportEvent struct {
	Kind  string    `json:"kind"`
	Admin string    `json:"admin"`
	Note  string    `json:"note"`
	At    time.Time `json:"at"`
}

// ReportsObjected is the pseudo status of reports with an objection
// waiting for a decision.
const ReportsObjected = "objected"

// Reports lists reports with the status (or ReportsObjected), newest
// first; objections oldest first.
func (s *Store) Reports(ctx context.Context, status string, limit int) ([]AdminReport, error) {
	where, order := `rp.status = $1`, `rp.created_at desc, rp.id desc`
	if status == ReportsObjected {
		waiting := `(select min(o.created_at) from report_objections o where o.report_id = rp.id and o.decided_at is null)`
		where, order = waiting+` is not null and $1 <> ''`, waiting+`, rp.id`
	}
	rows, err := s.db(ctx).QueryContext(ctx, `
		select rp.id, coalesce(rp.recommendation_id, 0), rp.comment_id, rp.target,
			coalesce(au.handle, '')::text, rp.snapshot, rp.reason, rp.status,
			case when rp.target = 'comment' then c.hidden_at is not null else coalesce(r.note_hidden_at is not null, false) end,
			case when rp.target = 'comment' then c.id is null when rp.target = 'note' then r.id is null else false end,
			coalesce(i.title, ''), rp.created_at, rp.reporter_id is null, rp.location, rp.explanation, rp.good_faith,
			rp.reporter_name is not null or rp.reporter_email is not null, coalesce(rp.basis, ''), coalesce(rp.ground, ''),
			coalesce(rp.statement, ''), rp.handled_at, rp.decision,
			(select count(*) from reports o where o.id <> rp.id and `+sameContent("o", "rp")+`),
			(select coalesce(json_agg(json_build_object('id', o.id, 'party', o.party, 'decision', o.decision, 'text', o.text,
				'at', to_char(o.created_at, 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), 'outcome', coalesce(o.outcome, ''),
				'decidedAt', to_char(o.decided_at, 'YYYY-MM-DD"T"HH24:MI:SS"Z"')) order by o.id), '[]')
				from report_objections o where o.report_id = rp.id),
			(select coalesce(json_agg(json_build_object('kind', e.kind, 'admin', coalesce(ad.handle::text, ''),
				'note', coalesce(e.note, ''), 'at', to_char(e.created_at, 'YYYY-MM-DD"T"HH24:MI:SS"Z"')) order by e.id), '[]')
				from report_events e left join users ad on ad.id = e.actor_id where e.report_id = rp.id)
		from reports rp
		left join recommendations r on r.id = rp.recommendation_id
		left join items i on i.id = r.item_id
		left join comments c on c.id = rp.comment_id
		left join users au on au.id = rp.author_id
		where `+where+`
		order by `+order+` limit $2`, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	reports := []AdminReport{}
	for rows.Next() {
		var r AdminReport
		var handled sql.NullTime
		var objections, events []byte
		if err := rows.Scan(&r.ID, &r.RecommendationID, &r.CommentID, &r.Kind, &r.Author, &r.Text, &r.Reason, &r.Status,
			&r.Removed, &r.Deleted, &r.ItemTitle, &r.CreatedAt, &r.SignedOut, &r.Location, &r.Explanation, &r.GoodFaith,
			&r.Named, &r.Basis, &r.Ground, &r.Statement, &handled, &r.Decision, &r.Others, &objections, &events); err != nil {
			return nil, err
		}
		r.CreatedAt = r.CreatedAt.UTC()
		r.HandledAt = nullTime(handled)
		if err := json.Unmarshal(objections, &r.Objections); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(events, &r.Events); err != nil {
			return nil, err
		}
		reports = append(reports, r)
	}

	return reports, rows.Err()
}

// CountReports counts reports by status, and the objections waiting.
func (s *Store) CountReports(ctx context.Context) (map[string]int, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select status, count(*) from reports group by status
		union all select 'objected', count(distinct report_id) from report_objections where decided_at is null`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{ReportOpen: 0, ReportHidden: 0, ReportDismissed: 0, ReportsObjected: 0}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		counts[status] = n
	}

	return counts, rows.Err()
}

// Decision is an admin's decision on a report (Art. 17 DSA): what was
// done, on which basis (the law or the terms), the ground (the provision)
// and the facts. Decisions are never automated.
type Decision struct {
	Hide      bool
	Basis     string
	Ground    string
	Statement string
}

// sameContent is the SQL condition that report a is about the same note
// or comment as report b. A notice about a page only (target "page") has
// no content to match.
func sameContent(a, b string) string {
	return a + `.target = ` + b + `.target and ` + b + `.target <> 'page' and case ` + b + `.target
		when 'comment' then ` + a + `.comment_id = ` + b + `.comment_id
		else ` + a + `.recommendation_id = ` + b + `.recommendation_id end`
}

// DecideReport decides an open report: it hides the reported note or
// comment or leaves it. The decision is the content's: it applies to
// every report of the same note or comment, open or decided, whose
// status differs (decideContent). It returns the IDs of the reports it
// decided, this one first (empty when someone decided first).
func (s *Store) DecideReport(ctx context.Context, id, adminID int64, d Decision) ([]int64, error) {
	var status string
	err := s.db(ctx).QueryRowContext(ctx, `select status from reports where id = $1 for update`, id).Scan(&status)
	if isNoRows(err) || (err == nil && status != ReportOpen) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	status = ReportDismissed
	if d.Hide {
		status = ReportHidden
	}

	return s.decideContent(ctx, id, adminID, status, d)
}

// decideContent gives report id and every report of the same note or
// comment whose status isn't status yet that status: the content is
// hidden or shown again to match, each such report's decision number goes
// up (a new decision, which its parties may object to again), and
// objections still waiting on those reports are superseded. Reports of
// the same content that already have status keep their decision. A
// deleted comment or recommendation has nothing left to hide or show;
// what is gone can't be matched, so only report id is decided then. It
// returns the IDs decided, id first.
func (s *Store) decideContent(ctx context.Context, id, adminID int64, status string, d Decision) ([]int64, error) {
	var recommendationID, commentID *int64
	var target string
	if err := s.db(ctx).QueryRowContext(ctx, `select recommendation_id, comment_id, target from reports where id = $1`, id).
		Scan(&recommendationID, &commentID, &target); err != nil {
		return nil, err
	}
	now := s.now(ctx)
	var err error
	if status == ReportHidden {
		err = s.hideReported(ctx, target, recommendationID, commentID, now)
	} else {
		err = s.showReported(ctx, target, recommendationID, commentID)
	}
	if err != nil {
		return nil, err
	}
	var basis, ground, statement any
	if status == ReportHidden {
		basis, ground, statement = text(d.Basis), text(d.Ground), text(d.Statement)
	}
	rows, err := s.db(ctx).QueryContext(ctx, `
		update reports rp set status = $2, handled_by = $3, handled_at = $4, basis = $5, ground = $6, statement = $7,
			automated = false, decision = rp.decision + 1
		from reports this
		where this.id = $1 and rp.status <> $2 and (rp.id = this.id or (`+sameContent("rp", "this")+`))
		returning rp.id`, id, status, adminID, now, basis, ground, statement)
	if err != nil {
		return nil, err
	}
	ids, err := scanInt64s(rows)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(ids, func(a, b int64) int {
		switch {
		case a == id:
			return -1
		case b == id:
			return 1
		}
		return cmp.Compare(a, b)
	})
	if _, err := s.exec(ctx, `update report_objections set outcome = 'superseded', decided_at = $2, decided_by = $3
		where decided_at is null and report_id = any($1)`, ids, now, adminID); err != nil {
		return nil, err
	}
	for _, rid := range ids {
		if err := s.AddReportEvent(ctx, rid, "decided:"+status, adminID, text2(d.Ground, status == ReportHidden)); err != nil {
			return nil, err
		}
	}

	return ids, nil
}

// text2 is s when ok, else "".
func text2(s string, ok bool) string {
	if !ok {
		return ""
	}

	return s
}

func scanInt64s(rows *sql.Rows) ([]int64, error) {
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}

	return out, rows.Err()
}

func (s *Store) hideReported(ctx context.Context, target string, recommendationID, commentID *int64, now time.Time) error {
	var err error
	switch {
	case target == "comment" && commentID != nil:
		_, err = s.exec(ctx, `update comments set hidden_at = $2 where id = $1 and hidden_at is null`, *commentID, now)
	case target == "note" && recommendationID != nil:
		_, err = s.exec(ctx, `update recommendations set note_hidden_at = $2 where id = $1 and note_hidden_at is null`,
			*recommendationID, now)
	}

	return err
}

func (s *Store) showReported(ctx context.Context, target string, recommendationID, commentID *int64) error {
	var err error
	switch {
	case target == "comment" && commentID != nil:
		_, err = s.exec(ctx, `update comments set hidden_at = null where id = $1`, *commentID)
	case target == "note" && recommendationID != nil:
		_, err = s.exec(ctx, `update recommendations set note_hidden_at = null where id = $1`, *recommendationID)
	}

	return err
}

// ReportParty is a report as its notifications need it.
type ReportParty struct {
	ID           int64
	Target       string
	Status       string
	Reason       string
	Location     string
	Snapshot     string
	Basis        string
	Ground       string
	Statement    string
	HandledAt    *time.Time
	Decision     int
	ReporterID   int64
	ReporterTo   string // the reporter's account email, if signed in
	ReporterEnc  string // the address a signed-out reporter gave, encrypted
	ReporterLang string
	AuthorID     int64
	AuthorTo     string
	AuthorLang   string
}

// ReportParties returns what the notifications of a report need.
func (s *Store) ReportParties(ctx context.Context, id int64) (ReportParty, bool, error) {
	var p ReportParty
	var handled sql.NullTime
	var reporterID, authorID sql.NullInt64
	err := s.db(ctx).QueryRowContext(ctx, `
		select rp.id, rp.target, rp.status, rp.reason, rp.location, rp.snapshot, coalesce(rp.basis, ''), coalesce(rp.ground, ''),
			coalesce(rp.statement, ''), rp.handled_at, rp.decision,
			rp.reporter_id, coalesce(ru.email, ''), coalesce(rp.reporter_email, ''), rp.author_id, coalesce(au.email, ''),
			coalesce(au.settings ->> 'summary_language', ''),
			coalesce((select e.note from report_events e where e.report_id = rp.id and e.kind = 'received' order by e.id limit 1), '')
		from reports rp left join users ru on ru.id = rp.reporter_id left join users au on au.id = rp.author_id
		where rp.id = $1`, id).Scan(&p.ID, &p.Target, &p.Status, &p.Reason, &p.Location, &p.Snapshot, &p.Basis, &p.Ground,
		&p.Statement, &handled, &p.Decision, &reporterID, &p.ReporterTo, &p.ReporterEnc, &authorID, &p.AuthorTo,
		&p.AuthorLang, &p.ReporterLang)
	if isNoRows(err) {
		return p, false, nil
	}
	p.HandledAt = nullTime(handled)
	p.ReporterID, p.AuthorID = reporterID.Int64, authorID.Int64

	return p, err == nil, err
}

// ForgetReporterContact drops the name and address a reporter gave, once
// they were told the decision.
func (s *Store) ForgetReporterContact(ctx context.Context, id int64) error {
	_, err := s.exec(ctx, `update reports set reporter_email = null, reporter_name = null, reporter_notified_at = $2 where id = $1`,
		id, s.now(ctx))

	return err
}

// MarkAuthorNotified records that the author got the statement of reasons.
func (s *Store) MarkAuthorNotified(ctx context.Context, id int64) error {
	_, err := s.exec(ctx, `update reports set author_notified_at = $2 where id = $1`, id, s.now(ctx))

	return err
}

// Object records the party's objection to the report's current
// decision; false when the report isn't decided, the party objected to
// this decision already, or (the author) the content isn't hidden, so
// there is nothing of theirs to object to.
func (s *Store) Object(ctx context.Context, id int64, party, text string) (bool, error) {
	n, err := s.exec(ctx, `insert into report_objections (report_id, party, decision, text, created_at)
		select id, $2, decision, $3, $4 from reports where id = $1 and status <> 'open' and ($2 <> 'author' or status = 'hidden')
		on conflict (report_id, party, decision) do nothing`, id, party, text, s.now(ctx))
	if err != nil || n == 0 {
		return false, err
	}

	return true, s.AddReportEvent(ctx, id, "objected:"+party, 0, "")
}

// Objections returns the party's objections to the report's decisions,
// oldest first.
func (s *Store) Objections(ctx context.Context, id int64, party string) ([]Objection, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select id, party, decision, text, created_at, coalesce(outcome, ''), decided_at
		from report_objections where report_id = $1 and party = $2 order by decision, id`, id, party)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Objection{}
	for rows.Next() {
		var o Objection
		var decided sql.NullTime
		if err := rows.Scan(&o.ID, &o.Party, &o.Decision, &o.Text, &o.At, &o.Outcome, &decided); err != nil {
			return nil, err
		}
		o.At, o.DecidedAt = o.At.UTC(), nullTime(decided)
		out = append(out, o)
	}

	return out, rows.Err()
}

// Objection outcomes.
const (
	ObjectionUpheld   = "upheld"
	ObjectionReversed = "reversed"
	// ObjectionSuperseded: a later decision on the content (a reversal
	// on another objection or report) replaced the decision objected to.
	ObjectionSuperseded = "superseded"
)

// ObjectionDecision is what deciding an objection did.
type ObjectionDecision struct {
	// Party objected.
	Party string
	// Decided are the reports given a new decision by a reversal, the
	// objection's first; empty when upheld.
	Decided []int64
}

// DecideObjection records an admin's decision on the oldest objection
// waiting on the report, or on the party's when party isn't "": upheld
// keeps the decision; reversed turns it around for the content, as a new
// decision on every report of it (decideContent): a hidden text shows
// again, a dismissed one is hidden with d's basis, ground and facts, for
// the statement of reasons. ok is false when no objection waits.
func (s *Store) DecideObjection(ctx context.Context, id, adminID int64, party, outcome, note string, d Decision) (ObjectionDecision, bool, error) {
	var out ObjectionDecision
	var objectionID int64
	var status string
	err := s.db(ctx).QueryRowContext(ctx, `select o.id, o.party, rp.status from report_objections o join reports rp on rp.id = o.report_id
		where o.report_id = $1 and o.decided_at is null and ($2 = '' or o.party = $2)
		order by o.created_at, o.id limit 1 for update`, id, party).Scan(&objectionID, &out.Party, &status)
	if isNoRows(err) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	if _, err := s.exec(ctx, `update report_objections set outcome = $2, decided_at = $3, decided_by = $4 where id = $1`,
		objectionID, outcome, s.now(ctx), adminID); err != nil {
		return out, false, err
	}
	if outcome == ObjectionReversed {
		next := ReportHidden
		if status == ReportHidden {
			next = ReportDismissed
		}
		if out.Decided, err = s.decideContent(ctx, id, adminID, next, d); err != nil {
			return out, false, err
		}
	}

	return out, true, s.AddReportEvent(ctx, id, "objection:"+outcome, adminID, note)
}
