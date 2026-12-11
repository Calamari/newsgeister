package store

import (
	"context"
	"time"
)

// Report statuses.
const (
	ReportOpen      = "open"
	ReportHidden    = "hidden"
	ReportDismissed = "dismissed"
)

// CreateReport stores a report of a recommendation's note, or of a comment
// on it when commentID is set, with a copy of the reported text and its
// author: the report outlives the comment or recommendation, and the admin
// sees what was reported, not what it became. reporterID is 0 for someone
// signed out.
func (s *Store) CreateReport(ctx context.Context, reporterID, recommendationID int64, commentID *int64, reason string) (int64, error) {
	var reporter any
	if reporterID != 0 {
		reporter = reporterID
	}
	var id int64
	err := s.db(ctx).QueryRowContext(ctx, `
		insert into reports (reporter_id, recommendation_id, comment_id, target, snapshot, author_id, reason, created_at)
		select $1, r.id, c.id, case when c.id is null then 'note' else 'comment' end,
			coalesce(c.body, r.note, ''), coalesce(c.user_id, r.from_user_id), $4, $5
		from recommendations r left join comments c on c.id = $3 and c.recommendation_id = r.id
		where r.id = $2 and ($3::bigint is null or c.id is not null)
		returning id`, reporter, recommendationID, commentID, reason, s.now(ctx)).Scan(&id)

	return id, err
}

// AdminReport is a report as /admin/reports lists it: the reported text as
// it was reported and whose it is, never who reported it.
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
}

// Reports lists reports with the status, newest first.
func (s *Store) Reports(ctx context.Context, status string, limit int) ([]AdminReport, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select rp.id, coalesce(rp.recommendation_id, 0), rp.comment_id, rp.target,
			coalesce(au.handle, '')::text, rp.snapshot, rp.reason, rp.status,
			case when rp.target = 'comment' then c.hidden_at is not null else r.note_hidden_at is not null end,
			case when rp.target = 'comment' then c.id is null else r.id is null end,
			coalesce(i.title, ''), rp.created_at, rp.reporter_id is null
		from reports rp
		left join recommendations r on r.id = rp.recommendation_id
		left join items i on i.id = r.item_id
		left join comments c on c.id = rp.comment_id
		left join users au on au.id = rp.author_id
		where rp.status = $1
		order by rp.created_at desc, rp.id desc limit $2`, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	reports := []AdminReport{}
	for rows.Next() {
		var r AdminReport
		if err := rows.Scan(&r.ID, &r.RecommendationID, &r.CommentID, &r.Kind, &r.Author, &r.Text, &r.Reason, &r.Status,
			&r.Removed, &r.Deleted, &r.ItemTitle, &r.CreatedAt, &r.SignedOut); err != nil {
			return nil, err
		}
		r.CreatedAt = r.CreatedAt.UTC()
		reports = append(reports, r)
	}

	return reports, rows.Err()
}

// CountReports counts reports by status.
func (s *Store) CountReports(ctx context.Context) (map[string]int, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select status, count(*) from reports group by status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{ReportOpen: 0, ReportHidden: 0, ReportDismissed: 0}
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

// HandleReport hides the reported note or comment (hide) or leaves it
// (dismiss), and closes every open report of the same text. A deleted
// comment or recommendation has nothing left to hide; its reports close.
func (s *Store) HandleReport(ctx context.Context, id, adminID int64, hide bool) (bool, error) {
	var recommendationID, commentID *int64
	var target string
	err := s.db(ctx).QueryRowContext(ctx, `select recommendation_id, comment_id, target from reports where id = $1`, id).
		Scan(&recommendationID, &commentID, &target)
	if isNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	now := s.now(ctx)
	status := ReportDismissed
	if hide {
		status = ReportHidden
		switch {
		case target == "comment" && commentID != nil:
			_, err = s.exec(ctx, `update comments set hidden_at = $2 where id = $1 and hidden_at is null`, *commentID, now)
		case target == "note" && recommendationID != nil:
			_, err = s.exec(ctx, `update recommendations set note_hidden_at = $2 where id = $1 and note_hidden_at is null`,
				*recommendationID, now)
		}
		if err != nil {
			return false, err
		}
	}
	// The same text: the same comment, or the same recommendation's note.
	// What is gone can't be matched, so only this report closes.
	_, err = s.exec(ctx, `
		update reports set status = $2, handled_by = $3, handled_at = $4
		where id = $1 or (status = 'open' and target = $5 and case $5
			when 'comment' then comment_id = $6
			else recommendation_id = $7 end)`,
		id, status, adminID, now, target, commentID, recommendationID)

	return err == nil, err
}
