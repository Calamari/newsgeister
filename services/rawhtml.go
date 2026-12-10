package services

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/storage"
)

// RawHTML keeps fetched article HTML on a storage disk (MinIO locally, any S3
// in production) under raw/YYYY/MM/DD/<item_id>.html for Retention.
type RawHTML struct {
	Disk      string
	Retention time.Duration
}

func (r *RawHTML) Put(ctx context.Context, key string, body []byte) error {
	return storage.Use(r.Disk).Put(ctx, key, body)
}

func (r *RawHTML) Get(ctx context.Context, key string) ([]byte, error) {
	return storage.Use(r.Disk).Get(ctx, key)
}

// Prune deletes the day directories older than Retention and returns how
// many it deleted.
func (r *RawHTML) Prune(ctx context.Context) (int, error) {
	disk := storage.Use(r.Disk)
	cutoff := date.Now(ctx).UTC().Add(-r.Retention)

	var expired []string
	for dir, err := range disk.AllDirectories(ctx, "raw") {
		if err != nil {
			return 0, err
		}
		day, err := time.Parse("2006/01/02", strings.TrimPrefix(strings.Trim(dir, "/"), "raw/"))
		if err != nil {
			continue
		}
		if day.AddDate(0, 0, 1).Before(cutoff) {
			expired = append(expired, dir)
		}
	}

	for _, dir := range expired {
		if err := disk.DeleteDirectory(ctx, dir); err != nil {
			return 0, fmt.Errorf("delete %s: %w", dir, err)
		}
	}

	return len(expired), nil
}
