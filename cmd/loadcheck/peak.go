package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
)

// peak makes PeakDigests morning digests due now, as at 7:00 when most
// people keep the default time, and follows them until all are sent.
func peak(ctx context.Context, url string) error {
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())

	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		return err
	}
	start := time.Now().UTC().Truncate(time.Second)
	today := start.In(berlin)
	day := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	rows, err := conn.Query(ctx, `
		update digest_settings set next_digest_at = $1, next_digest_day = $2
		where user_id in (select id from users where email like '%@`+peopleDomain+`' order by id limit $3)
		returning user_id`, start, day, PeakDigests)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	log.Printf("%d digests due at %s.", len(ids), start.Format(time.TimeOnly))

	deadline := start.Add(30 * time.Minute)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(15 * time.Second):
		}
		var queued, sending, sent, skipped, failed int
		var last *time.Time
		err := conn.QueryRow(ctx, `
			select count(*) filter (where status = 'queued'), count(*) filter (where status = 'sending'),
				count(*) filter (where status = 'sent'), count(*) filter (where status = 'skipped'),
				count(*) filter (where status = 'failed'), max(sent_at)
			from digest_sends where local_date = $1 and user_id = any($2)`, day, ids).
			Scan(&queued, &sending, &sent, &skipped, &failed, &last)
		if err != nil {
			return err
		}
		took := "-"
		if last != nil {
			took = last.Sub(start).Round(time.Second).String()
		}
		log.Printf("queued %d, sending %d, sent %d, skipped %d, failed %d; last sent after %s", queued, sending, sent, skipped, failed, took)
		if sent+skipped+failed >= len(ids) {
			fmt.Printf("\nThe peak of %d digests took %s (%d sent, %d skipped, %d failed).\n", len(ids), took, sent, skipped, failed)
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the peak isn't done after 30 minutes")
		}
	}
}
