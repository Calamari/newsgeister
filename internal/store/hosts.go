package store

import (
	"context"
	"database/sql"
	"time"
)

// The turns use the database's clock, so that processes whose clocks differ
// still agree on when a host is free.
const dbNow = `(clock_timestamp() at time zone 'utc')`

// TakeTurn claims host for token in one statement: the insert creates the
// host's row, the conditional update takes a row whose turn has ended and
// whose delay has passed, and the row lock makes concurrent claims wait for
// each other. It must not run inside a transaction, or other processes
// wouldn't see the turn until the commit.
func (s *Store) TakeTurn(ctx context.Context, host, token string, hold time.Duration) (bool, time.Duration, error) {
	var taken string
	err := s.db(ctx).QueryRowContext(ctx, `
		insert into host_turns (host, token, held_until, free_at)
		values ($1, $2, `+dbNow+` + make_interval(secs => $3), null)
		on conflict (host) do update set token = excluded.token, held_until = excluded.held_until
		where (host_turns.held_until is null or host_turns.held_until <= `+dbNow+`)
			and (host_turns.free_at is null or host_turns.free_at <= `+dbNow+`)
		returning host`,
		host, token, hold.Seconds(),
	).Scan(&taken)
	if err == nil {
		return true, 0, nil
	}
	if !isNoRows(err) {
		return false, 0, err
	}

	var freeIn sql.NullFloat64
	err = s.db(ctx).QueryRowContext(ctx, `
		select case when held_until > `+dbNow+` then 0
			else extract(epoch from free_at - `+dbNow+`) end
		from host_turns where host = $1`,
		host,
	).Scan(&freeIn)
	if err != nil && !isNoRows(err) {
		return false, 0, err
	}

	return false, max(time.Duration(freeIn.Float64*float64(time.Second)), 0), nil
}

// EndTurn frees host after delay, unless the turn ran out and another token
// has taken it since.
func (s *Store) EndTurn(ctx context.Context, host, token string, delay time.Duration) error {
	_, err := s.exec(ctx, `
		update host_turns set token = null, held_until = null, free_at = `+dbNow+` + make_interval(secs => $3)
		where host = $1 and token = $2`,
		host, token, delay.Seconds())

	return err
}
