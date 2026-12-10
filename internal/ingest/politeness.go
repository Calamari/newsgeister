package ingest

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Politeness lets at most one request per host run at a time in this process,
// with at least a fixed delay between the end of one request and the start of
// the next. Our own code: x/time/rate limits a rate, not "one at a time plus a
// gap", and this is a mutex and a timestamp per host.
type Politeness struct {
	delay time.Duration

	mu    sync.Mutex
	hosts map[string]*hostSlot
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

func NewPoliteness(delay time.Duration) *Politeness {
	return &Politeness{delay: delay, hosts: map[string]*hostSlot{}}
}

// Acquire waits for host's turn and returns the function that ends it. With
// maxWait > 0 it gives up after that long with a *BusyError, or at once when
// another caller is already waiting for the host.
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

	if gap > 0 {
		timer := time.NewTimer(gap)
		defer timer.Stop()

		select {
		case <-timer.C:
		case <-waitCtx.Done():
			<-slot.turn
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return nil, &BusyError{Host: host, RetryAfter: gap}
		}
	}

	var once sync.Once

	return func() {
		once.Do(func() {
			p.mu.Lock()
			slot.freeAt = time.Now().Add(p.delay)
			p.mu.Unlock()
			<-slot.turn
		})
	}, nil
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
