package services

import (
	"errors"

	"context"
	"fmt"
	"go.laravel.com/config"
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

func (r *RawHTML) Delete(ctx context.Context, key string) error {
	return storage.Use(r.Disk).Delete(ctx, key)
}

// Prune deletes the day directories older than Retention and returns how
// many it deleted. It lists raw/ one level at a time (years, months of an
// old enough year, days of an old enough month), since a recursive listing
// of an S3 bucket reads every object.
func (r *RawHTML) Prune(ctx context.Context) (int, error) {
	disk := storage.Use(r.Disk)
	cutoff := date.Now(ctx).UTC().Add(-r.Retention)

	var expired []string
	years, err := directories(ctx, disk, "raw")
	if err != nil {
		return 0, err
	}
	for _, year := range years {
		if !startsBefore(year, "2006", cutoff) {
			continue
		}
		months, err := directories(ctx, disk, year)
		if err != nil {
			return 0, err
		}
		for _, month := range months {
			if !startsBefore(month, "2006/01", cutoff) {
				continue
			}
			days, err := directories(ctx, disk, month)
			if err != nil {
				return 0, err
			}
			for _, day := range days {
				if t, ok := dayOf(day, "2006/01/02"); ok && t.AddDate(0, 0, 1).Before(cutoff) {
					expired = append(expired, day)
				}
			}
		}
	}

	for _, dir := range expired {
		if err := disk.DeleteDirectory(ctx, dir); err != nil {
			return 0, fmt.Errorf("delete %s: %w", dir, err)
		}
	}

	return len(expired), nil
}

func directories(ctx context.Context, disk *storage.Disk, dir string) ([]string, error) {
	var dirs []string
	for path, err := range disk.Directories(ctx, dir) {
		if err != nil {
			return nil, err
		}
		dirs = append(dirs, strings.Trim(path, "/"))
	}

	return dirs, nil
}

// startsBefore reports whether the period a directory such as raw/2026/12
// stands for starts before t.
func startsBefore(dir, layout string, t time.Time) bool {
	start, ok := dayOf(dir, layout)

	return ok && start.Before(t)
}

func dayOf(dir, layout string) (time.Time, bool) {
	t, err := time.Parse(layout, strings.TrimPrefix(dir, "raw/"))

	return t, err == nil
}

// Exports keeps people's data exports (ZIP files) on a storage disk under
// exports/, for domain.RetainExports.
type Exports struct {
	Disk string
}

// exportsDisk reads EXPORTS_DISK, by default the raw HTML's disk (MinIO
// locally, S3 in production).
func exportsDisk(env *config.Env, disks map[string]config.Disk) string {
	return env.Value("EXPORTS_DISK", rawHTMLDisk(env, disks), func(name string) (string, error) {
		if _, ok := disks[name]; !ok {
			return "", errors.New("names no storage disk")
		}
		return name, nil
	})
}
