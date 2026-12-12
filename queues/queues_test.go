package queues

import (
	"reflect"
	"testing"

	"go.laravel.com/queue"
)

// A job that sets a Backoff or MaxErrors means to run again, after an error
// or after its worker stopped during an attempt (Ctrl+C, a deploy). Without
// RetryFor or Tries above 1, the queue allows one attempt and both are dead.
func TestJobsThatMeanToRetryAllowASecondAttempt(t *testing.T) {
	for _, job := range Jobs {
		with, ok := job.(interface{ JobOptions() queue.Options })
		if !ok {
			continue
		}
		options := with.JobOptions()
		if len(options.Backoff) == 0 && options.MaxErrors < 2 {
			continue
		}
		if options.RetryFor == 0 && options.Tries < 2 {
			t.Errorf("%s sets Backoff or MaxErrors, but allows one attempt: set Tries or RetryFor", reflect.TypeOf(job).Name())
		}
	}
}
