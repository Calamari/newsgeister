package feature_test

import (
	"fmt"
	"net/url"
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
	client := tests.New(t, laraveltest.Env(map[string]string{"RAW_HTML_RETENTION_DAYS": "30"}))
	ctx := client.Context()
	old := fmt.Sprintf("raw/%s/1.html", time.Now().AddDate(0, 0, -40).Format("2006/01/02"))
	lastYear := fmt.Sprintf("raw/%s/3.html", time.Now().AddDate(-1, 0, 0).Format("2006/01/02"))
	recent := fmt.Sprintf("raw/%s/2.html", time.Now().AddDate(0, 0, -3).Format("2006/01/02"))
	for _, key := range []string{old, lastYear, recent} {
		if err := storage.Use("local").Put(ctx, key, []byte("<html></html>")); err != nil {
			t.Fatal(err)
		}
	}

	client.Attempt(jobs.PruneRawHTML{}).AssertSucceeded()

	client.Disk("local").AssertMissing(old).AssertMissing(lastYear).AssertExists(recent)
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

func TestAnItemWaitsWhileAnotherProcessUsesItsHost(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"),
		laraveltest.Env(map[string]string{"INGEST_ARTICLE_MAX_WAIT": "50ms"}))
	site := newsSite(t)
	addSource(t, client, site.URL+"/feed.xml")
	client.Command("fetcher:run --once").AssertSuccessful()

	ctx := client.Context()
	st := services.From(ctx).Store
	siteURL, _ := url.Parse(site.URL)
	host := siteURL.Hostname()
	if taken, _, err := st.TakeTurn(ctx, host, "another-process", time.Minute); err != nil || !taken {
		t.Fatalf("TakeTurn = %v, %v", taken, err)
	}

	var id int64
	if err := db.From(ctx).QueryRowContext(ctx, "select min(id) from items").Scan(&id); err != nil {
		t.Fatal(err)
	}

	client.Attempt(jobs.ProcessItem{ItemID: id}).AssertReleased()
	client.AssertDatabaseHas("items", db.Values{"id": id, "state": "discovered"})

	if err := st.EndTurn(ctx, host, "another-process", 0); err != nil {
		t.Fatal(err)
	}
	client.Attempt(jobs.ProcessItem{ItemID: id}).AssertSucceeded()
	client.AssertDatabaseHas("items", db.Values{"id": id, "state": "extracted", "cluster_id": id})
	client.AssertDatabaseHas("jobs", db.Values{"queue": "enrich"})
}

func TestHostTurnsAreKeptInTheDatabase(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	st := services.From(ctx).Store

	taken, _, err := st.TakeTurn(ctx, "news.example", "worker-1", time.Minute)
	if err != nil || !taken {
		t.Fatalf("first TakeTurn = %v, %v; want the turn", taken, err)
	}
	if taken, freeIn, _ := st.TakeTurn(ctx, "news.example", "worker-2", time.Minute); taken || freeIn != 0 {
		t.Errorf("second TakeTurn = %v, %s; want no turn while worker-1 holds it", taken, freeIn)
	}

	if err := st.EndTurn(ctx, "news.example", "worker-2", 0); err != nil {
		t.Fatal(err)
	}
	if taken, _, _ := st.TakeTurn(ctx, "news.example", "worker-2", time.Minute); taken {
		t.Error("another token ended worker-1's turn")
	}

	if err := st.EndTurn(ctx, "news.example", "worker-1", time.Hour); err != nil {
		t.Fatal(err)
	}
	taken, freeIn, _ := st.TakeTurn(ctx, "news.example", "worker-2", time.Minute)
	if taken || freeIn < 59*time.Minute {
		t.Errorf("TakeTurn after the turn = %v, %s; want a wait of the host delay", taken, freeIn)
	}
}

func TestTheSweeperRequeuesItemsWhoseJobWasLost(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	site := newsSite(t)
	addSource(t, client, site.URL+"/feed.xml")
	client.Command("fetcher:run --once").AssertSuccessful()

	ctx := client.Context()
	// The jobs are lost, and one item was last worked on 20 minutes ago.
	_, err := db.Exec(ctx, `delete from jobs`)
	if err != nil {
		t.Fatal(err)
	}
	var lost int64
	err = db.From(ctx).QueryRowContext(ctx, `
		update items set updated_at = now() - interval '20 minutes'
		where id = (select min(id) from items) returning id`).Scan(&lost)
	if err != nil {
		t.Fatal(err)
	}

	client.Attempt(jobs.SweepItems{}).AssertSucceeded()
	client.AssertDatabaseCount("jobs", 1)

	client.Attempt(jobs.SweepItems{}).AssertSucceeded()
	client.AssertDatabaseCount("jobs", 1)

	client.Command("queue:work --queue=default,enrich --stop-when-empty").AssertSuccessful()
	client.AssertDatabaseHas("items", db.Values{"id": lost, "state": "ready"})
}

func TestItemsWaitingForEnrichmentAreSweptOnlyAfterHours(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	ctx := client.Context()
	sourceID := addSource(t, client, "https://news.example/feed.xml")
	waiting := insertItem(t, ctx, sourceID, itemRow{state: "enriched"})
	lost := insertItem(t, ctx, sourceID, itemRow{state: "enriched"})
	_, err := db.Exec(ctx, `update items set updated_at = now() - case when id = $1 then interval '20 minutes' else interval '7 hours' end
		where id in ($1, $2)`, waiting, lost)
	if err != nil {
		t.Fatal(err)
	}

	client.Attempt(jobs.SweepItems{}).AssertSucceeded()

	client.AssertDatabaseCount("jobs", 1)
	var swept []int64
	rows, err := db.From(ctx).QueryContext(ctx, "select id from items where updated_at > now() - interval '1 minute'")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		swept = append(swept, id)
	}
	if len(swept) != 1 || swept[0] != lost {
		t.Errorf("swept %v, want only the item untouched for 7 hours (%d)", swept, lost)
	}
}
