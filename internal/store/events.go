package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Event is one entry of a person's reading log.
type Event struct {
	UserID int64
	ItemID int64
	Kind   string
	At     time.Time
	Meta   map[string]any
}

// Event kinds.
const (
	EventImpression = "impression"
	EventOpen       = "open"
	EventVote       = "vote"
	EventSave       = "save"
	EventUnsave     = "unsave"
	// EventRecommend: the person recommended the item. It counts only in
	// their own stats, never in ranking.
	EventRecommend = "recommend"
)

// RecordEvents appends events to the log, making sure first that their
// months have a partition (a failed insert would abort the surrounding
// transaction, so this checks before, not after).
func (s *Store) RecordEvents(ctx context.Context, events []Event) error {
	if len(events) == 0 {
		return nil
	}
	months := map[string]time.Time{}
	for _, e := range events {
		months[partitionName(e.At)] = e.At
	}
	for name, at := range months {
		var exists bool
		if err := s.db(ctx).QueryRowContext(ctx, `select to_regclass($1) is not null`, name).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			if err := s.EnsureEventPartitions(ctx, at, 1); err != nil {
				return err
			}
		}
	}

	return s.insertEvents(ctx, events)
}

func partitionName(at time.Time) string {
	return "events_" + at.UTC().Format("2006_01")
}

func (s *Store) insertEvents(ctx context.Context, events []Event) error {
	users := make([]int64, len(events))
	items := make([]*int64, len(events))
	kinds := make([]string, len(events))
	ats := make([]time.Time, len(events))
	metas := make([]*string, len(events))
	for i, e := range events {
		users[i], kinds[i], ats[i] = e.UserID, e.Kind, e.At.UTC()
		if e.ItemID != 0 {
			items[i] = &e.ItemID
		}
		if len(e.Meta) > 0 {
			meta, err := json.Marshal(e.Meta)
			if err != nil {
				return err
			}
			text := string(meta)
			metas[i] = &text
		}
	}

	_, err := s.exec(ctx, `
		insert into events (user_id, item_id, kind, at, meta)
		select * from unnest($1::bigint[], $2::bigint[], $3::text[], $4::timestamp[], $5::jsonb[])`,
		users, items, kinds, ats, metas)

	return err
}

// EnsureEventPartitions creates the monthly partitions of events for the
// month of from and the months-1 months after it, where they are missing.
func (s *Store) EnsureEventPartitions(ctx context.Context, from time.Time, months int) error {
	from = from.UTC()
	start := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.UTC)
	for range months {
		end := start.AddDate(0, 1, 0)
		// The lock makes concurrent callers (two schedulers, a deploy) wait
		// for each other instead of failing on a duplicate table.
		_, err := s.exec(ctx, fmt.Sprintf(`do $$ begin
				perform pg_advisory_xact_lock(hashtext('events.partitions'));
				create table if not exists %s partition of events for values from ('%s') to ('%s');
			end $$`,
			partitionName(start), start.Format(time.DateOnly), end.Format(time.DateOnly)))
		if err != nil {
			return err
		}
		start = end
	}

	return nil
}
