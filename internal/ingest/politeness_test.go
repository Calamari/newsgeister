package ingest

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestPolitenessWaitsBetweenRequestsToOneHost(t *testing.T) {
	polite := NewPoliteness(50*time.Millisecond, time.Minute, nil)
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
	polite := NewPoliteness(0, time.Minute, nil)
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
	polite := NewPoliteness(0, time.Minute, nil)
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
	waitUntil(t, func() bool { return polite.waiters("a.example") == 1 })

	start := time.Now()
	_, err = polite.Acquire(ctx, "a.example", time.Second)
	var busy *BusyError
	if !errors.As(err, &busy) || time.Since(start) > 100*time.Millisecond {
		t.Errorf("err = %v after %s, want an immediate BusyError", err, time.Since(start))
	}

	done()
	<-waiting
}

func TestPolitenessIsSharedBetweenProcesses(t *testing.T) {
	turns := &memoryTurns{hosts: map[string]memoryTurn{}}
	worker := NewPoliteness(50*time.Millisecond, time.Minute, turns)
	fetcher := NewPoliteness(50*time.Millisecond, time.Minute, turns)
	ctx := context.Background()

	done, err := worker.Acquire(ctx, "a.example", 0)
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	_, err = fetcher.Acquire(ctx, "a.example", time.Second)
	var busy *BusyError
	if !errors.As(err, &busy) || time.Since(start) > 100*time.Millisecond {
		t.Fatalf("err = %v after %s while another process has the host, want an immediate BusyError", err, time.Since(start))
	}

	done()
	start = time.Now()
	next, err := fetcher.Acquire(ctx, "a.example", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	next()

	if waited := time.Since(start); waited < 40*time.Millisecond {
		t.Errorf("the other process started after %s, want the 50ms delay", waited)
	}
}

func TestASharedTurnThatIsNeverEndedRunsOut(t *testing.T) {
	turns := &memoryTurns{hosts: map[string]memoryTurn{}}
	crashed := NewPoliteness(0, 30*time.Millisecond, turns)
	survivor := NewPoliteness(0, 30*time.Millisecond, turns)
	ctx := context.Background()

	if _, err := crashed.Acquire(ctx, "a.example", 0); err != nil {
		t.Fatal(err)
	}

	done, err := survivor.Acquire(ctx, "a.example", 0)
	if err != nil {
		t.Fatalf("err = %v, want the turn once the hold ran out", err)
	}
	done()
}

func waitUntil(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met within 2s")
		}
		time.Sleep(time.Millisecond)
	}
}

func (p *Politeness) waiters(host string) int {
	slot := p.slot(host)
	p.mu.Lock()
	defer p.mu.Unlock()

	return slot.waiting
}

// memoryTurns is HostTurns in memory, as internal/store keeps them in
// Postgres.
type memoryTurns struct {
	mu    sync.Mutex
	hosts map[string]memoryTurn
	taken []string
}

type memoryTurn struct {
	token     string
	heldUntil time.Time
	freeAt    time.Time
}

func (m *memoryTurns) TakeTurn(_ context.Context, host, token string, hold time.Duration) (bool, time.Duration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now()
	turn := m.hosts[host]
	if now.Before(turn.heldUntil) {
		return false, 0, nil
	}
	if now.Before(turn.freeAt) {
		return false, turn.freeAt.Sub(now), nil
	}
	m.hosts[host] = memoryTurn{token: token, heldUntil: now.Add(hold)}
	m.taken = append(m.taken, host)

	return true, 0, nil
}

func (m *memoryTurns) EndTurn(_ context.Context, host, token string, delay time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.hosts[host].token == token {
		m.hosts[host] = memoryTurn{freeAt: time.Now().Add(delay)}
	}

	return nil
}
