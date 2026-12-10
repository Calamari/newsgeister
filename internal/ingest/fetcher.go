package ingest

import (
	"context"
	"errors"
	"strings"
	"time"

	"app/internal/domain"
)

// Fetcher polls sources' feeds and turns new entries into discovered items.
type Fetcher struct {
	Config   Config
	Client   *Client
	Store    Store
	Schedule Schedule
	// Transaction wraps inserting a feed's items, updating its source and
	// enqueueing the items, so the three happen together.
	Transaction Transaction
	// Enqueue queues the processing of new items.
	Enqueue func(ctx context.Context, itemIDs []int64) error
	Now     func(ctx context.Context) time.Time
}

// Poll is the result of fetching one source.
type Poll struct {
	Entries     int
	NewItems    int
	NotModified bool
	Err         error
}

// ClaimDue leases up to limit due sources for lease.
func (f *Fetcher) ClaimDue(ctx context.Context, limit int, lease time.Duration) ([]domain.Source, error) {
	now := f.Now(ctx)

	return f.Store.ClaimDueSources(ctx, now, now.Add(lease), limit)
}

// Poll fetches src's feed, records the outcome on the source and queues its
// new items. A failed fetch is recorded and reported in Poll.Err; the error
// returned is a database or queue failure.
func (f *Fetcher) Poll(ctx context.Context, src domain.Source) (Poll, error) {
	feed, err := f.Client.FetchFeed(ctx, src)
	if ctx.Err() != nil {
		return Poll{}, ctx.Err()
	}
	now := f.Now(ctx)
	if err != nil {
		return Poll{Err: err}, f.Store.RecordFetch(ctx, src.ID, f.failure(src, err, now))
	}

	entries := f.fresh(feed.Entries, now)
	outcome := f.success(src, feed, now)

	var ids []int64
	err = f.Transaction(ctx, func(ctx context.Context) error {
		var err error
		ids, err = f.Store.InsertItems(ctx, src.ID, entries, now)
		if err != nil {
			return err
		}
		if err := f.Store.RecordFetch(ctx, src.ID, outcome); err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}

		return f.Enqueue(ctx, ids)
	})

	return Poll{Entries: len(feed.Entries), NewItems: len(ids), NotModified: feed.NotModified}, err
}

func (f *Fetcher) success(src domain.Source, feed Feed, now time.Time) FetchOutcome {
	interval := f.Schedule.Interval(src.FetchInterval, nil, now)
	if !feed.NotModified {
		interval = f.Schedule.Interval(src.FetchInterval, publishedDates(feed.Entries), now)
	}

	return FetchOutcome{
		FetchedAt:    now,
		NextFetchAt:  now.Add(interval),
		Interval:     interval,
		Health:       f.Schedule.Health(src.Health, 0),
		ETag:         feed.ETag,
		LastModified: feed.LastModified,
		Kind:         feed.Kind,
		Title:        feed.Title,
		SiteURL:      feed.SiteURL,
		Language:     feed.Language,
	}
}

func (f *Fetcher) failure(src domain.Source, err error, now time.Time) FetchOutcome {
	failures := src.ConsecutiveFailures + 1

	return FetchOutcome{
		FetchedAt:           now,
		NextFetchAt:         now.Add(f.Schedule.Backoff(failures)),
		Interval:            f.Schedule.Interval(src.FetchInterval, nil, now),
		Health:              f.Schedule.Health(src.Health, failures),
		ConsecutiveFailures: failures,
		Error:               ErrorMessage(err),
		ETag:                src.ETag,
		LastModified:        src.LastModified,
	}
}

// fresh drops entries published longer ago than MaxEntryAge. Undated
// entries stay.
func (f *Fetcher) fresh(entries []Entry, now time.Time) []Entry {
	if f.Config.MaxEntryAge <= 0 {
		return entries
	}

	cutoff := now.Add(-f.Config.MaxEntryAge)
	var fresh []Entry
	for _, entry := range entries {
		if entry.PublishedAt == nil || entry.PublishedAt.After(cutoff) {
			fresh = append(fresh, entry)
		}
	}

	return fresh
}

func publishedDates(entries []Entry) []time.Time {
	var dates []time.Time
	for _, entry := range entries {
		if entry.PublishedAt != nil {
			dates = append(dates, *entry.PublishedAt)
		}
	}

	return dates
}

// ErrorMessage shortens an error for storage on a source or item.
func ErrorMessage(err error) string {
	if err == nil {
		return ""
	}

	var busy *BusyError
	if errors.As(err, &busy) {
		return "host busy"
	}

	msg := err.Error()
	if len(msg) > 500 {
		msg = strings.ToValidUTF8(msg[:500], "")
	}

	return msg
}
