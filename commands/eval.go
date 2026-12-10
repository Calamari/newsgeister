package commands

import (
	"context"
	"log/slog"

	"go.laravel.com/console"
)

// RunEval is the entry point of cmd/eval. The eval runner (architecture §7.1)
// arrives in phase 2.
type RunEval struct{}

func (*RunEval) Name() string        { return "eval:run" }
func (*RunEval) Description() string { return "Run the scorer eval set" }

func (*RunEval) Run(ctx context.Context, c *console.Console) error {
	slog.InfoContext(ctx, "The eval runner is not implemented yet (phase 2). Nothing to do.")

	return nil
}
