package ingest

import (
	"context"
	"crypto/rand"
	"fmt"
	"sync"
	"time"
)

// Politeness allows one request per host at a time, with at least a fixed
// delay between the end of one request and the start of the next.
//
// It works in two stages. Inside a process, a channel per host queues the
// callers. Across processes (several workers and fetchers), the caller whose
// turn it is then claims the host in HostTurns, which internal/store keeps in
// Postgres. Our own code: x/time/rate limits a rate, not "one at a time plus
// a gap", and no package shares that between processes through Postgres.
type Politeness struct {
	delay time.Duration
	// hold is how long a shared turn lasts at most: a process that dies
	// during a request blocks the host this long.
	hold   time.Duration
	shared HostTurns

	mu    sync.Mutex
	hosts map[string]*hostSlot
}

// HostTurns shares the turns at each host between processes.
type HostTurns interface {
	// TakeTurn claims host for token until hold has passed, unless another
	// token holds it or its delay hasn't passed yet. Then it returns false
	// and, when the host is only waiting out its delay, how long that takes
	// (0 while another request is running).
	TakeTurn(ctx context.Context, host, token string, hold time.Duration) (taken bool, freeIn time.Duration, err error)
	// EndTurn frees host after delay if token still holds it.
	EndTurn(ctx context.Context, host, token string, delay time.Duration) error
}

type hostSlot struct {
	turn    chan struct{}
	freeAt  time.Time
	waiting int
}

// BusyError reports that a host's turn did not come within the caller's
// maximum wait. RetryAfter estimates when it will.
type BusyError struct {
	Host       string
	RetryAfter time.Duration
}

func (e *BusyError) Error() string {
	return fmt.Sprintf("%s is busy, retry in %s", e.Host, e.RetryAfter.Round(time.Second))
}

// sharedPoll is the longest pause between two attempts to take a shared turn.
const sharedPoll = time.Second

// NewPoliteness keeps turns per process only when shared is nil.
func NewPoliteness(delay, hold time.Duration, shared HostTurns) *Politeness {
	return &Politeness{delay: delay, hold: hold, shared: shared, hosts: map[string]*hostSlot{}}
}

// Acquire waits for host's turn and returns the function that ends it. With
// maxWait > 0 it gives up after that long with a *BusyError, or at once when
// another caller in this process is already waiting for the host.
func (p *Politeness) Acquire(ctx context.Context, host string, maxWait time.Duration) (func(), error) {
	slot := p.slot(host)

	waitCtx := ctx
	if maxWait > 0 {
		var cancel context.CancelFunc
		waitCtx, cancel = context.WithTimeout(ctx, maxWait)
		defer cancel()
	}

	p.mu.Lock()
	if maxWait > 0 && slot.waiting > 0 {
		// Someone is already waiting for this host: rather than queue behind
		// them, let the caller do other work.
		retry := time.Duration(slot.waiting+1) * max(p.delay, time.Second)
		p.mu.Unlock()
		return nil, &BusyError{Host: host, RetryAfter: retry}
	}
	slot.waiting++
	p.mu.Unlock()

	select {
	case slot.turn <- struct{}{}:
	case <-waitCtx.Done():
		return nil, p.busy(ctx, host, slot)
	}

	p.mu.Lock()
	slot.waiting--
	gap := time.Until(slot.freeAt)
	p.mu.Unlock()

	if err := wait(waitCtx, gap); err != nil {
		<-slot.turn
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, &BusyError{Host: host, RetryAfter: gap}
	}

	token, err := p.takeShared(ctx, waitCtx, host)
	if err != nil {
		<-slot.turn
		return nil, err
	}

	var once sync.Once

	return func() {
		once.Do(func() {
			p.endShared(ctx, host, token)
			p.mu.Lock()
			slot.freeAt = time.Now().Add(p.delay)
			p.mu.Unlock()
			<-slot.turn
		})
	}, nil
}

// takeShared claims host across processes, polling while another process
// has it. waitCtx ends when the caller's maximum wait is over; such a caller
// only waits out the delay after another process's request, not the request.
func (p *Politeness) takeShared(ctx, waitCtx context.Context, host string) (string, error) {
	if p.shared == nil {
		return "", nil
	}

	token := rand.Text()
	for {
		taken, freeIn, err := p.shared.TakeTurn(ctx, host, token, p.hold)
		if err != nil || taken {
			return token, err
		}

		pause := min(max(freeIn, 100*time.Millisecond), sharedPoll)
		deadline, limited := waitCtx.Deadline()
		// A caller with a maximum wait doesn't wait for a request of another
		// process to end, which takes unknown time; as in the in-process
		// queue, it is better off doing other work meanwhile.
		if limited && (freeIn == 0 || time.Now().Add(pause).After(deadline)) {
			return "", &BusyError{Host: host, RetryAfter: max(freeIn, p.delay, time.Second)}
		}
		if err := wait(ctx, pause); err != nil {
			return "", err
		}
	}
}

// endShared frees the shared turn even when ctx is cancelled, so that other
// processes needn't wait for the hold to run out.
func (p *Politeness) endShared(ctx context.Context, host, token string) {
	if p.shared == nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	// A failure leaves the host held until the hold ends, which is only
	// slower, so the error isn't worth failing the request for.
	_ = p.shared.EndTurn(ctx, host, token, p.delay)
}

// busy leaves the queue of waiters and estimates the wait from its length.
func (p *Politeness) busy(ctx context.Context, host string, slot *hostSlot) error {
	p.mu.Lock()
	ahead := slot.waiting
	slot.waiting--
	p.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}

	return &BusyError{Host: host, RetryAfter: time.Duration(ahead) * max(p.delay, time.Second)}
}

func (p *Politeness) slot(host string) *hostSlot {
	p.mu.Lock()
	defer p.mu.Unlock()

	slot, ok := p.hosts[host]
	if !ok {
		slot = &hostSlot{turn: make(chan struct{}, 1)}
		p.hosts[host] = slot
	}

	return slot
}

// wait pauses for d, or until ctx ends.
func wait(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}

	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
