package store

import (
	"context"
	"database/sql"
	"encoding/json"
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
	Named              bool          `json:"named"`
	Basis              string        `json:"basis"`
	Ground             string        `json:"ground"`
	Statement          string        `json:"statement"`
	HandledAt          *time.Time    `json:"handledAt"`
	Objection          string        `json:"objection"`
	ObjectedAt         *time.Time    `json:"objectedAt"`
	ObjectionOutcome   string        `json:"objectionOutcome"`
	ObjectionDecidedAt *time.Time    `json:"objectionDecidedAt"`
	Events             []ReportEvent `json:"events"`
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
		where, order = `rp.objected_at is not null and rp.objection_decided_at is null and $1 <> ''`, `rp.objected_at, rp.id`
	}
	rows, err := s.db(ctx).QueryContext(ctx, `
		select rp.id, coalesce(rp.recommendation_id, 0), rp.comment_id, rp.target,
			coalesce(au.handle, '')::text, rp.snapshot, rp.reason, rp.status,
			case when rp.target = 'comment' then c.hidden_at is not null else coalesce(r.note_hidden_at is not null, false) end,
			case when rp.target = 'comment' then c.id is null when rp.target = 'note' then r.id is null else false end,
			coalesce(i.title, ''), rp.created_at, rp.reporter_id is null, rp.location, rp.explanation, rp.good_faith,
			rp.reporter_name is not null or rp.reporter_email is not null, coalesce(rp.basis, ''), coalesce(rp.ground, ''),
			coalesce(rp.statement, ''), rp.handled_at, coalesce(rp.objection, ''), rp.objected_at,
			coalesce(rp.objection_outcome, ''), rp.objection_decided_at,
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
		var handled, objected, objectionDecided sql.NullTime
		var events []byte
		if err := rows.Scan(&r.ID, &r.RecommendationID, &r.CommentID, &r.Kind, &r.Author, &r.Text, &r.Reason, &r.Status,
			&r.Removed, &r.Deleted, &r.ItemTitle, &r.CreatedAt, &r.SignedOut, &r.Location, &r.Explanation, &r.GoodFaith,
			&r.Named, &r.Basis, &r.Ground, &r.Statement, &handled, &r.Objection, &objected, &r.ObjectionOutcome,
			&objectionDecided, &events); err != nil {
			return nil, err
		}
		r.CreatedAt = r.CreatedAt.UTC()
		r.HandledAt, r.ObjectedAt, r.ObjectionDecidedAt = nullTime(handled), nullTime(objected), nullTime(objectionDecided)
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
		union all select 'objected', count(*) from reports where objected_at is not null and objection_decided_at is null`)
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

// DecideReport hides the reported note or comment or leaves it, and
// closes every open report of the same text with the same decision. A
// deleted comment or recommendation has nothing left to hide; its reports
// close. It returns the IDs of the reports it closed (empty when someone
// decided first).
func (s *Store) DecideReport(ctx context.Context, id, adminID int64, d Decision) ([]int64, error) {
	var recommendationID, commentID *int64
	var target, status string
	err := s.db(ctx).QueryRowContext(ctx, `select recommendation_id, comment_id, target, status from reports where id = $1 for update`, id).
		Scan(&recommendationID, &commentID, &target, &status)
	if isNoRows(err) || (err == nil && status != ReportOpen) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := s.now(ctx)
	status = ReportDismissed
	if d.Hide {
		status = ReportHidden
		if err := s.hideReported(ctx, target, recommendationID, commentID, now); err != nil {
			return nil, err
		}
	}
	// The same text: the same comment, or the same recommendation's note.
	// What is gone can't be matched, so only this report closes.
	rows, err := s.db(ctx).QueryContext(ctx, `
		update reports set status = $2, handled_by = $3, handled_at = $4, basis = $8, ground = $9, statement = $10, automated = false
		where id = $1 or (status = 'open' and target = $5 and target <> 'page' and case $5
			when 'comment' then comment_id = $6
			else recommendation_id = $7 end)
		returning id`,
		id, status, adminID, now, target, commentID, recommendationID, text(d.Basis), text(d.Ground), text(d.Statement))
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var rid int64
		if err := rows.Scan(&rid); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, rid)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, rid := range ids {
		if err := s.AddReportEvent(ctx, rid, "decided:"+status, adminID, d.Ground); err != nil {
			return nil, err
		}
	}

	return ids, nil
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
	ObjectedAt   *time.Time
	Outcome      string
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
	var handled, objected sql.NullTime
	var reporterID, authorID sql.NullInt64
	err := s.db(ctx).QueryRowContext(ctx, `
		select rp.id, rp.target, rp.status, rp.reason, rp.location, rp.snapshot, coalesce(rp.basis, ''), coalesce(rp.ground, ''),
			coalesce(rp.statement, ''), rp.handled_at, rp.objected_at, coalesce(rp.objection_outcome, ''),
			rp.reporter_id, coalesce(ru.email, ''), coalesce(rp.reporter_email, ''), rp.author_id, coalesce(au.email, ''),
			coalesce(au.settings ->> 'summary_language', ''),
			coalesce((select e.note from report_events e where e.report_id = rp.id and e.kind = 'received' order by e.id limit 1), '')
		from reports rp left join users ru on ru.id = rp.reporter_id left join users au on au.id = rp.author_id
		where rp.id = $1`, id).Scan(&p.ID, &p.Target, &p.Status, &p.Reason, &p.Location, &p.Snapshot, &p.Basis, &p.Ground,
		&p.Statement, &handled, &objected, &p.Outcome, &reporterID, &p.ReporterTo, &p.ReporterEnc, &authorID, &p.AuthorTo,
		&p.AuthorLang, &p.ReporterLang)
	if isNoRows(err) {
		return p, false, nil
	}
	p.HandledAt, p.ObjectedAt = nullTime(handled), nullTime(objected)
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

// Object records the one objection to a report's decision; false when
// the report isn't decided or has an objection already.
func (s *Store) Object(ctx context.Context, id int64, party, text string) (bool, error) {
	n, err := s.exec(ctx, `update reports set objection = $2, objected_at = $3
		where id = $1 and status <> 'open' and objected_at is null`, id, text, s.now(ctx))
	if err != nil || n == 0 {
		return false, err
	}

	return true, s.AddReportEvent(ctx, id, "objected:"+party, 0, "")
}

// Objection outcomes.
const (
	ObjectionUpheld   = "upheld"
	ObjectionReversed = "reversed"
)

// DecideObjection records an admin's decision on an objection: upheld
// keeps the decision, reversed turns it around (a hidden text shows again,
// a dismissed one is hidden). False when there is no objection waiting.
//
// Reversing a dismissal hides the text with d's basis, ground and facts,
// for the statement of reasons.
func (s *Store) DecideObjection(ctx context.Context, id, adminID int64, outcome, note string, d Decision) (bool, error) {
	var recommendationID, commentID *int64
	var target, status string
	err := s.db(ctx).QueryRowContext(ctx, `select recommendation_id, comment_id, target, status from reports
		where id = $1 and objected_at is not null and objection_decided_at is null for update`, id).
		Scan(&recommendationID, &commentID, &target, &status)
	if isNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	now := s.now(ctx)
	if outcome == ObjectionReversed {
		next := ReportHidden
		if status == ReportHidden {
			next = ReportDismissed
			err = s.showReported(ctx, target, recommendationID, commentID)
		} else {
			err = s.hideReported(ctx, target, recommendationID, commentID, now)
		}
		if err != nil {
			return false, err
		}
		if next == ReportHidden {
			_, err = s.exec(ctx, `update reports set status = $2, basis = $3, ground = $4, statement = $5 where id = $1`,
				id, next, text(d.Basis), text(d.Ground), text(d.Statement))
		} else {
			_, err = s.exec(ctx, `update reports set status = $2 where id = $1`, id, next)
		}
		if err != nil {
			return false, err
		}
	}
	if _, err := s.exec(ctx, `update reports set objection_outcome = $2, objection_decided_at = $3, objection_decided_by = $4
		where id = $1`, id, outcome, now, adminID); err != nil {
		return false, err
	}

	return true, s.AddReportEvent(ctx, id, "objection:"+outcome, adminID, note)
}
