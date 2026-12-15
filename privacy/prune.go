package privacy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"path"
	"slices"
	"strconv"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/storage"

	"app/digest"
	"app/internal/domain"
	"app/jobs"
	"app/services"
	"app/social"
)

// Step is one part of the daily purge: it deletes what is past its
// retention and returns how many rows (or files) went.
type Step struct {
	Name string
	Run  func(ctx context.Context, now time.Time) (int64, error)
}

// Steps are the daily purge, each with its period from domain (the
// privacy policy quotes the same constants). Opt-outs from invite emails
// are kept for good (only the address's keyed hash), so that address is
// never emailed again; they have no step.
func Steps() []Step {
	st := func(ctx context.Context) *services.Services { return services.From(ctx) }
	job := func(handle func(context.Context) error) func(context.Context, time.Time) (int64, error) {
		return func(ctx context.Context, _ time.Time) (int64, error) { return 0, handle(ctx) }
	}

	return []Step{
		// Unused invites (domain.RetainInvites, their lifetime), uses of
		// the daily limits, and the address HMACs of accounts without one.
		{"invites and limits", job(social.PruneInvites{}.Handle)},
		// Agent conversations (RetainAgentConversations) and who flagged
		// a score (RetainEvalFlagReaders).
		{"agent conversations", job(jobs.PruneConversations{}.Handle)},
		// Digest records (RetainDigestSends) and link hits.
		{"digest records", job(digest.Prune{}.Handle)},
		// Raw HTML of fetched pages (RAW_HTML_RETENTION_DAYS).
		{"raw HTML", func(ctx context.Context, _ time.Time) (int64, error) {
			n, err := st(ctx).RawHTML.Prune(ctx)
			return int64(n), err
		}},
		// Articles' pictures (RetainItemImages), and those of items that
		// are gone or of sources whose pictures were turned off.
		{"pictures", func(ctx context.Context, now time.Time) (int64, error) {
			return st(ctx).Pictures.Prune(ctx, st(ctx).Store, now)
		}},
		{"data exports", pruneExports},
		// Export folders of deleted accounts.
		{"export folders", pruneExportFolders},
		{"sessions", func(ctx context.Context, now time.Time) (int64, error) {
			return st(ctx).Store.PruneSessions(ctx, now.Add(-config.From(ctx).Session.Lifetime))
		}},
		// Password reset tokens (RetainPasswordResets) and everything else
		// that expired in the database cache.
		{"expired cache entries", func(ctx context.Context, now time.Time) (int64, error) {
			if config.From(ctx).Cache.Store != "database" {
				return 0, nil
			}
			return st(ctx).Store.PruneCache(ctx, now)
		}},
		// Expander runs (RetainExpansionRuns) and the assistant's finished
		// drafts as old; the versions they made stay.
		{"expander runs", func(ctx context.Context, now time.Time) (int64, error) {
			return st(ctx).Store.PruneExpansionRuns(ctx, now.Add(-domain.RetainExpansionRuns))
		}},
		{"schedule runs", func(ctx context.Context, now time.Time) (int64, error) {
			return st(ctx).Store.PruneScheduleRuns(ctx, now.Add(-domain.RetainScheduleRuns))
		}},
		{"failed jobs", func(ctx context.Context, now time.Time) (int64, error) {
			return st(ctx).Store.PruneFailedJobs(ctx, now.Add(-domain.RetainFailedJobs))
		}},
		{"handle reservations", func(ctx context.Context, now time.Time) (int64, error) {
			return st(ctx).Store.PruneHandleReservations(ctx, now)
		}},
		// Receipts of deleted accounts after RetainReceiptYears.
		{"deleted accounts' receipts", func(ctx context.Context, now time.Time) (int64, error) {
			return st(ctx).Store.PruneTombstones(ctx, now)
		}},
		// A deleted account's Mollie customer without receipts.
		{"closed billing customers", func(ctx context.Context, now time.Time) (int64, error) {
			return st(ctx).Store.PruneClosedBillingCustomers(ctx, now.Add(-domain.RetainClosedBillingCustomers))
		}},
		{"reports", func(ctx context.Context, now time.Time) (int64, error) {
			return st(ctx).Store.PruneReports(ctx, now.Add(-domain.RetainReports))
		}},
		// The ids of the mail provider's webhook calls.
		{"mail webhook calls", func(ctx context.Context, now time.Time) (int64, error) {
			return st(ctx).Store.PruneMailDeliveries(ctx, now.Add(-domain.RetainMailWebhooks))
		}},
	}
}

// Prune runs every step; one that fails doesn't stop the others.
func Prune(ctx context.Context) error {
	now := date.Now(ctx)
	var errs []error
	for _, s := range Steps() {
		n, err := s.Run(ctx, now)
		if err != nil {
			slog.ErrorContext(ctx, "A step of the daily purge failed.", "step", s.Name, "error", err)
			errs = append(errs, fmt.Errorf("%s: %w", s.Name, err))
			continue
		}
		if n > 0 {
			slog.InfoContext(ctx, "Purged.", "step", s.Name, "deleted", n)
		}
	}

	return errors.Join(errs...)
}

// pruneExports deletes the files and rows of exports past their link's
// lifetime, and of exports that failed or never finished.
func pruneExports(ctx context.Context, now time.Time) (int64, error) {
	svc := services.From(ctx)
	disk := storage.Use(svc.Exports.Disk)
	var n int64
	for {
		expired, err := svc.Store.ExpiredExports(ctx, now, now.Add(-domain.RetainExports), 100)
		if err != nil || len(expired) == 0 {
			return n, err
		}
		for _, e := range expired {
			if e.Path != "" {
				if err := disk.Delete(ctx, e.Path); err != nil {
					return n, err
				}
			}
			if err := svc.Store.DeleteExport(ctx, e.ID); err != nil {
				return n, err
			}
			n++
		}
	}
}

// pruneExportFolders deletes the export folders of people who no longer
// exist: what an export job wrote while the account was deleted, should
// the job and the deletion both have failed to delete it.
func pruneExportFolders(ctx context.Context, _ time.Time) (int64, error) {
	svc := services.From(ctx)
	disk := storage.Use(svc.Exports.Disk)
	folders := map[int64]string{}
	for dir, err := range disk.Directories(ctx, exportsRoot) {
		if err != nil {
			return 0, err
		}
		id, err := strconv.ParseInt(path.Base(dir), 10, 64)
		if err != nil {
			continue
		}
		folders[id] = dir
	}
	ids := slices.Collect(maps.Keys(folders))
	var n int64
	for chunk := range slices.Chunk(ids, 500) {
		exist, err := svc.Store.UsersExist(ctx, chunk)
		if err != nil {
			return n, err
		}
		for _, id := range chunk {
			if exist[id] {
				continue
			}
			if err := disk.DeleteDirectory(ctx, folders[id]); err != nil {
				return n, err
			}
			n++
		}
	}

	return n, nil
}

// PruneCommand is privacy:prune, which the scheduler runs daily.
type PruneCommand struct{}

func (*PruneCommand) Name() string { return "privacy:prune" }
func (*PruneCommand) Description() string {
	return "Delete what is kept only for a while: invites, exports, sessions, old records (docs/how-to/accounts.md)"
}

func (*PruneCommand) Run(ctx context.Context, c *console.Console) error {
	if err := Prune(ctx); err != nil {
		return err
	}
	c.Successf("Purged.")

	return nil
}
