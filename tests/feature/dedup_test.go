package feature_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/internal/domain"
	"app/internal/ingest"
	"app/services"
	"app/tests"
)

const storyHash uint64 = 0x877de7cd0264a0e1

type itemRow struct {
	state       domain.ItemState
	simhash     *uint64
	canonical   string
	clusterID   *int64
	duplicateOf *int64
}

func insertItem(t *testing.T, ctx context.Context, sourceID int64, row itemRow) int64 {
	t.Helper()

	var simhash any
	if row.simhash != nil {
		simhash = int64(*row.simhash)
	}
	canonical := row.canonical
	if canonical == "" {
		canonical = fmt.Sprintf("https://news.example/%d", itemNumber.Add(1))
	}

	var id int64
	err := db.From(ctx).QueryRowContext(ctx, `
		insert into items (source_id, url, canonical_url, state, simhash, cluster_id, duplicate_of, created_at, updated_at)
		values ($1, $2, $2, $3, $4, $5, $6, now(), now())
		returning id`,
		sourceID, canonical, string(row.state), simhash, row.clusterID, row.duplicateOf,
	).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}

	return id
}

var itemNumber atomic.Int64

func hashOf(h uint64) *uint64 { return &h }

func TestNearDuplicatesMatchOnlyReadyItems(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	sourceID := addSource(t, client, "https://news.example/feed.xml")
	st := services.From(ctx).Store
	since := time.Now().AddDate(0, 0, -7)

	for _, state := range []domain.ItemState{domain.StateFailed, domain.StateDuplicate, domain.StateExtracted} {
		insertItem(t, ctx, sourceID, itemRow{state: state, simhash: hashOf(storyHash)})
	}
	copyOf := domain.Item{ID: 1 << 40, Simhash: hashOf(storyHash ^ 0b111)}

	if _, err := st.NearDuplicate(ctx, copyOf, since, 3); !errors.Is(err, ingest.ErrNotFound) {
		t.Fatalf("err = %v, want no match among failed, duplicate and unfinished items", err)
	}

	ready := insertItem(t, ctx, sourceID, itemRow{state: domain.StateReady, simhash: hashOf(storyHash)})
	if id, err := st.NearDuplicate(ctx, copyOf, since, 3); id != ready || err != nil {
		t.Errorf("NearDuplicate = %d, %v; want the ready item %d", id, err, ready)
	}

	// 4 bits, each in another band: too far for 3, found by the window scan for 5.
	farther := domain.Item{ID: 1 << 40, Simhash: hashOf(storyHash ^ (1 | 1<<16 | 1<<32 | 1<<48))}
	if _, err := st.NearDuplicate(ctx, farther, since, 3); !errors.Is(err, ingest.ErrNotFound) {
		t.Errorf("err = %v at 4 bits, want no match within 3", err)
	}
	if id, _ := st.NearDuplicate(ctx, farther, since, 5); id != ready {
		t.Errorf("NearDuplicate within 5 bits = %d, want %d", id, ready)
	}
}

func TestDuplicatesJoinTheClusterOfTheirOriginal(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	sourceID := addSource(t, client, "https://news.example/feed.xml")
	st := services.From(ctx).Store

	original := insertItem(t, ctx, sourceID, itemRow{state: domain.StateReady})
	if _, err := db.Exec(ctx, "update items set cluster_id = id where id = $1", original); err != nil {
		t.Fatal(err)
	}
	firstCopy := insertItem(t, ctx, sourceID, itemRow{state: domain.StateDuplicate, clusterID: &original, duplicateOf: &original})
	secondCopy := insertItem(t, ctx, sourceID, itemRow{state: domain.StateExtracted})

	if err := st.MarkDuplicate(ctx, secondCopy, firstCopy); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("items", db.Values{"id": secondCopy, "state": "duplicate", "duplicate_of": firstCopy, "cluster_id": original})

	// An item that others joined while it was unfinished takes them along
	// when it turns out to be a copy itself.
	pending := insertItem(t, ctx, sourceID, itemRow{state: domain.StateExtracted})
	follower := insertItem(t, ctx, sourceID, itemRow{state: domain.StateExtracted})
	if err := st.MarkDuplicate(ctx, follower, pending); err != nil {
		t.Fatal(err)
	}
	if err := st.MarkDuplicate(ctx, pending, original); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("items", db.Values{"id": follower, "duplicate_of": pending, "cluster_id": original})
}

func TestAFailedItemDoesNotOwnItsCanonicalURL(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	sourceID := addSource(t, client, "https://news.example/feed.xml")
	st := services.From(ctx).Store

	insertItem(t, ctx, sourceID, itemRow{state: domain.StateFailed, canonical: "https://news.example/story"})

	if _, err := st.ItemWithCanonicalURL(ctx, sourceID, "https://news.example/story", 0); !errors.Is(err, ingest.ErrNotFound) {
		t.Errorf("err = %v, want the failed item ignored", err)
	}
}

// Without the simhash locks both copies would look for an original at the
// same time, find none, and both pass as unique.
func TestTwoCopiesDedupedAtOnceBecomeOneUniqueItemAndADuplicate(t *testing.T) {
	client := tests.NewCommitting(t)
	ctx := client.Context()
	sourceID := addSource(t, client, "https://news.example/feed.xml")
	processor := services.From(ctx).Processor

	for round := range 20 {
		// Each round's story is far from the earlier rounds' ones.
		story := storyHash ^ uint64(round+1)*0x9e3779b97f4a7c15
		first := insertItem(t, ctx, sourceID, itemRow{state: domain.StateExtracted, simhash: hashOf(story)})
		second := insertItem(t, ctx, sourceID, itemRow{state: domain.StateExtracted, simhash: hashOf(story ^ 1)})

		var wg sync.WaitGroup
		for _, id := range []int64{first, second} {
			wg.Go(func() {
				if err := processor.Process(ctx, id); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()

		var unique, duplicates int
		err := db.From(ctx).QueryRowContext(ctx, `
			select count(*) filter (where state = 'extracted' and cluster_id = id),
				count(*) filter (where state = 'duplicate')
			from items where id in ($1, $2)`, first, second).Scan(&unique, &duplicates)
		if err != nil {
			t.Fatal(err)
		}
		if unique != 1 || duplicates != 1 {
			t.Fatalf("round %d: %d unique and %d duplicates, want one of each", round, unique, duplicates)
		}
	}
}
