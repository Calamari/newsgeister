package commands

import (
	"context"
	"flag"
	"log/slog"

	"go.laravel.com/console"
)

// RunFetcher is the entry point of cmd/fetcher. The due-source loop
// (architecture §5) arrives in phase 1; until then it waits for a stop signal.
type RunFetcher struct {
	once bool
}

func (*RunFetcher) Name() string        { return "fetcher:run" }
func (*RunFetcher) Description() string { return "Run the feed fetcher until stopped" }

func (f *RunFetcher) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&f.once, "once", false, "Exit right after starting")
}

func (f *RunFetcher) Run(ctx context.Context, c *console.Console) error {
	slog.InfoContext(ctx, "Fetcher started. Fetching sources is not implemented yet (phase 1).")
	if f.once {
		return nil
	}

	<-ctx.Done()
	slog.InfoContext(ctx, "Fetcher stopped.")

	return nil
}
