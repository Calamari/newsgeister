package services

import (
	"context"
	"errors"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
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
	// Grace is how old a file with no record must be before the sweep
	// deletes it: a picture's files are written just before its record.
	Grace time.Duration
}

// Put writes a picture's variant.
func (p Pictures) Put(ctx context.Context, path string, data []byte) error {
	return storage.Use(p.Disk).Put(ctx, path, data)
}

// Prune deletes the picture records past their retention, of items that
// are gone or of sources whose pictures are off, each with its files
// when no other record names them: the files first, under the picture's
// lock (store.LockImage), so a failure leaves a record to try again and
// never a file nobody deletes, and a fetch storing the same picture
// meanwhile waits. Then it sweeps the files no record names that are
// older than Grace. It returns how many records and files went.
func (p Pictures) Prune(ctx context.Context, st *store.Store, now time.Time) (int64, error) {
	disk := storage.Use(p.Disk)
	var total int64
	for {
		expired, err := st.ExpiredImages(ctx, now.Add(-p.Retention), 500)
		if err != nil {
			return total, err
		}
		for _, e := range expired {
			err := db.Transaction(ctx, func(ctx context.Context) error {
				if e.Key != "" {
					if err := st.LockImage(ctx, e.Key); err != nil {
						return err
					}
					used, err := st.ImageUsedElsewhere(ctx, e.Key, e.ItemID)
					if err != nil {
						return err
					}
					if !used {
						if err := deletePicture(ctx, disk, e.Key); err != nil {
							return err
						}
					}
				}
				return st.DeleteImageRecord(ctx, e.ItemID)
			})
			if err != nil {
				return total, err
			}
			total++
		}
		if len(expired) < 500 {
			break
		}
	}
	swept, err := p.Sweep(ctx, st, now)

	return total + swept, err
}

// Sweep deletes the pictures under images/ that no record names and whose
// files are older than Grace (left by a crash between the files and the
// record, or by hand), checked again under the picture's lock. It
// returns how many files went.
func (p Pictures) Sweep(ctx context.Context, st *store.Store, now time.Time) (int64, error) {
	disk := storage.Use(p.Disk)
	var total int64
	batch := map[string][]string{}
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		keys := make([]string, 0, len(batch))
		for key := range batch {
			keys = append(keys, key)
		}
		used, err := st.ImageKeysInUse(ctx, keys)
		if err != nil {
			return err
		}
		for key, paths := range batch {
			if used[key] {
				continue
			}
			err := db.Transaction(ctx, func(ctx context.Context) error {
				if err := st.LockImage(ctx, key); err != nil {
					return err
				}
				if used, err := st.ImageKeysInUse(ctx, []string{key}); err != nil || used[key] {
					return err
				}
				for _, path := range paths {
					modified, err := disk.LastModified(ctx, path)
					if err != nil || now.Sub(modified) < p.Grace {
						continue
					}
					if err := disk.Delete(ctx, path); err != nil {
						return err
					}
					total++
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
		clear(batch)
		return nil
	}
	for path, err := range disk.AllFiles(ctx, "images") {
		if err != nil {
			return total, err
		}
		key, ok := images.KeyOf(path)
		if !ok {
			continue
		}
		batch[key] = append(batch[key], path)
		if len(batch) >= 500 {
			if err := flush(); err != nil {
				return total, err
			}
		}
	}

	return total, flush()
}

func deletePicture(ctx context.Context, disk *storage.Disk, key string) error {
	for _, slot := range images.Slots {
		if err := disk.Delete(ctx, images.Path(key, slot)); err != nil {
			return err
		}
	}

	return nil
}

func newPictures(env *config.Env, disks map[string]config.Disk) Pictures {
	disk := env.Value("IMAGES_DISK", rawHTMLDisk(env, disks), func(name string) (string, error) {
		if _, ok := disks[name]; !ok {
			return "", errors.New("names no storage disk")
		}
		return name, nil
	})

	return Pictures{Disk: disk, Retention: domain.RetainItemImages, Grace: time.Hour}
}

// newImageFetcher fetches pictures with the article fetcher's client: the
// same user agent, robots.txt, host turns and address checks. Its
// processor decodes IMAGES_DECODERS pictures at a time in this process
// (1: see docs/how-to/ingest.md, Pictures, for the memory).
func newImageFetcher(env *config.Env, client *ingest.Client, st *store.Store, pictures Pictures, cfg ingest.Config) *images.Fetcher {
	return &images.Fetcher{
		Client:      client,
		Store:       st,
		Disk:        pictures,
		Processor:   images.NewProcessor(images.DefaultLimits(), env.Int("IMAGES_DECODERS", 1)),
		Transaction: db.Transaction,
		MaxBytes:    int64(env.Int("IMAGES_MAX_BYTES", 10<<20)),
		MaxWait:     cfg.ArticleMaxWait,
		FailureTTL:  images.FailureTTL,
		Now:         date.Now,
	}
}
