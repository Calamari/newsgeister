package store

import (
	"context"
	"database/sql"
	"net/url"
	"time"

	"app/internal/domain"
	"app/internal/policy"
)

// isRecipient is the condition that person v is a recipient of
// recommendation r.
func isRecipient(v string) string {
	return `exists (select from recommendation_recipients rr where rr.recommendation_id = r.id and rr.user_id = ` + v + `)`
}

// mayReadRecommendation is policy.SeeRecommendation as SQL, for person v
// and recommendation r: the lists use it to read only what the policy
// allows, and check every row with the policy again.
func mayReadRecommendation(v string) string {
	return `(r.from_user_id = ` + v + ` or ((r.public or ` + isRecipient(v) + `) and not ` + eitherBlocked(v, "r.from_user_id") + `))`
}

// RecommendationRow is a recommendation as the lists read it, with what the
// policy needs to decide on it for the viewer.
type RecommendationRow struct {
	ID         int64
	FromID     int64
	FromHandle string
	ItemID     int64
	Note       string
	NoteHidden bool
	Public     bool
	CreatedAt  time.Time
	// ArrivedAt is when it reached the viewer's inbox (inbox only).
	ArrivedAt time.Time
	Unread    bool
	Relation  policy.Relation
	Recipient bool
}

// Policy returns the recommendation as the policy sees it.
func (r RecommendationRow) Policy() policy.Recommendation {
	return policy.Recommendation{Public: r.Public, Recipient: r.Recipient}
}

const recommendationColumns = `r.id, r.from_user_id, u.handle::text, r.item_id, coalesce(r.note, ''), r.note_hidden_at is not null,
	r.public, r.created_at`

func (s *Store) recommendations(ctx context.Context, viewer int64, extra int, query string, args ...any) ([]RecommendationRow, error) {
	rows, err := s.db(ctx).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []RecommendationRow{}
	for rows.Next() {
		var r RecommendationRow
		r.Relation.Viewer = viewer
		dest := []any{&r.ID, &r.FromID, &r.FromHandle, &r.ItemID, &r.Note, &r.NoteHidden, &r.Public, &r.CreatedAt,
			&r.Recipient, &r.Relation.Friends, &r.Relation.Blocking, &r.Relation.BlockedBy}
		if extra > 0 {
			dest = append(dest, &r.ArrivedAt, &r.Unread)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		r.Relation.Owner = r.FromID
		r.CreatedAt = r.CreatedAt.UTC()
		r.ArrivedAt = r.ArrivedAt.UTC()
		list = append(list, r)
	}

	return list, rows.Err()
}

// factColumns are the columns recommendations scans after the
// recommendation's own: whether $1 is a recipient, and $1's relation to the
// recommender.
var factColumns = isRecipient("$1") + `, ` + relationColumns("$1", "r.from_user_id")

// Inbox are the recommendations sent to me, newest arrival first, without
// those of people hidden by a block.
func (s *Store) Inbox(ctx context.Context, me int64, limit, offset int) ([]RecommendationRow, error) {
	return s.recommendations(ctx, me, 2, `
		select `+recommendationColumns+`, `+factColumns+`, rr.created_at, rr.read_at is null
		from recommendation_recipients rr
		join recommendations r on r.id = rr.recommendation_id
		join users u on u.id = r.from_user_id
		where rr.user_id = $1 and not `+eitherBlocked("$1", "r.from_user_id")+`
		order by rr.created_at desc, rr.recommendation_id desc limit $2 offset $3`, me, limit, offset)
}

// UnreadCap is where UnreadCount stops counting: the app shows "99+" from
// there, and a huge unread inbox costs no more than a small one.
const UnreadCap = 100

// UnreadCount is how many recommendations in my inbox I haven't opened, up
// to UnreadCap.
func (s *Store) UnreadCount(ctx context.Context, me int64) (int, error) {
	var n int
	err := s.db(ctx).QueryRowContext(ctx, `
		select count(*) from (
			select from recommendation_recipients rr join recommendations r on r.id = rr.recommendation_id
			where rr.user_id = $1 and rr.read_at is null and not `+eitherBlocked("$1", "r.from_user_id")+`
			limit $2
		) unread`, me, UnreadCap).Scan(&n)

	return n, err
}

// MarkRead marks recommendations in my inbox as opened.
func (s *Store) MarkRead(ctx context.Context, me int64, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := s.exec(ctx, `
		update recommendation_recipients set read_at = $3
		where user_id = $1 and recommendation_id = any($2::bigint[]) and read_at is null`, me, ids, s.now(ctx))

	return err
}

// FriendsFeed are my friends' recommendations that I may see, newest first.
// It is built at read time (architecture §8.3): the newest few of each
// friend, merged.
func (s *Store) FriendsFeed(ctx context.Context, me int64, limit, offset int) ([]RecommendationRow, error) {
	return s.recommendations(ctx, me, 0, `
		select `+recommendationColumns+`, `+factColumns+`
		from `+friendsOf("$1")+` as f(id)
		cross join lateral (
			select r.* from recommendations r
			where r.from_user_id = f.id and (r.public or `+isRecipient("$1")+`)
			order by r.created_at desc, r.id desc limit $2::int + $3::int
		) r
		join users u on u.id = r.from_user_id
		order by r.created_at desc, r.id desc limit $2 offset $3`, me, limit, offset)
}

// PersonsRecommendations are the owner's recommendations that the viewer
// (0 signed out) may see, newest first: public ones, and for a signed-in
// viewer those sent to them; all of them for the owner.
func (s *Store) PersonsRecommendations(ctx context.Context, viewer, owner int64, limit, offset int) ([]RecommendationRow, error) {
	if viewer == 0 {
		return s.recommendations(ctx, 0, 0, `
			select `+recommendationColumns+`, false, false, false, false
			from recommendations r join users u on u.id = r.from_user_id
			where r.from_user_id = $1 and r.public
			order by r.created_at desc, r.id desc limit $2 offset $3`, owner, limit, offset)
	}

	return s.recommendations(ctx, viewer, 0, `
		select `+recommendationColumns+`, `+factColumns+`
		from recommendations r join users u on u.id = r.from_user_id
		where r.from_user_id = $2 and (r.from_user_id = $1 or r.public or `+isRecipient("$1")+`)
		order by r.created_at desc, r.id desc limit $3 offset $4`, viewer, owner, limit, offset)
}

// CountPublicRecommendations is how many public recommendations the person
// has.
func (s *Store) CountPublicRecommendations(ctx context.Context, owner int64) (int, error) {
	var n int
	err := s.db(ctx).QueryRowContext(ctx, `select count(*) from recommendations where from_user_id = $1 and public`, owner).Scan(&n)

	return n, err
}

// VisibleRecommendationCounts counts, per owner, the recommendations the
// viewer may see.
func (s *Store) VisibleRecommendationCounts(ctx context.Context, viewer int64, owners []int64) (map[int64]int, error) {
	counts := map[int64]int{}
	if len(owners) == 0 {
		return counts, nil
	}
	rows, err := s.db(ctx).QueryContext(ctx, `
		select r.from_user_id, count(*) from recommendations r
		where r.from_user_id = any($2::bigint[]) and `+mayReadRecommendation("$1")+`
		group by r.from_user_id`, viewer, owners)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var owner int64
		var n int
		if err := rows.Scan(&owner, &n); err != nil {
			return nil, err
		}
		counts[owner] = n
	}

	return counts, rows.Err()
}

// Recommendation reads one recommendation with the viewer's facts.
func (s *Store) Recommendation(ctx context.Context, viewer, id int64) (RecommendationRow, bool, error) {
	list, err := s.recommendations(ctx, viewer, 0, `
		select `+recommendationColumns+`, `+factColumns+`
		from recommendations r join users u on u.id = r.from_user_id where r.id = $2`, viewer, id)
	if err != nil || len(list) == 0 {
		return RecommendationRow{}, false, err
	}

	return list[0], true, nil
}

// NewRecommendation is a recommendation to store.
type NewRecommendation struct {
	FromID int64
	ItemID int64
	Note   string
	Public bool
}

// CreateRecommendation stores a recommendation and returns its id.
func (s *Store) CreateRecommendation(ctx context.Context, r NewRecommendation) (int64, error) {
	var id int64
	err := s.db(ctx).QueryRowContext(ctx, `
		insert into recommendations (from_user_id, item_id, note, public, created_at) values ($1, $2, $3, $4, $5) returning id`,
		r.FromID, r.ItemID, text(r.Note), r.Public, s.now(ctx)).Scan(&id)

	return id, err
}

// AddRecipient puts a recommendation in a person's inbox (once).
func (s *Store) AddRecipient(ctx context.Context, recommendationID, userID int64) error {
	_, err := s.exec(ctx, `
		insert into recommendation_recipients (recommendation_id, user_id, created_at) values ($1, $2, $3)
		on conflict (recommendation_id, user_id) where user_id is not null do nothing`,
		recommendationID, userID, s.now(ctx))

	return err
}

// AddInviteRecipient makes an invite a recipient of a recommendation until
// the invited person signs up.
func (s *Store) AddInviteRecipient(ctx context.Context, recommendationID, inviteID int64) error {
	_, err := s.exec(ctx, `
		insert into recommendation_recipients (recommendation_id, invite_id, created_at) values ($1, $2, $3)`,
		recommendationID, inviteID, s.now(ctx))

	return err
}

// RecommendationsSince counts the recommendations the person made since.
func (s *Store) RecommendationsSince(ctx context.Context, userID int64, since time.Time) (int, error) {
	var n int
	err := s.db(ctx).QueryRowContext(ctx, `
		select count(*) from recommendations where from_user_id = $1 and created_at >= $2`, userID, since).Scan(&n)

	return n, err
}

// PublicStory is what the public page shows of a recommended item: title,
// source, date, the link to the original and the signals. No text of the
// article and no summary.
type PublicStory struct {
	ID          int64          `json:"id"`
	Title       string         `json:"title"`
	Source      string         `json:"source"`
	URL         string         `json:"url"`
	PublishedAt time.Time      `json:"publishedAt"`
	Signals     domain.Signals `json:"signals"`
}

// PublicStories reads the public face of the items.
func (s *Store) PublicStories(ctx context.Context, ids []int64) (map[int64]PublicStory, error) {
	stories := map[int64]PublicStory{}
	if len(ids) == 0 {
		return stories, nil
	}
	rows, err := s.db(ctx).QueryContext(ctx, `
		select i.id, coalesce(i.title, ''), coalesce(nullif(s.title, ''), s.url), coalesce(i.canonical_url, i.url),
			coalesce(i.published_at, i.created_at), `+signalColumns+`
		from items i join sources s on s.id = i.source_id
		left join item_enrichments e on e.item_id = i.id
		where i.id = any($1::bigint[])`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p PublicStory
		var facts, hype, ai sql.NullInt64
		var aiConfidence sql.NullFloat64
		var raw string
		if err := rows.Scan(&p.ID, &p.Title, &p.Source, &raw, &p.PublishedAt, &facts, &hype, &ai, &aiConfidence); err != nil {
			return nil, err
		}
		p.URL = webLink(raw)
		p.PublishedAt = p.PublishedAt.UTC()
		p.Signals = scanSignals(facts, hype, ai, aiConfidence)
		stories[p.ID] = p
	}

	return stories, rows.Err()
}

// webLink keeps only http(s) links to a host; anything else is no link.
func webLink(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return ""
	}

	return u.String()
}

// ItemTitles returns the titles of the items.
func (s *Store) ItemTitles(ctx context.Context, ids []int64) (map[int64]string, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select id, coalesce(title, '') from items where id = any($1::bigint[])`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	titles := map[int64]string{}
	for rows.Next() {
		var id int64
		var title string
		if err := rows.Scan(&id, &title); err != nil {
			return nil, err
		}
		titles[id] = title
	}

	return titles, rows.Err()
}
