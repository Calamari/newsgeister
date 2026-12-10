package feature_test

import (
	"fmt"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/storage"

	"app/jobs"
	"app/services"
	"app/tests"
)

func TestPruningDeletesRawHTMLPastItsRetention(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("s3"), laraveltest.Env(map[string]string{"RAW_HTML_RETENTION_DAYS": "30"}))
	ctx := client.Context()
	old := fmt.Sprintf("raw/%s/1.html", time.Now().AddDate(0, 0, -40).Format("2006/01/02"))
	recent := fmt.Sprintf("raw/%s/2.html", time.Now().AddDate(0, 0, -3).Format("2006/01/02"))
	for _, key := range []string{old, recent} {
		if err := storage.Use("s3").Put(ctx, key, []byte("<html></html>")); err != nil {
			t.Fatal(err)
		}
	}

	client.Attempt(jobs.PruneRawHTML{}).AssertSucceeded()

	client.Disk("s3").AssertMissing(old).AssertExists(recent)
}

func TestAJobForADeletedItemDoesNothing(t *testing.T) {
	client := tests.New(t)

	client.Attempt(jobs.ProcessItem{ItemID: 424242}).AssertSucceeded()
}

func TestTheSeedSourcesLoad(t *testing.T) {
	client := tests.New(t)

	client.Command("db:seed sources").AssertSuccessful()

	client.AssertDatabaseHas("sources", db.Values{"url": "https://www.tagesschau.de/index~rss2.xml", "health": "ok"})
	client.AssertDatabaseHas("sources", db.Values{"url": "https://hackernewsrss.com/feed.xml"})
}

func TestAnItemWaitsWhileItsHostIsBusy(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"), laraveltest.FakeDisk("s3"),
		laraveltest.Env(map[string]string{"INGEST_ARTICLE_MAX_WAIT": "50ms"}))
	slow := make(chan struct{})
	site := newsSite(t, slow)
	addSource(t, client, site.URL+"/feed.xml")
	client.Command("fetcher:run --once").AssertSuccessful()

	ctx := client.Context()
	busy := make(chan struct{})
	go func() {
		defer close(busy)
		_, _ = services.From(ctx).Client.Get(ctx, site.URL+"/slow", nil, 0)
	}()
	t.Cleanup(func() { close(slow); <-busy })
	time.Sleep(100 * time.Millisecond)

	var id int64
	if err := db.From(ctx).QueryRowContext(ctx, "select min(id) from items").Scan(&id); err != nil {
		t.Fatal(err)
	}

	client.Attempt(jobs.ProcessItem{ItemID: id}).AssertReleased()
	client.AssertDatabaseHas("items", db.Values{"id": id, "state": "discovered"})
}
