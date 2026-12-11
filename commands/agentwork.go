package commands

import (
	"context"
	"flag"
	"fmt"
	"sync"
	"time"

	"go.laravel.com/console"
	"go.laravel.com/queue"

	"app/jobs"
)

// WorkAgent works the agent queue alone, looking for a job every 250 ms
// rather than every few seconds: a person waits for each reply. The main
// worker (queue:work) also lists the agent queue, as a backstop.
type WorkAgent struct {
	concurrency int
	sleep       time.Duration
}

func (*WorkAgent) Name() string { return "agent:work" }
func (*WorkAgent) Description() string {
	return "Work the agent queue with a short wait between checks"
}
func (*WorkAgent) LongRunning() bool { return true }

func (w *WorkAgent) Flags(flags *flag.FlagSet) {
	flags.IntVar(&w.concurrency, "concurrency", 4, "The `count` of replies to work on at the same time")
	flags.DurationVar(&w.sleep, "sleep", 250*time.Millisecond, "How long to wait before checking again when no job is available")
}

func (w *WorkAgent) Run(ctx context.Context, c *console.Console) error {
	if w.concurrency < 1 {
		return fmt.Errorf("--concurrency must be at least 1, not %d", w.concurrency)
	}
	q := queue.From(ctx)
	worker, err := q.Worker(q.DefaultConnection())
	if err != nil {
		return err
	}
	c.Infof("Processing the %s queue every %s. Press Ctrl+C to stop.", jobs.QueueAgent, w.sleep)

	// Jobs run to their end when the worker is told to stop.
	jobCtx := context.WithoutCancel(ctx)
	var running sync.WaitGroup
	for range w.concurrency {
		running.Go(func() {
			for ctx.Err() == nil {
				job, err := worker.Reserve(ctx, []string{jobs.QueueAgent})
				switch {
				case ctx.Err() != nil && job == nil:
					return
				case err != nil:
					c.Errorf("couldn't reserve a job, trying again in 1s: %v", err)
					wait(ctx, time.Second)
				case job == nil:
					wait(ctx, w.sleep)
				default:
					if _, err := worker.Process(jobCtx, job); err != nil {
						c.Errorf("a job couldn't be settled: %v", err)
					}
				}
			}
		})
	}
	running.Wait()

	return nil
}

func wait(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
