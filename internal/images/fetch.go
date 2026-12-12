package images

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strconv"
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

// Store keeps the pictures' records.
type Store interface {
	ImageCandidate(ctx context.Context, itemID int64) (Candidate, error)
	SaveImage(ctx context.Context, stored Stored) error
	FailImage(ctx context.Context, itemID int64, sourceURL, status, reason, message string) error
}

// Disk is where the variants go (the IMAGES_DISK storage disk).
type Disk interface {
	Put(ctx context.Context, path string, data []byte) error
}

// Fetcher fetches an item's picture and stores it ready to serve.
type Fetcher struct {
	Client *ingest.Client
	Store  Store
	Disk   Disk
	Limits Limits
	// MaxBytes is the most a picture's download may be.
	MaxBytes int64
	// MaxWait is how long to wait for a busy host before giving the job
	// back (ingest.BusyError), as for articles.
	MaxWait time.Duration
	// slots lets one picture at a time be decoded in a process: a picture
	// at the pixel limit takes about 128 MB while it is decoded.
	slots chan struct{}
}

// NewFetcher returns a fetcher that decodes one picture at a time.
func NewFetcher(client *ingest.Client, store Store, disk Disk, limits Limits, maxBytes int64, maxWait time.Duration) *Fetcher {
	return &Fetcher{Client: client, Store: store, Disk: disk, Limits: limits, MaxBytes: maxBytes, MaxWait: maxWait,
		slots: make(chan struct{}, 1)}
}

// accept asks for the formats we read. AVIF isn't among them: some CDNs
// (zdfheute's) answer a browser's Accept with AVIF, and would answer ours
// so too if we listed it.
const accept = "image/webp,image/png,image/jpeg,image/gif;q=0.9,*/*;q=0.1"

// Fetch fetches, processes and stores item id's picture. An item without
// a picture URL, of a source whose pictures are off, with a TDM
// reservation, or whose picture is stored already is left alone or
// skipped. A picture that can't be used is recorded as failed with its
// reason, and Fetch returns nil: the tile shows its generated cover.
// Errors that another try may fix (the network, a server error, a busy
// host) are returned for the queue to retry.
func (f *Fetcher) Fetch(ctx context.Context, id int64) error {
	c, err := f.Store.ImageCandidate(ctx, id)
	if errors.Is(err, ingest.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	switch {
	case c.ImageURL == "" || c.Status == StatusReady:
		return nil
	case !c.ShowImages:
		return f.Store.FailImage(ctx, id, c.ImageURL, StatusSkipped, "off", "the source's pictures are off")
	case c.TDMReserved:
		return f.Store.FailImage(ctx, id, c.ImageURL, StatusSkipped, "tdm", "the article reserves text and data mining")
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

	if err := f.acquire(ctx); err != nil {
		return err
	}
	start := time.Now()
	picture, err := Process(ctx, res.Body, f.Limits)
	took := time.Since(start)
	f.release()
	if err != nil {
		return f.Fail(ctx, id, c.ImageURL, err)
	}

	for _, v := range picture.Variants {
		if err := f.Disk.Put(ctx, Path(picture.Key, v.Width), v.Data); err != nil {
			return fmt.Errorf("store picture: %w", err)
		}
	}

	return f.Store.SaveImage(ctx, Stored{ItemID: id, SourceURL: c.ImageURL, Picture: picture, Took: took})
}

// Fail records that item id's picture can't be used, with the reason
// err gives.
func (f *Fetcher) Fail(ctx context.Context, id int64, sourceURL string, err error) error {
	return f.Store.FailImage(ctx, id, sourceURL, StatusFailed, Reason(err), err.Error())
}

func (f *Fetcher) acquire(ctx context.Context) error {
	if f.slots == nil {
		return nil
	}
	select {
	case f.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (f *Fetcher) release() {
	if f.slots != nil {
		<-f.slots
	}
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
// robots, http_403 (any status), type, size, small, pixels, decode,
// timeout, address (a private or otherwise refused address), url,
// redirects or network.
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

// name is a stored variant's name in /img/{name}: its key and width.
var name = regexp.MustCompile(`^([0-9a-f]{32})-([0-9]{2,4})\.webp$`)

// Path is where variant width of picture key lives on the disk.
func Path(key string, width int) string {
	return fmt.Sprintf("images/%s/%s-%d.webp", key[:2], key, width)
}

// URL is the address the browser loads variant width of picture key from.
func URL(key string, width int) string {
	return fmt.Sprintf("/img/%s-%d.webp", key, width)
}

// PathOf is the disk path of the variant a /img/{name} names, false when
// the name isn't one of ours.
func PathOf(n string) (string, bool) {
	m := name.FindStringSubmatch(n)
	if m == nil {
		return "", false
	}
	width, _ := strconv.Atoi(m[2])

	return Path(m[1], width), true
}
