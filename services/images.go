package services

import (
	"context"
	"errors"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/storage"

	"app/internal/domain"
	"app/internal/images"
	"app/internal/ingest"
	"app/internal/store"
)

// Pictures are kept on a storage disk (IMAGES_DISK, by default the raw
// HTML's: MinIO locally, S3 in production) under images/, for
// domain.RetainItemImages.
type Pictures struct {
	Disk      string
	Retention time.Duration
}

// Put writes a picture's variant.
func (p Pictures) Put(ctx context.Context, path string, data []byte) error {
	return storage.Use(p.Disk).Put(ctx, path, data)
}

// Prune deletes the picture records past their retention, of items that
// are gone or of sources whose pictures are off, and the files no record
// names anymore. It returns how many records went.
func (p Pictures) Prune(ctx context.Context, st *store.Store, now time.Time) (int64, error) {
	disk := storage.Use(p.Disk)
	var total int64
	for {
		n, pruned, err := st.PruneImages(ctx, now.Add(-p.Retention), 500)
		if err != nil {
			return total, err
		}
		total += n
		for _, picture := range pruned {
			for _, width := range picture.Widths {
				if err := disk.Delete(ctx, images.Path(picture.Key, width)); err != nil {
					return total, err
				}
			}
		}
		if n < 500 {
			return total, nil
		}
	}
}

func newPictures(env *config.Env, disks map[string]config.Disk) Pictures {
	disk := env.Value("IMAGES_DISK", rawHTMLDisk(env, disks), func(name string) (string, error) {
		if _, ok := disks[name]; !ok {
			return "", errors.New("names no storage disk")
		}
		return name, nil
	})

	return Pictures{Disk: disk, Retention: domain.RetainItemImages}
}

// newImageFetcher fetches pictures with the article fetcher's client: the
// same user agent, robots.txt, host turns and address checks.
func newImageFetcher(env *config.Env, client *ingest.Client, st *store.Store, pictures Pictures, cfg ingest.Config) *images.Fetcher {
	return images.NewFetcher(client, st, pictures, images.DefaultLimits(),
		int64(env.Int("IMAGES_MAX_BYTES", 10<<20)), cfg.ArticleMaxWait)
}
