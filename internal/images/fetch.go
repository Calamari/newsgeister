package images

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"code.dny.dev/ssrf"

	"app/internal/ingest"
)

// Statuses of an item's picture.
const (
	StatusReady   = "ready"
	StatusFailed  = "failed"
	StatusSkipped = "skipped"
)

// Candidate is what Fetch needs to know of an item.
type Candidate struct {
	ItemID   int64
	ImageURL string
	// ShowImages is the source's switch (sources.show_images).
	ShowImages  bool
	TDMReserved bool
	// Status is the item's picture's status so far, empty without one.
	Status string
}

// Stored is a picture as the store keeps it.
type Stored struct {
	ItemID    int64
	SourceURL string
	Picture   Picture
	// Took is the time decoding, scaling and encoding took (not the
	// download).
	Took time.Duration
}

// Failure is an earlier try at a picture URL that failed for a reason
// of the picture's own (Cached), which another try would meet again.
type Failure struct {
	Status, Reason, Message string
	// CheckedAt is when the picture itself was fetched and checked.
	CheckedAt time.Time
}

// Store keeps the pictures' records.
type Store interface {
	ImageCandidate(ctx context.Context, itemID int64) (Candidate, error)
	// LastFailure is the latest failure of sourceURL, of one of the
	// reasons given, checked since since; ok is false without one.
	LastFailure(ctx context.Context, sourceURL string, reasons []string, since time.Time) (Failure, bool, error)
	// LockImage holds picture key's lock until ctx's transaction ends.
	LockImage(ctx context.Context, key string) error
	SaveImage(ctx context.Context, stored Stored) error
	FailImage(ctx context.Context, itemID int64, sourceURL string, failure Failure) error
}

// Disk is where the variants go (the IMAGES_DISK storage disk).
type Disk interface {
	Put(ctx context.Context, path string, data []byte) error
}

// Fetcher fetches an item's picture and stores it ready to serve.
type Fetcher struct {
	Client    *ingest.Client
	Store     Store
	Disk      Disk
	Processor *Processor
	// Transaction runs fn in a database transaction: the picture's lock
	// is held while its files are written and its record saved.
	Transaction func(ctx context.Context, fn func(ctx context.Context) error) error
	// MaxBytes is the most a picture's download may be.
	MaxBytes int64
	// MaxWait is how long to wait for a busy host before giving the job
	// back (ingest.BusyError), as for articles.
	MaxWait time.Duration
	// FailureTTL is how long a picture URL that failed for a reason of
	// its own (Cached) isn't fetched again, for any item.
	FailureTTL time.Duration
	// Now is the clock for FailureTTL.
	Now func(ctx context.Context) time.Time
}

// FailureTTL is how long a picture URL's failure is kept by default: a
// week, so that a picture the site has since fixed gets another try.
const FailureTTL = 7 * 24 * time.Hour

// Cached are the reasons a failure is kept by its URL for FailureTTL:
// those of the picture itself, not of the network or the host.
var Cached = []string{"type", "size", "small", "pixels", "scans", "memory", "decode", "timeout", "picture_tdm"}

// accept asks for the formats we read. AVIF isn't among them: some CDNs
// (zdfheute's) answer a browser's Accept with AVIF, and would answer ours
// so too if we listed it.
const accept = "image/webp,image/png,image/jpeg,image/gif;q=0.9,*/*;q=0.1"

// Fetch fetches, processes and stores item id's picture. An item without
// a picture URL, of a source whose pictures are off, with a TDM
// reservation on the article or the picture, or whose picture is stored
// already is left alone or skipped. A picture that can't be used is
// recorded as failed with its reason, and Fetch returns nil: the tile
// shows its generated cover. A URL that failed for a reason of the
// picture's own within FailureTTL isn't fetched again. Errors that
// another try may fix (the network, a server error, a busy host, busy
// decoders) are returned for the queue to retry.
func (f *Fetcher) Fetch(ctx context.Context, id int64) error {
	c, err := f.Store.ImageCandidate(ctx, id)
	if errors.Is(err, ingest.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	now := f.Now(ctx)
	skip := func(reason, message string) error {
		return f.Store.FailImage(ctx, id, c.ImageURL, Failure{Status: StatusSkipped, Reason: reason, Message: message, CheckedAt: now})
	}
	switch {
	case c.ImageURL == "" || c.Status == StatusReady:
		return nil
	case !c.ShowImages:
		return skip("off", "the source's pictures are off")
	case c.TDMReserved:
		return skip("tdm", "the article reserves text and data mining")
	}
	if failure, ok, err := f.Store.LastFailure(ctx, c.ImageURL, Cached, now.Add(-f.FailureTTL)); err != nil {
		return err
	} else if ok {
		return f.Store.FailImage(ctx, id, c.ImageURL, failure)
	}

	// The picture's own reservation: its origin's tdmrep.json, then its
	// response's headers (TDMRep), as for articles.
	tdm, err := f.Client.TDMFile(ctx, c.ImageURL, f.MaxWait)
	if err != nil && !ingest.IsPermanent(err) {
		return err
	}
	if tdm.Reserved {
		return skip("picture_tdm", "the picture's site reserves text and data mining")
	}
	header := http.Header{}
	header.Set("Accept", accept)
	res, err := f.Client.GetUpTo(ctx, c.ImageURL, header, f.MaxWait, f.MaxBytes)
	if err != nil {
		if Retryable(err) {
			return err
		}
		return f.Fail(ctx, id, c.ImageURL, err)
	}
	if origin(res.URL) != origin(mustParse(c.ImageURL)) {
		// Redirected to another site: its file applies.
		if tdm, err = f.Client.TDMFile(ctx, res.URL.String(), f.MaxWait); err != nil && !ingest.IsPermanent(err) {
			return err
		}
	}
	if tdm = tdm.Override(ingest.TDMFromHeader(res.Header)); tdm.Reserved {
		return skip("picture_tdm", "the picture reserves text and data mining")
	}

	start := time.Now()
	picture, err := f.Processor.Process(ctx, res.Body)
	took := time.Since(start)
	switch {
	case errors.Is(err, ErrBusy), err != nil && ctx.Err() != nil:
		return err
	case err != nil:
		return f.Fail(ctx, id, c.ImageURL, err)
	}

	// Under the picture's lock, so that the purge can't delete the files
	// between their writing and the record that names them.
	return f.Transaction(ctx, func(ctx context.Context) error {
		if err := f.Store.LockImage(ctx, picture.Key); err != nil {
			return err
		}
		for _, v := range picture.Variants {
			if err := f.Disk.Put(ctx, Path(picture.Key, v.Slot), v.Data); err != nil {
				return fmt.Errorf("store picture: %w", err)
			}
		}

		return f.Store.SaveImage(ctx, Stored{ItemID: id, SourceURL: c.ImageURL, Picture: picture, Took: took})
	})
}

// Fail records that item id's picture can't be used, with the reason
// err gives.
func (f *Fetcher) Fail(ctx context.Context, id int64, sourceURL string, err error) error {
	return f.Store.FailImage(ctx, id, sourceURL,
		Failure{Status: StatusFailed, Reason: Reason(err), Message: err.Error(), CheckedAt: f.Now(ctx)})
}

func origin(u *url.URL) string {
	if u == nil {
		return ""
	}

	return u.Scheme + "://" + u.Host
}

func mustParse(raw string) *url.URL {
	u, _ := url.Parse(raw)

	return u
}

// Retryable reports whether another try may fetch the picture: a busy
// host, a network error or timeout, a server error, 408, 425 or 429.
func Retryable(err error) bool {
	var busy *ingest.BusyError
	if errors.As(err, &busy) {
		return true
	}

	return !ingest.IsPermanent(err)
}

// Reason is a short word for why a picture failed, for counting:
// robots, http_403 (any status), type, size, small, pixels, scans,
// memory, decode, timeout, busy, address (a private or otherwise refused
// address), url, redirects or network.
func Reason(err error) string {
	var status *ingest.HTTPError
	var netErr net.Error
	switch {
	case errors.Is(err, ingest.ErrRobotsDisallowed):
		return "robots"
	case errors.As(err, &status):
		return "http_" + strconv.Itoa(status.StatusCode)
	case errors.Is(err, ingest.ErrBodyTooLarge):
		return "size"
	case errors.Is(err, ErrType):
		return "type"
	case errors.Is(err, ErrTooSmall):
		return "small"
	case errors.Is(err, ErrPixels):
		return "pixels"
	case errors.Is(err, ErrScans):
		return "scans"
	case errors.Is(err, ErrMemory):
		return "memory"
	case errors.Is(err, ErrBusy):
		return "busy"
	case errors.Is(err, ErrDecode):
		return "decode"
	case errors.Is(err, ErrTimeout), errors.Is(err, context.DeadlineExceeded),
		errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	case errors.Is(err, ssrf.ErrProhibitedIP), errors.Is(err, ssrf.ErrProhibitedNetwork), errors.Is(err, ssrf.ErrProhibitedPort):
		return "address"
	case errors.Is(err, ingest.ErrUnsupportedURL):
		return "url"
	case errors.Is(err, ingest.ErrTooManyRedirects):
		return "redirects"
	default:
		return "network"
	}
}

// name is a stored variant's name in /img/{name}: its key and slot.
var name = regexp.MustCompile(`^([0-9a-f]{32})-(480|960)\.webp$`)

// Path is where the variant in slot of picture key lives on the disk.
func Path(key string, slot int) string {
	return fmt.Sprintf("images/%s/%s-%d.webp", key[:2], key, slot)
}

// URL is the address the browser loads the variant in slot of picture key
// from.
func URL(key string, slot int) string {
	return fmt.Sprintf("/img/%s-%d.webp", key, slot)
}

// PathOf is the disk path of the variant a /img/{name} names, false when
// the name isn't one of ours.
func PathOf(n string) (string, bool) {
	m := name.FindStringSubmatch(n)
	if m == nil {
		return "", false
	}
	slot, _ := strconv.Atoi(m[2])

	return Path(m[1], slot), true
}

// KeyOf is the picture key of a path under images/ on the disk (Path),
// false for anything else.
func KeyOf(path string) (string, bool) {
	file := path[strings.LastIndex(path, "/")+1:]
	m := name.FindStringSubmatch(file)
	if m == nil || path != Path(m[1], atoi(m[2])) {
		return "", false
	}

	return m[1], true
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)

	return n
}
