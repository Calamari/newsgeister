package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"app/internal/domain"
)

// StatsRow is what one person's source did on one day (UTC): of the
// stories that arrived that day (one per cluster), how many were shown,
// opened, liked and disliked (the person's latest vote on the story), and
// the sums of the signals of the scored ones, of all and of those read.
// The AI signal counts only where an LLM gave it with enough confidence.
type StatsRow struct {
	Day      time.Time
	SourceID int64
	Arrived  int
	Shown    int
	Opened   int
	Liked    int
	Disliked int
	All      SignalSums
	Read     SignalSums
}

// SignalSums add up signals: Scored counts the stories with any signal.
type SignalSums struct {
	Scored           int
	FactsN, FactsSum int64
	HypeN, HypeSum   int64
	AIN, AISum       int64
}

// Add adds o to r.
func (r *StatsRow) Add(o StatsRow) {
	r.Arrived += o.Arrived
	r.Shown += o.Shown
	r.Opened += o.Opened
	r.Liked += o.Liked
	r.Disliked += o.Disliked
	r.All.add(o.All)
	r.Read.add(o.Read)
}

func (s *SignalSums) add(o SignalSums) {
	s.Scored += o.Scored
	s.FactsN += o.FactsN
	s.FactsSum += o.FactsSum
	s.HypeN += o.HypeN
	s.HypeSum += o.HypeSum
	s.AIN += o.AIN
	s.AISum += o.AISum
}

const statsColumns = `arrived, shown, opened, liked, disliked,
	arrived_scored, arrived_facts_n, arrived_facts_sum, arrived_hype_n, arrived_hype_sum, arrived_ai_n, arrived_ai_sum,
	read_scored, read_facts_n, read_facts_sum, read_hype_n, read_hype_sum, read_ai_n, read_ai_sum`

func scanStats(rows rowScanner, r *StatsRow, extra ...any) error {
	return rows.Scan(append(extra, &r.Arrived, &r.Shown, &r.Opened, &r.Liked, &r.Disliked,
		&r.All.Scored, &r.All.FactsN, &r.All.FactsSum, &r.All.HypeN, &r.All.HypeSum, &r.All.AIN, &r.All.AISum,
		&r.Read.Scored, &r.Read.FactsN, &r.Read.FactsSum, &r.Read.HypeN, &r.Read.HypeSum, &r.Read.AIN, &r.Read.AISum)...)
}

// StatsFreeze is how long a day's stats can still change: the rollup
// rolls up the last StatsFreeze of days again for the people who read,
// voted or changed their subscriptions, and counts the reading and votes
// of a day's stories up to StatsFreeze after it. Older days are frozen.
const StatsFreeze = 8 * 24 * time.Hour

// statsLookback is how long before the first of the days the queries look
// for a cluster's first item and the reading of its stories: stories of a
// cluster come out within two days of each other.
const statsLookback = 3 * 24 * time.Hour

// statsQuery computes stats rows of the people $1 for the stories that
// arrived from $2 to $3, following the stream: a story arrives for a
// person when it is published on a source they follow and haven't paused
// (a ready item, as the stream's candidates), or when they subscribe, if
// that is later, for the stories of the stream window ($5) before; a
// story of several of their sources arrives once, with its first item.
// Shown and opened count any item of the story, read up to StatsFreeze
// after the last day ($6); votes are the latest on any of its items.
const statsQuery = `
	with arrivals as (
		select distinct on (s.user_id, coalesce(i.cluster_id, i.id))
			s.user_id, coalesce(i.cluster_id, i.id) as cluster_id, i.source_id, i.id as item_id,
			greatest(coalesce(i.published_at, i.created_at), s.created_at) as at
		from subscriptions s
		join items i on i.source_id = s.source_id
		where s.user_id = any($1::bigint[]) and not s.paused and i.state = 'ready'
			and coalesce(i.published_at, i.created_at) < $3::timestamp
			and coalesce(i.published_at, i.created_at) >= $2::timestamp - $7::interval - $5::interval
			and coalesce(i.published_at, i.created_at) >= case
				when s.created_at >= $2::timestamp - $7::interval then s.created_at - $5::interval
				else greatest(s.created_at - $5::interval, $2::timestamp - $7::interval) end
		order by s.user_id, coalesce(i.cluster_id, i.id), 5, i.id
	), seen as (
		select ev.user_id, coalesce(i.cluster_id, i.id) as cluster_id,
			bool_or(ev.kind = 'impression') as shown, bool_or(ev.kind = 'open') as opened
		from events ev join items i on i.id = ev.item_id
		where ev.user_id = any($1::bigint[]) and ev.kind in ('impression', 'open')
			and ev.at >= $2::timestamp - $7::interval - $5::interval and ev.at < $3::timestamp + $6::interval
		group by 1, 2
	), voted as (
		select distinct on (v.user_id, coalesce(i.cluster_id, i.id))
			v.user_id, coalesce(i.cluster_id, i.id) as cluster_id, v.value
		from votes v join items i on i.id = v.item_id
		where v.user_id = any($1::bigint[])
			and v.updated_at >= $2::timestamp - $7::interval - $5::interval and v.updated_at < $3::timestamp + $6::interval
		order by v.user_id, coalesce(i.cluster_id, i.id), v.updated_at desc, v.item_id desc
	), facts as (
		select a.user_id, a.at::date as day, a.source_id,
			coalesce(sn.shown, false) as shown, coalesce(sn.opened, false) as opened, vo.value as vote,
			e.facts::int as facts, e.hype::int as hype,
			case when e.llm_scored and coalesce(e.ai_confidence, 1) >= $4::float8 then e.ai_likelihood::int end as ai
		from arrivals a
		left join item_enrichments e on e.item_id = a.item_id
		left join seen sn on sn.user_id = a.user_id and sn.cluster_id = a.cluster_id
		left join voted vo on vo.user_id = a.user_id and vo.cluster_id = a.cluster_id
		where a.at >= $2::timestamp and a.at < $3::timestamp
	)
	select user_id, day, source_id,
		count(*), count(*) filter (where shown), count(*) filter (where opened),
		count(*) filter (where vote = 1), count(*) filter (where vote = -1),
		count(*) filter (where coalesce(facts, hype, ai) is not null),
		count(facts), coalesce(sum(facts), 0), count(hype), coalesce(sum(hype), 0), count(ai), coalesce(sum(ai), 0),
		count(*) filter (where opened and coalesce(facts, hype, ai) is not null),
		count(facts) filter (where opened), coalesce(sum(facts) filter (where opened), 0),
		count(hype) filter (where opened), coalesce(sum(hype) filter (where opened), 0),
		count(ai) filter (where opened), coalesce(sum(ai) filter (where opened), 0)
	from facts group by user_id, day, source_id`

// statsArgs are the arguments of statsQuery after the people and days.
func statsArgs(window time.Duration) []any {
	return []any{domain.AIConfidenceMin, interval(window), interval(StatsFreeze), interval(statsLookback)}
}

func interval(d time.Duration) string {
	return fmt.Sprintf("%d seconds", int64(d/time.Second))
}

// RollUpStats recomputes the stats rows of the people for the days from
// from to to (UTC dates, to excluded), with the stream window window.
// Running it again gives the same rows.
func (s *Store) RollUpStats(ctx context.Context, users []int64, from, to time.Time, window time.Duration) (int64, error) {
	if len(users) == 0 || !from.Before(to) {
		return 0, nil
	}
	from, to = day(from), day(to)
	if _, err := s.exec(ctx, `delete from stats_daily where user_id = any($1::bigint[]) and day >= $2 and day < $3`,
		users, from, to); err != nil {
		return 0, err
	}

	return s.exec(ctx, `insert into stats_daily (user_id, day, source_id, `+statsColumns+`) `+statsQuery,
		append([]any{users, from, to}, statsArgs(window)...)...)
}

// LiveStats computes the person's stats rows from from to to as the
// rollup would, for days it hasn't rolled up yet (today).
func (s *Store) LiveStats(ctx context.Context, userID int64, from, to time.Time, window time.Duration) ([]StatsRow, error) {
	list := []StatsRow{}
	err := s.scanMany(ctx, func(rows rowScanner) error {
		var r StatsRow
		var user int64
		if err := scanStats(rows, &r, &user, &r.Day, &r.SourceID); err != nil {
			return err
		}
		list = append(list, r)

		return nil
	}, statsQuery, append([]any{customPlan, []int64{userID}, from.UTC(), to.UTC()}, statsArgs(window)...)...)

	return list, err
}

// RolledStats are the person's rolled-up stats rows from from to to (UTC
// dates, to excluded).
func (s *Store) RolledStats(ctx context.Context, userID int64, from, to time.Time) ([]StatsRow, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select day, source_id, `+statsColumns+` from stats_daily
		where user_id = $1 and day >= $2 and day < $3`, userID, day(from), day(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []StatsRow{}
	for rows.Next() {
		var r StatsRow
		if err := scanStats(rows, &r, &r.Day, &r.SourceID); err != nil {
			return nil, err
		}
		list = append(list, r)
	}

	return list, rows.Err()
}

// FirstStatsDay is the first day the person has stats for, or the day
// they subscribed first; zero without either.
func (s *Store) FirstStatsDay(ctx context.Context, userID int64) (time.Time, error) {
	var first sql.NullTime
	err := s.db(ctx).QueryRowContext(ctx, `
		select least((select min(day) from stats_daily where user_id = $1),
			(select min(created_at)::date from subscriptions where user_id = $1))`, userID).Scan(&first)
	if !first.Valid {
		return time.Time{}, err
	}

	return first.Time.UTC(), err
}

// StatsRollup is how far the stats rollup got: every day before
// RolledUntil is rolled up, with the events before EventsUntil.
type StatsRollup struct {
	RolledUntil time.Time
	EventsUntil time.Time
}

// StatsRollupState returns the rollup's progress; zero times before its
// first run.
func (s *Store) StatsRollupState(ctx context.Context) (StatsRollup, error) {
	var rolled, events sql.NullTime
	err := s.db(ctx).QueryRowContext(ctx, `select rolled_until, events_until from stats_rollups where id = 1`).Scan(&rolled, &events)
	if isNoRows(err) {
		return StatsRollup{}, nil
	}

	return StatsRollup{RolledUntil: rolled.Time.UTC(), EventsUntil: events.Time.UTC()}, err
}

// SetStatsRollupState stores the rollup's progress.
func (s *Store) SetStatsRollupState(ctx context.Context, state StatsRollup) error {
	_, err := s.exec(ctx, `
		insert into stats_rollups (id, rolled_until, events_until) values (1, $1, $2)
		on conflict (id) do update set rolled_until = excluded.rolled_until, events_until = excluded.events_until`,
		day(state.RolledUntil), state.EventsUntil.UTC())

	return err
}

// StatsUsers are the people with subscriptions, and FirstSubscription the
// day the first of them subscribed.
func (s *Store) StatsUsers(ctx context.Context) ([]int64, time.Time, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select user_id, min(created_at) from subscriptions group by user_id order by user_id`)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer rows.Close()

	var users []int64
	var first time.Time
	for rows.Next() {
		var id int64
		var at time.Time
		if err := rows.Scan(&id, &at); err != nil {
			return nil, time.Time{}, err
		}
		users = append(users, id)
		if first.IsZero() || at.Before(first) {
			first = at
		}
	}

	return users, first.UTC(), rows.Err()
}

// ActiveStatsUsers are the people who read, voted or subscribed between
// from and to: their recent days need rolling up again.
func (s *Store) ActiveStatsUsers(ctx context.Context, from, to time.Time) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select user_id from events where at >= $1 and at < $2 and kind in ('impression', 'open', 'vote')
		union select user_id from votes where updated_at >= $1 and updated_at < $2
		union select user_id from subscriptions where updated_at >= $1 and updated_at < $2
		order by 1`, from.UTC(), to.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		users = append(users, id)
	}

	return users, rows.Err()
}

// SavedSince counts the person's saved stories saved since since (all of
// them for a zero since).
func (s *Store) SavedSince(ctx context.Context, userID int64, since time.Time) (int, error) {
	var n int
	err := s.db(ctx).QueryRowContext(ctx, `select count(*) from saves where user_id = $1 and created_at >= $2`,
		userID, since.UTC()).Scan(&n)

	return n, err
}

// LabelVotes is how the person voted on the stories with one trusted
// label.
type LabelVotes struct {
	Label    string
	Liked    int
	Disliked int
}

// VoteLabels counts the person's likes and dislikes since since by the
// trusted labels of the stories, from their latest 500 votes.
func (s *Store) VoteLabels(ctx context.Context, userID int64, since time.Time) ([]LabelVotes, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		with recent as (
			select item_id, value from votes where user_id = $1 and updated_at >= $2 order by updated_at desc limit 500
		)
		select l, count(*) filter (where r.value = 1), count(*) filter (where r.value = -1)
		from recent r join item_enrichments e on e.item_id = r.item_id, unnest(e.trusted_labels) l
		group by l order by l`, userID, since.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []LabelVotes{}
	for rows.Next() {
		var v LabelVotes
		if err := rows.Scan(&v.Label, &v.Liked, &v.Disliked); err != nil {
			return nil, err
		}
		list = append(list, v)
	}

	return list, rows.Err()
}

// SourceNames are the names of the sources.
func (s *Store) SourceNames(ctx context.Context, ids []int64) (map[int64]string, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select id, coalesce(nullif(title, ''), url) from sources where id = any($1::bigint[])`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	names := map[int64]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		names[id] = name
	}

	return names, rows.Err()
}

func day(t time.Time) time.Time {
	return t.UTC().Truncate(24 * time.Hour)
}
