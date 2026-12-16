package feature_test

import (
	"bytes"
	"context"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/storage"

	"app/database/factories"
	"app/internal/domain"
	"app/internal/images"
	"app/jobs"
	"app/services"
	"app/tests"
)

func jpegPicture(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x % 256), uint8(y % 256), 120, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

// pictureSite serves a feed whose entries each name a picture of the
// site's own: /pictures/<slug>. What each picture path answers is up to
// the test (pictures); the requests the site saw are kept by path, with
// their user agent.
type pictureSite struct {
	*httptest.Server
	mu       sync.Mutex
	seen     map[string]string
	hits     map[string]int
	pictures map[string]http.HandlerFunc
	// tdmFile is the site's /.well-known/tdmrep.json, none when empty.
	tdmFile string
}

func newPictureSite(t *testing.T, robots string, slugs ...string) *pictureSite {
	t.Helper()
	site := &pictureSite{seen: map[string]string{}, hits: map[string]int{}, pictures: map[string]http.HandlerFunc{}}
	site.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		site.mu.Lock()
		site.seen[r.URL.Path] = r.Header.Get("User-Agent")
		site.hits[r.URL.Path]++
		handler := site.pictures[strings.TrimPrefix(r.URL.Path, "/pictures/")]
		tdmFile := site.tdmFile
		site.mu.Unlock()
		switch {
		case r.URL.Path == "/robots.txt":
			fmt.Fprint(w, robots)
		case r.URL.Path == "/.well-known/tdmrep.json" && tdmFile != "":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, tdmFile)
		case r.URL.Path == "/feed.xml":
			w.Header().Set("Content-Type", "application/rss+xml")
			var entries strings.Builder
			for _, slug := range slugs {
				fmt.Fprintf(&entries, `<item><title>Story %[2]s</title><link>%[1]s/articles/%[2]s</link><guid>%[1]s/articles/%[2]s</guid>
<pubDate>%[3]s</pubDate><enclosure url="%[1]s/pictures/%[2]s" type="image/jpeg" length="1"/></item>`,
					site.URL, slug, time.Now().Add(-time.Hour).UTC().Format(time.RFC1123Z))
			}
			fmt.Fprint(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>Picture Post</title><link>`+site.URL+
				`</link>`+entries.String()+`</channel></rss>`)
		case strings.HasPrefix(r.URL.Path, "/articles/"):
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			slug := strings.TrimPrefix(r.URL.Path, "/articles/")
			fmt.Fprint(w, article("Story "+slug, storyText(slug)))
		case handler != nil:
			handler(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(site.Close)

	return site
}

// storyText writes an article of its own for each slug, made of made-up
// words, so that the stories of a site aren't near duplicates of each other.
func storyText(slug string) string {
	seed := fnv.New64a()
	seed.Write([]byte(slug))
	rng := rand.New(rand.NewPCG(seed.Sum64(), 7))
	var text strings.Builder
	for range 3 {
		text.WriteString("<p>")
		for i := range 70 {
			if i > 0 {
				text.WriteString(" ")
			}
			for range 3 + rng.IntN(6) {
				text.WriteByte(byte('a' + rng.IntN(26)))
			}
		}
		text.WriteString(".</p>")
	}

	return text.String()
}

func (s *pictureSite) serve(slug string, h http.HandlerFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pictures[slug] = h
}

// hitsOf is how many requests the site saw for path.
func (s *pictureSite) hitsOf(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.hits[path]
}

func (s *pictureSite) agent(path string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	agent, ok := s.seen[path]

	return agent, ok
}

func servePicture(data []byte, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(data)
	}
}

type pictureRecord struct {
	Status, Key, Reason, Widths string
	Bytes                       int
}

func pictureRecords(t *testing.T, ctx context.Context) map[string]pictureRecord {
	t.Helper()
	rows, err := db.From(ctx).QueryContext(ctx, `
		select i.url, im.status, coalesce(im.key, ''), coalesce(im.reason, ''), array_to_string(im.widths, ','), im.bytes
		from item_images im join items i on i.id = im.item_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	records := map[string]pictureRecord{}
	for rows.Next() {
		var url string
		var r pictureRecord
		if err := rows.Scan(&url, &r.Status, &r.Key, &r.Reason, &r.Widths, &r.Bytes); err != nil {
			t.Fatal(err)
		}
		records[url[strings.LastIndex(url, "/")+1:]] = r
	}

	return records
}

func ingestPictures(t *testing.T, client *laraveltest.Client) {
	t.Helper()
	client.Command("fetcher:run --once").AssertSuccessful()
	client.Command("queue:work --queue=default,images --stop-when-empty").AssertSuccessful()
}

func TestStoriesGetTheirPictureFromOurOwnHost(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	ctx := client.Context()
	site := newPictureSite(t, "User-agent: *\nAllow: /\n", "buses")
	original := jpegPicture(t, 1200, 675)
	site.serve("buses", servePicture(original, "image/jpeg"))
	addSource(t, client, site.URL+"/feed.xml")

	ingestPictures(t, client)

	rec := pictureRecords(t, ctx)["buses"]
	if rec.Status != "ready" || len(rec.Key) != 32 || rec.Widths != "480,960" || rec.Bytes == 0 {
		t.Fatalf("picture record %+v", rec)
	}
	if agent, ok := site.agent("/pictures/buses"); !ok || !strings.HasPrefix(agent, "NewsGeisterBot/") {
		t.Errorf("the picture was fetched as %q (%v)", agent, ok)
	}
	for _, w := range []int{480, 960} {
		client.Disk("local").AssertExists(images.Path(rec.Key, w))
	}

	res := client.Get(images.URL(rec.Key, 480)).AssertOK().
		AssertHeader("Content-Type", "image/webp").
		AssertHeader("Cache-Control", "public, max-age=31536000, immutable").
		AssertHeader("X-Content-Type-Options", "nosniff").
		AssertHeader("Cross-Origin-Resource-Policy", "same-origin")
	body := res.Body
	if images.Sniff([]byte(body)) != "image/webp" || bytes.Contains([]byte(body), original[:64]) {
		t.Error("/img didn't serve our WebP")
	}
	if res.Header.Get("Set-Cookie") != "" {
		t.Error("/img set a cookie")
	}

	var id int64
	if err := db.From(ctx).QueryRowContext(ctx, `select id from items`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	client.Command("queue:work --queue=enrich --stop-when-empty").AssertSuccessful()
	stories, err := services.From(ctx).Store.StreamStories(ctx, 0, []int64{id}, "en")
	if err != nil || len(stories) != 1 {
		t.Fatal(stories, err)
	}
	want := fmt.Sprintf("/img/%[1]s-480.webp 480w, /img/%[1]s-960.webp 960w", rec.Key)
	if stories[0].Image != images.URL(rec.Key, 960) || stories[0].ImageSrcset != want {
		t.Errorf("tile picture %q, srcset %q", stories[0].Image, stories[0].ImageSrcset)
	}
}

func TestPicturesThatCantBeUsedLeaveTheGeneratedCover(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"), laraveltest.Env(map[string]string{"IMAGES_MAX_BYTES": "200000"}))
	ctx := client.Context()
	site := newPictureSite(t, "User-agent: *\nDisallow: /pictures/private\n",
		"forbidden", "page", "huge", "private", "icon", "gone")
	site.serve("forbidden", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusForbidden) })
	site.serve("page", servePicture([]byte("<!doctype html><html><body>Please sign in</body></html>"), "image/jpeg"))
	site.serve("huge", servePicture(bytes.Repeat([]byte{0xFF}, 300_000), "image/jpeg"))
	site.serve("private", servePicture(jpegPicture(t, 800, 600), "image/jpeg"))
	site.serve("icon", servePicture(jpegPicture(t, 64, 64), "image/jpeg"))
	addSource(t, client, site.URL+"/feed.xml")

	ingestPictures(t, client)

	got := pictureRecords(t, ctx)
	for slug, reason := range map[string]string{
		"forbidden": "http_403", "page": "type", "huge": "size", "private": "robots", "icon": "small", "gone": "http_404",
	} {
		if r := got[slug]; r.Status != "failed" || r.Reason != reason || r.Key != "" {
			t.Errorf("%s: %+v, want failed with %s", slug, r, reason)
		}
	}
	if _, ok := site.agent("/pictures/private"); ok {
		t.Error("robots.txt forbade the picture, but it was fetched")
	}
	client.AssertDatabaseCount("failed_jobs", 0)
	if n := count(t, ctx, `select count(*) from items where state = 'failed'`); n != 0 {
		t.Errorf("%d items failed over their picture", n)
	}
}

// A server error is tried again (the job returns it); after the last try
// the picture is recorded as failed, and the item is untouched.
func TestAServerErrorIsTriedAgainThenGivenUp(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	ctx := client.Context()
	site := newPictureSite(t, "User-agent: *\nAllow: /\n", "flaky")
	site.serve("flaky", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "busy", http.StatusServiceUnavailable) })
	addSource(t, client, site.URL+"/feed.xml")
	client.Command("fetcher:run --once").AssertSuccessful()
	client.Command("queue:work --queue=default --stop-when-empty").AssertSuccessful()
	var id int64
	if err := db.From(ctx).QueryRowContext(ctx, `select id from items`).Scan(&id); err != nil {
		t.Fatal(err)
	}

	result := client.Attempt(jobs.FetchItemImage{ItemID: id}).AssertFailed()
	client.AssertDatabaseCount("item_images", 0)
	if err := (jobs.FetchItemImage{ItemID: id}).Failed(ctx, result.Err); err != nil {
		t.Fatal(err)
	}
	if r := pictureRecords(t, ctx)["flaky"]; r.Status != "failed" || r.Reason != "http_503" {
		t.Errorf("record %+v", r)
	}

	// It works later: the backfill with --failed tries again.
	site.serve("flaky", servePicture(jpegPicture(t, 900, 500), "image/jpeg"))
	client.Command("images:backfill").AssertSuccessful().AssertErrorOutputContains("Queued 0 items")
	client.Command("images:backfill --failed").AssertSuccessful().AssertErrorOutputContains("Queued 1 items")
	client.Command("queue:work --queue=images --stop-when-empty").AssertSuccessful()
	if r := pictureRecords(t, ctx)["flaky"]; r.Status != "ready" || r.Widths != "480,900" {
		t.Errorf("after the backfill: %+v", r)
	}
}

func TestReservedArticlesGetNoPicture(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	ctx := client.Context()
	site := newPictureSite(t, "User-agent: *\nAllow: /\n", "reserved")
	site.serve("reserved", servePicture(jpegPicture(t, 900, 500), "image/jpeg"))
	addSource(t, client, site.URL+"/feed.xml")
	client.Command("fetcher:run --once").AssertSuccessful()
	exec(t, ctx, `update items set tdm_reserved = true`)
	client.Command("queue:work --queue=default,images --stop-when-empty").AssertSuccessful()

	if r := pictureRecords(t, ctx)["reserved"]; r.Status != "skipped" || r.Reason != "tdm" {
		t.Errorf("record %+v", r)
	}
	if _, ok := site.agent("/pictures/reserved"); ok {
		t.Error("the reserved article's picture was fetched")
	}
}

func TestAnAdminTurnsASourcesPicturesOff(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	ctx := client.Context()
	site := newPictureSite(t, "User-agent: *\nAllow: /\n", "buses", "later")
	site.serve("buses", servePicture(jpegPicture(t, 1200, 675), "image/jpeg"))
	site.serve("later", servePicture(jpegPicture(t, 1000, 600), "image/jpeg"))
	sourceID := addSource(t, client, site.URL+"/feed.xml")
	client.Command("fetcher:run --once").AssertSuccessful()
	var first, later int64
	if err := db.From(ctx).QueryRowContext(ctx, `select min(id), max(id) from items`).Scan(&first, &later); err != nil {
		t.Fatal(err)
	}
	client.Command("queue:work --queue=default --stop-when-empty").AssertSuccessful()
	client.Attempt(jobs.FetchItemImage{ItemID: first}).AssertSucceeded()
	key := pictureRecords(t, ctx)["buses"].Key
	exec(t, ctx, `delete from jobs`)
	page := fmt.Sprintf("/admin/sources/%d", sourceID)
	admin := asAdmin(client).From(page)
	admin.Get(page).AssertProp("source.showImages", true).AssertProp("source.imagesReady", 1.0)

	admin.PatchJSON(page, map[string]any{"show_images": false}).AssertRedirect(page).
		AssertFlash("toast", "Pictures off: this source's stories show the generated cover.")
	admin.Get(page).AssertProp("source.showImages", false)
	stories, err := services.From(ctx).Store.StreamStories(ctx, 0, []int64{first}, "en")
	if err != nil || len(stories) != 1 || stories[0].Image != "" || stories[0].ImageSrcset != "" {
		t.Errorf("a source with pictures off shows %+v (%v)", stories, err)
	}
	client.Attempt(jobs.FetchItemImage{ItemID: later}).AssertSucceeded()
	if r := pictureRecords(t, ctx)["later"]; r.Status != "skipped" || r.Reason != "off" {
		t.Errorf("a new story of the source: %+v", r)
	}
	if _, ok := site.agent("/pictures/later"); ok {
		t.Error("a picture of a source with pictures off was fetched")
	}

	// The purge deletes the stored files and the records.
	client.Command("privacy:prune").AssertSuccessful()
	client.AssertDatabaseCount("item_images", 0)
	client.Disk("local").AssertMissing(images.Path(key, 480))

	reader := asReader(client)
	reader.PatchJSON(page, map[string]any{"show_images": true}).AssertNotFound()
	admin.PatchJSON("/admin/sources/999999", map[string]any{"show_images": true}).AssertNotFound()
}

func asReader(client *laraveltest.Client) *laraveltest.Client {
	reader := client.Create(factories.User)

	return client.ActingAs(&reader)
}

// The purge deletes pictures past their retention and those of items that
// are gone; a picture two items share stays while one of them keeps it.
func TestThePurgeDeletesOldAndOrphanedPictures(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	sourceID := source(t, client, "a")
	disk := storage.Use(services.From(ctx).Pictures.Disk)
	put := func(key string) {
		for _, w := range []int{480, 960} {
			if err := disk.Put(ctx, images.Path(key, w), []byte("RIFF....WEBP")); err != nil {
				t.Fatal(err)
			}
		}
	}
	old, shared, kept := strings.Repeat("a1", 16), strings.Repeat("b2", 16), strings.Repeat("c3", 16)
	for _, key := range []string{old, shared, kept} {
		put(key)
	}
	record := func(itemID int64, key string, age time.Duration) {
		exec(t, ctx, `insert into item_images (item_id, source_url, status, key, widths, bytes, created_at, updated_at)
			values ($1, 'https://pictures.example/x.jpg', 'ready', $2, '{480,960}', 24, now() - $3 * interval '1 second', now())`,
			itemID, key, age.Seconds())
	}
	item := func() int64 {
		return storyItem(t, ctx, sourceID, "Ferry line", harbourStory, domain.StateReady, time.Now().UTC())
	}
	record(item(), old, domain.RetainItemImages+time.Hour)
	record(item(), shared, domain.RetainItemImages+time.Hour)
	record(item(), shared, time.Hour)
	record(item(), kept, time.Hour)
	record(987654321, kept, time.Hour) // an item that is gone

	client.Command("privacy:prune").AssertSuccessful()

	client.AssertDatabaseCount("item_images", 2)
	client.Disk("local").AssertMissing(images.Path(old, 480))
	client.Disk("local").AssertMissing(images.Path(old, 960))
	client.Disk("local").AssertExists(images.Path(shared, 960))
	client.Disk("local").AssertExists(images.Path(kept, 480))
}

func TestOnlyOurPictureNamesAreServed(t *testing.T) {
	client := tests.New(t)
	key := strings.Repeat("d4", 16)
	client.Get("/img/" + key + "-480.webp").AssertNotFound()
	client.Get("/img/..%2F..%2F.env").AssertNotFound()
	client.Get("/img/" + key + "-480.png").AssertNotFound()
	if err := storage.Use("local").Put(client.Context(), images.Path(key, 480), []byte("<script>alert(1)</script>")); err != nil {
		t.Fatal(err)
	}
	// Whatever the bytes, the type is ours and the browser may not sniff.
	client.Get("/img/"+key+"-480.webp").AssertOK().AssertHeader("Content-Type", "image/webp").
		AssertHeader("X-Content-Type-Options", "nosniff")
}
