package feature_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/internal/domain"
	core "app/internal/privacy"
	"app/models"
	"app/privacy"
	"app/services"
	"app/tests"
)

// TestPrivacyBenchmark measures the export and the deletion of a person
// with 50,000 votes, 5,000 read events, 500 recommendations and 1,000
// comments, among 2,000 other people with data of their own (phase 8a:
// the export below 30 s and 200 MB, the deletion below 5 s, and no table
// scan in any cascade). It needs an empty database of its own; each run
// adds a new person to delete:
//
//	PRIVACY_BENCH_DATABASE_URL=postgres://…/newsgeister_privacy_bench go test ./tests/feature -run PrivacyBenchmark -v -timeout 30m
func TestPrivacyBenchmark(t *testing.T) {
	url := os.Getenv("PRIVACY_BENCH_DATABASE_URL")
	if url == "" {
		t.Skip("set PRIVACY_BENCH_DATABASE_URL to an empty database to run the privacy benchmark")
	}
	client := tests.NewOn(t, url)
	ctx := client.Context()

	var others int
	_ = db.From(ctx).QueryRowContext(ctx, "select count(*) from users").Scan(&others)
	if others == 0 {
		start := time.Now()
		for _, statement := range privacyBenchWorld {
			if _, err := db.Exec(ctx, statement); err != nil {
				t.Fatalf("%v\n%s", err, statement)
			}
		}
		t.Logf("seeded the others in %s", time.Since(start).Round(time.Second))
	}
	handle := fmt.Sprintf("bench_%d", time.Now().Unix())
	start := time.Now()
	for _, statement := range privacyBenchPerson {
		if _, err := db.Exec(ctx, strings.ReplaceAll(statement, "{handle}", handle)); err != nil {
			t.Fatalf("%v\n%s", err, statement)
		}
	}
	t.Logf("seeded @%s in %s", handle, time.Since(start).Round(time.Second))
	var id int64
	if err := db.From(ctx).QueryRowContext(ctx, "select id from users where handle = $1", handle).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "analyze"); err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct{ name, query string }{
		{"people", "select count(*) from users"},
		{"votes", "select count(*) from votes"},
		{"events", "select count(*) from events"},
		{"recommendations", "select count(*) from recommendations"},
		{"comments", "select count(*) from comments"},
		{"his votes", "select count(*) from votes where user_id = $1"},
		{"his read events", "select count(*) from events where user_id = $1 and kind = 'open'"},
		{"his events", "select count(*) from events where user_id = $1"},
		{"his recommendations", "select count(*) from recommendations where from_user_id = $1"},
		{"his comments", "select count(*) from comments where user_id = $1"},
		{"comments on his recommendations", "select count(*) from comments c join recommendations r on r.id = c.recommendation_id where r.from_user_id = $1"},
	} {
		var n int
		args := []any{}
		if strings.Contains(check.query, "$1") {
			args = append(args, id)
		}
		if err := db.From(ctx).QueryRowContext(ctx, check.query, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		t.Logf("%-34s %d", check.name, n)
	}

	// No cascade scans a table: every foreign key that deleting a person
	// reaches, as a generic plan like the triggers' own.
	scans := 0
	for _, fk := range cascadeKeys(t, ctx) {
		plan := genericPlan(t, ctx, fmt.Sprintf("select 1 from %s where %s = $1", fk[0], fk[1]))
		if strings.Contains(plan, "Seq Scan") {
			scans++
			t.Errorf("%s.%s: %s", fk[0], fk[1], plan)
		}
	}
	t.Logf("cascade keys checked, table scans: %d", scans)

	user, err := model.Find[models.User](ctx, id)
	if err != nil {
		t.Fatal(err)
	}

	// The export, streamed to nowhere, with the heap sampled every 5 ms.
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	var peak atomic.Uint64
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				if m.HeapInuse > peak.Load() {
					peak.Store(m.HeapInuse)
				}
			}
		}
	}()
	counted := &countingWriter{}
	start = time.Now()
	err = core.Write(ctx, counted, services.From(ctx).Store, id, core.Meta{
		AppName: "NewsGeister", Handle: user.Handle, At: date.Now(ctx), Retention: domain.RetainExports,
	})
	exportTook := time.Since(start)
	close(done)
	if err != nil {
		t.Fatal(err)
	}
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	t.Logf("export: %s, %.1f MB zipped; heap in use before %.1f MB, peak %.1f MB; allocated %.1f MB in all; process peak RSS %s",
		exportTook.Round(time.Millisecond), float64(counted.n)/1e6, float64(before.HeapInuse)/1e6,
		float64(peak.Load())/1e6, float64(after.TotalAlloc-before.TotalAlloc)/1e6, peakRSS())
	archive, err := zip.NewReader(bytes.NewReader(counted.buf.Bytes()), counted.n)
	if err != nil {
		t.Fatal(err)
	}
	var unzipped uint64
	for _, f := range archive.File {
		unzipped += f.UncompressedSize64
		if f.Name == "votes.json" || f.Name == "history.json" || f.Name == "comments.json" {
			t.Logf("  %-14s %.1f MB", f.Name, float64(f.UncompressedSize64)/1e6)
		}
	}
	t.Logf("  %d files, %.1f MB unzipped", len(archive.File), float64(unzipped)/1e6)
	if exportTook > 30*time.Second || peak.Load() > 200<<20 {
		t.Errorf("the export took %s and peaked at %d bytes", exportTook, peak.Load())
	}

	// The export as the job writes it, to the exports disk.
	start = time.Now()
	path, size, err := privacy.Write(ctx, 1, &user)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("export to the disk: %s, %.1f MB (%s)", time.Since(start).Round(time.Millisecond), float64(size)/1e6, path)

	// The deletion, as the job runs it (billing off: CloseAccount does nothing).
	address, err := crypt.EncryptString(ctx, user.Email)
	if err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	if err := (privacy.DeleteAccount{UserID: id, Address: address, Language: "en"}).Handle(ctx); err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	t.Logf("deletion: %s", took.Round(time.Millisecond))
	if took > 5*time.Second {
		t.Errorf("deleting took %s", took)
	}
	for _, check := range []string{"votes", "events", "comments", "saves"} {
		var n int
		_ = db.From(ctx).QueryRowContext(ctx, fmt.Sprintf("select count(*) from %s where user_id = $1", check), id).Scan(&n)
		if n != 0 {
			t.Errorf("%d %s left", n, check)
		}
	}
}

// countingWriter counts what is written and keeps it, to look inside.
type countingWriter struct {
	n   int64
	buf bytes.Buffer
}

func (c *countingWriter) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	return c.buf.Write(p)
}

var _ io.Writer = (*countingWriter)(nil)

// peakRSS is the process's peak resident memory (VmHWM), on Linux.
func peakRSS() string {
	status, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return "unknown"
	}
	for line := range strings.SplitSeq(string(status), "\n") {
		if rest, ok := strings.CutPrefix(line, "VmHWM:"); ok {
			return strings.TrimSpace(rest)
		}
	}

	return "unknown"
}

// privacyBenchWorld: 2,000 people, 60,000 stories from 40 sources, and the
// others' votes, events, friendships, recommendations and comments.
var privacyBenchWorld = []string{
	`insert into users (handle, email, password, email_verified_at, plan, created_at, updated_at)
		select 'other_' || g, 'o' || g || '@example.com', 'x', now(), 'free', now(), now() from generate_series(1, 2000) g`,
	`insert into sources (kind, url, title, activated_at, created_at, updated_at)
		select 'rss', 'https://privacy' || g || '.example/feed.xml', 'Source ' || g, now(), now(), now() from generate_series(1, 40) g`,
	`insert into items (source_id, url, title, published_at, state, language, feed_content, reading_minutes, created_at, updated_at)
		select (select min(id) from sources) + g % 40, 'https://privacy.example/' || g, 'Story ' || g,
			now() - random() * interval '10 days', 'ready', 'en', 'A short teaser of story ' || g, 3, now(), now()
		from generate_series(1, 60000) g`,
	`insert into votes (user_id, item_id, value, created_at, updated_at)
		select (select min(id) from users) + (random() * 1999)::int, (select min(id) from items) + (random() * 59999)::int,
			case when random() < 0.7 then 1 else -1 end, now(), now()
		from generate_series(1, 300000) on conflict do nothing`,
	`insert into events (user_id, item_id, kind, at)
		select (select min(id) from users) + (random() * 1999)::int, (select min(id) from items) + (random() * 59999)::int,
			(array['impression', 'open', 'vote', 'save'])[1 + g % 4], now() - random() * interval '10 days'
		from generate_series(1, 500000) g`,
	`insert into recommendations (from_user_id, item_id, note, public, created_at)
		select (select min(id) from users) + (random() * 1999)::int, (select min(id) from items) + (random() * 59999)::int,
			'Note ' || g, g % 3 = 0, now() - random() * interval '90 days'
		from generate_series(1, 30000) g`,
	`insert into recommendation_recipients (recommendation_id, user_id, created_at)
		select (select min(id) from recommendations) + (random() * 29999)::int, (select min(id) from users) + (random() * 1999)::int, now()
		from generate_series(1, 60000) on conflict do nothing`,
	`insert into comments (recommendation_id, user_id, body, created_at)
		select (select min(id) from recommendations) + (random() * 29999)::int, (select min(id) from users) + (random() * 1999)::int,
			'Comment ' || g, now() - random() * interval '90 days'
		from generate_series(1, 60000) g`,
}

// privacyBenchPerson: the person to export and delete ({handle}), with
// 50,000 votes, 5,000 read events (and 15,000 others), 500
// recommendations, 1,000 comments, 200 friends, saves, a subscription
// per source and comments of others on his recommendations.
var privacyBenchPerson = []string{
	`insert into users (handle, email, password, email_verified_at, plan, created_at, updated_at)
		values ('{handle}', '{handle}@example.com', 'x', now(), 'free', now(), now())`,
	`insert into votes (user_id, item_id, value, created_at, updated_at)
		select u.id, i.id, case when i.id % 3 = 0 then -1 else 1 end, now(), now()
		from users u, (select id from items order by id limit 50000) i where u.handle = '{handle}'`,
	`insert into events (user_id, item_id, kind, at)
		select u.id, (select min(id) from items) + g % 60000, case when g <= 5000 then 'open' else 'impression' end,
			now() - random() * interval '10 days'
		from users u, generate_series(1, 20000) g where u.handle = '{handle}'`,
	`insert into saves (user_id, item_id, created_at)
		select u.id, i.id, now() from users u, (select id from items order by id limit 1000) i where u.handle = '{handle}'`,
	`insert into subscriptions (user_id, source_id, mode, created_at, updated_at)
		select u.id, s.id, 'filter', now(), now() from users u, sources s where u.handle = '{handle}'`,
	`insert into connections (from_user_id, to_user_id, kind, status, created_at, updated_at, accepted_at)
		select u.id, o.id, 'friend', 'accepted', now(), now(), now()
		from users u, (select id from users where handle like 'other_%' order by id limit 200) o where u.handle = '{handle}'`,
	`insert into connections (from_user_id, to_user_id, kind, status, created_at, updated_at, accepted_at)
		select to_user_id, from_user_id, 'friend', 'accepted', now(), now(), now()
		from connections where from_user_id = (select id from users where handle = '{handle}')`,
	`insert into recommendations (from_user_id, item_id, note, public, created_at)
		select u.id, (select min(id) from items) + g * 17, 'His note ' || g, g % 2 = 0, now() - random() * interval '90 days'
		from users u, generate_series(1, 500) g where u.handle = '{handle}'`,
	`insert into recommendation_recipients (recommendation_id, user_id, created_at)
		select r.id, (select min(id) from users) + (r.id % 200), now()
		from recommendations r where r.from_user_id = (select id from users where handle = '{handle}')`,
	`insert into comments (recommendation_id, user_id, body, created_at)
		select (select min(id) from recommendations) + (random() * 29999)::int, u.id, 'His comment ' || g, now()
		from users u, generate_series(1, 1000) g where u.handle = '{handle}'`,
	`insert into comments (recommendation_id, user_id, body, created_at)
		select r.id, (select min(id) from users) + (r.id % 200), 'A friend on his note', now()
		from recommendations r where r.from_user_id = (select id from users where handle = '{handle}')`,
}
