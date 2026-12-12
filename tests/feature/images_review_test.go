package feature_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/storage"

	"app/internal/images"
	"app/jobs"
	"app/services"
	"app/tests"
)

// itemIDs are the site's items by the slug their URL ends in.
func itemIDs(t *testing.T, ctx context.Context) map[string]int64 {
	t.Helper()
	rows, err := db.From(ctx).QueryContext(ctx, `select id, url from items`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	ids := map[string]int64{}
	for rows.Next() {
		var id int64
		var url string
		if err := rows.Scan(&id, &url); err != nil {
			t.Fatal(err)
		}
		ids[url[strings.LastIndex(url, "/")+1:]] = id
	}

	return ids
}

// A picture URL that failed for a reason of the picture's own isn't
// fetched or decoded again for another item, for a week.
func TestAPictureThatFailedIsNotFetchedAgainForAWeek(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	ctx := client.Context()
	site := newPictureSite(t, "User-agent: *\nAllow: /\n", "first", "second", "third")
	site.serve("icon", servePicture(jpegPicture(t, 64, 64), "image/jpeg"))
	addSource(t, client, site.URL+"/feed.xml")
	client.Command("fetcher:run --once").AssertSuccessful()
	// Three stories with the same picture (an agency's photo, a logo).
	exec(t, ctx, `update items set image_url = $1`, site.URL+"/pictures/icon")
	client.Command("queue:work --queue=default,images --stop-when-empty").AssertSuccessful()

	if n := site.hitsOf("/pictures/icon"); n != 1 {
		t.Errorf("the picture was fetched %d times, want once", n)
	}
	for slug, r := range pictureRecords(t, ctx) {
		if r.Status != "failed" || r.Reason != "small" {
			t.Errorf("%s: %+v", slug, r)
		}
	}
	if n := count(t, ctx, `select count(distinct checked_at) from item_images`); n != 1 {
		t.Errorf("the copies of the failure have %d check times, want the first one's", n)
	}

	// A week later it is tried again.
	exec(t, ctx, `update item_images set checked_at = checked_at - interval '8 days'`)
	client.Command("images:backfill --failed").AssertSuccessful().AssertErrorOutputContains("Queued 3 items")
	client.Command("queue:work --queue=images --stop-when-empty").AssertSuccessful()
	if n := site.hitsOf("/pictures/icon"); n != 2 {
		t.Errorf("after a week the picture was fetched %d times in all, want twice", n)
	}

	// A network error or a server error isn't kept: it may pass.
	for _, reason := range []string{"http_503", "network", "busy", "robots"} {
		for _, cached := range images.Cached {
			if reason == cached {
				t.Errorf("%s is kept for a week", reason)
			}
		}
	}
}

// The picture's own reservation counts: its site's tdmrep.json and its
// response's tdm-reservation header. A reserved picture gets no copy, and
// its URL is remembered.
func TestReservedPicturesGetNoCopy(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	ctx := client.Context()
	site := newPictureSite(t, "User-agent: *\nAllow: /\n", "filed", "header", "free", "again")
	site.tdmFile = `[{"location": "/pictures/filed", "tdm-reservation": 1}]`
	site.serve("filed", servePicture(jpegPicture(t, 900, 500), "image/jpeg"))
	site.serve("header", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("tdm-reservation", "1")
		_, _ = w.Write(jpegPicture(t, 900, 500))
	})
	site.serve("free", servePicture(jpegPicture(t, 900, 500), "image/jpeg"))
	addSource(t, client, site.URL+"/feed.xml")
	client.Command("fetcher:run --once").AssertSuccessful()
	exec(t, ctx, `update items set image_url = $1 where url like '%/again'`, site.URL+"/pictures/header")
	client.Command("queue:work --queue=default,images --stop-when-empty").AssertSuccessful()

	got := pictureRecords(t, ctx)
	for _, slug := range []string{"filed", "header", "again"} {
		if r := got[slug]; r.Status != "skipped" || r.Reason != "picture_tdm" || r.Key != "" {
			t.Errorf("%s: %+v, want skipped for the picture's reservation", slug, r)
		}
	}
	if r := got["free"]; r.Status != "ready" {
		t.Errorf("free: %+v", r)
	}
	if n := site.hitsOf("/pictures/filed"); n != 0 {
		t.Error("a picture its site's tdmrep.json reserves was fetched")
	}
	if n := site.hitsOf("/pictures/header"); n != 1 {
		t.Errorf("the reserved picture was fetched %d times, want once", n)
	}
	if n := count(t, ctx, `select count(*) from item_images where key is not null`); n != 1 {
		t.Errorf("%d pictures stored, want only the free one", n)
	}
}

// A story found while someone looks at a feed in "Add a source" queues
// its enrichment, but no picture.
func TestPreviewItemsQueueNoPicture(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	ctx := client.Context()
	site := newPictureSite(t, "User-agent: *\nAllow: /\n", "preview")
	site.serve("preview", servePicture(jpegPicture(t, 900, 500), "image/jpeg"))
	addSource(t, client, site.URL+"/feed.xml")
	client.Command("fetcher:run --once").AssertSuccessful()
	id := itemIDs(t, ctx)["preview"]
	exec(t, ctx, `delete from jobs`)

	client.Attempt(jobs.ProcessItem{ItemID: id, Preview: true}).AssertSucceeded()
	if n := count(t, ctx, `select count(*) from jobs where queue = 'images'`); n != 0 {
		t.Errorf("a preview item queued %d picture jobs", n)
	}
	if n := count(t, ctx, `select count(*) from jobs where queue = 'enrich-preview'`); n != 1 {
		t.Errorf("%d preview enrichments queued, want 1", n)
	}
}

// A PATCH without show_images leaves the switch as it is.
func TestAPatchWithoutTheSwitchKeepsIt(t *testing.T) {
	client := tests.New(t)
	sourceID := source(t, client, "a")
	page := fmt.Sprintf("/admin/sources/%d", sourceID)
	admin := asAdmin(client).From(page)

	admin.PatchJSON(page, map[string]any{}).AssertRedirect(page)
	admin.Get(page).AssertProp("source.showImages", true)
	admin.PatchJSON(page, map[string]any{"show_images": false}).AssertRedirect(page)
	admin.PatchJSON(page, map[string]any{"title": "ignored"}).AssertRedirect(page)
	admin.Get(page).AssertProp("source.showImages", false)
	admin.PatchJSON("/admin/sources/999999", map[string]any{}).AssertNotFound()
}

// The purge deletes a picture's files before its record, and a file no
// record names once it is older than the grace period.
func TestThePurgeSweepsPictureFilesWithoutARecord(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	pictures := services.From(ctx).Pictures
	disk := storage.Use(pictures.Disk)
	orphan, named := strings.Repeat("e5", 16), strings.Repeat("f6", 16)
	for _, key := range []string{orphan, named} {
		for _, slot := range images.Slots {
			if err := disk.Put(ctx, images.Path(key, slot), []byte("RIFF....WEBP")); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := disk.Put(ctx, "images/notes.txt", []byte("not ours")); err != nil {
		t.Fatal(err)
	}
	id := storyItem(t, ctx, source(t, client, "a"), "Ferry line", harbourStory, "ready", time.Now().UTC())
	exec(t, ctx, `insert into item_images (item_id, source_url, status, key, widths, bytes, checked_at, created_at, updated_at)
		values ($1, 'https://pictures.example/x.jpg', 'ready', $2, '{480,960}', 24, now(), now(), now())`, id, named)

	// Within the grace period a file may be one whose record is on its way.
	client.Command("privacy:prune").AssertSuccessful()
	client.Disk("local").AssertExists(images.Path(orphan, 480))

	swept, err := pictures.Sweep(ctx, services.From(ctx).Store, time.Now().Add(2*time.Hour))
	if err != nil || swept != 2 {
		t.Fatalf("swept %d files (%v), want the orphan's 2", swept, err)
	}
	client.Disk("local").AssertMissing(images.Path(orphan, 480))
	client.Disk("local").AssertMissing(images.Path(orphan, 960))
	client.Disk("local").AssertExists(images.Path(named, 960))
	client.Disk("local").AssertExists("images/notes.txt")
}

// m4: a fetch that stores a picture the purge is about to delete (another
// item's copy of it expired) holds the picture's lock: the purge waits,
// then finds the new record and keeps the files.
func TestThePurgeWaitsForAFetchStoringTheSamePicture(t *testing.T) {
	client := tests.NewCommitting(t)
	ctx := client.Context()
	exec(t, ctx, `truncate item_images`)
	t.Cleanup(func() { _, _ = db.Exec(ctx, `truncate item_images`) })
	st := services.From(ctx).Store
	pictures := services.From(ctx).Pictures
	disk := storage.Use(pictures.Disk)
	key := strings.Repeat("a7", 16)
	for _, slot := range images.Slots {
		if err := disk.Put(ctx, images.Path(key, slot), []byte("RIFF....WEBP")); err != nil {
			t.Fatal(err)
		}
	}
	sourceID := source(t, client, "a")
	old := storyItem(t, ctx, sourceID, "Ferry line", harbourStory, "ready", time.Now().UTC())
	fresh := storyItem(t, ctx, sourceID, "Tram line", harbourStory, "ready", time.Now().UTC())
	exec(t, ctx, `insert into item_images (item_id, source_url, status, key, widths, bytes, checked_at, created_at, updated_at)
		values ($1, 'https://pictures.example/x.jpg', 'ready', $2, '{480,960}', 24, now(), now() - interval '40 days', now())`, old, key)

	locked, release := make(chan struct{}), make(chan struct{})
	stored := make(chan error, 1)
	go func() {
		stored <- db.Transaction(ctx, func(ctx context.Context) error {
			if err := st.LockImage(ctx, key); err != nil {
				return err
			}
			close(locked)
			<-release
			for _, slot := range images.Slots {
				if err := disk.Put(ctx, images.Path(key, slot), []byte("RIFF....WEBP")); err != nil {
					return err
				}
			}
			return st.SaveImage(ctx, images.Stored{ItemID: fresh, SourceURL: "https://pictures.example/x.jpg",
				Picture: images.Picture{Key: key, Variants: []images.Variant{{Slot: 480, Width: 480, Data: []byte("x")}}}})
		})
	}()
	<-locked
	pruned := make(chan error, 1)
	go func() {
		_, err := pictures.Prune(ctx, st, time.Now())
		pruned <- err
	}()
	deadline := time.Now().Add(30 * time.Second)
	for count(t, ctx, `select count(*) from pg_locks where locktype = 'advisory' and not granted`) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the purge never waited for the picture's lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(release)
	if err := errors.Join(<-stored, <-pruned); err != nil {
		t.Fatal(err)
	}

	if n := count(t, ctx, `select count(*) from item_images where item_id = $1`, old); n != 0 {
		t.Error("the expired record is still there")
	}
	for _, slot := range images.Slots {
		if _, err := disk.Get(ctx, images.Path(key, slot)); err != nil {
			t.Errorf("the purge deleted the files the new record names: %v", err)
		}
	}
}

// /img counts each client in memory, far above a page of tiles.
func TestPictureRequestsAreLimitedPerClient(t *testing.T) {
	client := tests.New(t)
	key := strings.Repeat("b8", 16)
	// 500 at once, and 50 a second on top of them.
	served := 0
	for client.Get("/img/"+key+"-480.webp").Status != http.StatusTooManyRequests {
		served++
		if served > 5000 {
			t.Fatal("never limited")
		}
	}
	if served < 500 {
		t.Errorf("limited after %d requests, want 500 at least", served)
	}
	client.Get("/img/"+key+"-480.webp").AssertStatus(http.StatusTooManyRequests).AssertHeader("Retry-After", "1")
	if body := client.Get("/up").Body; !bytes.Contains([]byte(body), []byte("OK")) {
		t.Error("other routes are limited too")
	}
}
