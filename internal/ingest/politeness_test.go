package ingest

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPolitenessWaitsBetweenRequestsToOneHost(t *testing.T) {
	polite := NewPoliteness(50 * time.Millisecond)
	ctx := context.Background()

	done, err := polite.Acquire(ctx, "a.example", 0)
	if err != nil {
		t.Fatal(err)
	}
	done()

	other, err := polite.Acquire(ctx, "b.example", 0)
	if err != nil {
		t.Fatal(err)
	}
	other()

	start := time.Now()
	done, err = polite.Acquire(ctx, "a.example", 0)
	if err != nil {
		t.Fatal(err)
	}
	done()

	if waited := time.Since(start); waited < 40*time.Millisecond {
		t.Errorf("the second request to a host started after %s, want the 50ms delay", waited)
	}
}

func TestPolitenessReportsABusyHost(t *testing.T) {
	polite := NewPoliteness(0)
	ctx := context.Background()

	done, err := polite.Acquire(ctx, "a.example", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	_, err = polite.Acquire(ctx, "a.example", 20*time.Millisecond)
	var busy *BusyError
	if !errors.As(err, &busy) || busy.RetryAfter <= 0 {
		t.Errorf("err = %v, want a BusyError with a retry time", err)
	}
}

func TestPolitenessDoesNotQueueBehindAnotherWaiter(t *testing.T) {
	polite := NewPoliteness(0)
	ctx := context.Background()

	done, err := polite.Acquire(ctx, "a.example", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	waiting := make(chan struct{})
	go func() {
		defer close(waiting)
		if next, err := polite.Acquire(ctx, "a.example", time.Second); err == nil {
			next()
		}
	}()
	time.Sleep(20 * time.Millisecond)

	start := time.Now()
	_, err = polite.Acquire(ctx, "a.example", time.Second)
	var busy *BusyError
	if !errors.As(err, &busy) || time.Since(start) > 100*time.Millisecond {
		t.Errorf("err = %v after %s, want an immediate BusyError", err, time.Since(start))
	}

	done()
	<-waiting
}
