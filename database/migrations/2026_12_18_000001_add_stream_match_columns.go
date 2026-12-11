package migrations

import (
	"context"
	"strings"

	"go.laravel.com/db"

	"app/internal/domain"
)

// Phase 4 review: the stream's candidates query read every enrichment and
// every summary and packed what rules read into one text per row.
//
// items.match_words keeps the normalized words of an item's title and
// summaries (domain.MatchWords), which topics and rules match; the store
// writes it when an item gets ready and when a summary is saved.
//
// item_enrichments gets the item's source and publication time (window_at,
// coalesce(published_at, created_at)), kept in step by triggers, so that the
// candidates query reads only the enrichments of the person's sources in
// the window, through item_enrichments_window_index, rather than all of
// them.
func addStreamMatchColumns(ctx context.Context) error {
	for _, statement := range []string{
		`alter table items add column match_words text`,
		`alter table item_enrichments
			add column source_id bigint,
			add column window_at timestamp(6) without time zone`,
		`update item_enrichments e set source_id = i.source_id, window_at = coalesce(i.published_at, i.created_at)
			from items i where i.id = e.item_id`,
		`create index item_enrichments_window_index on item_enrichments (source_id, window_at)`,
		`create function item_enrichments_window() returns trigger language plpgsql as $$
			begin
				select i.source_id, coalesce(i.published_at, i.created_at) into new.source_id, new.window_at
				from items i where i.id = new.item_id;
				return new;
			end $$`,
		`create trigger item_enrichments_window before insert on item_enrichments
			for each row execute function item_enrichments_window()`,
		`create function items_enrichment_window() returns trigger language plpgsql as $$
			begin
				update item_enrichments set source_id = new.source_id, window_at = coalesce(new.published_at, new.created_at)
				where item_id = new.id;
				return null;
			end $$`,
		`create trigger items_enrichment_window after update of source_id, published_at, created_at on items
			for each row when (old.source_id is distinct from new.source_id
				or coalesce(old.published_at, old.created_at) is distinct from coalesce(new.published_at, new.created_at))
			execute function items_enrichment_window()`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return backfillMatchWords(ctx)
}

// backfillMatchWords works out the match words of the ready items of the
// last 30 days, in batches; older items are outside every window that
// reads them.
func backfillMatchWords(ctx context.Context) error {
	type row struct {
		ID    int64
		Title string
		Whats string
	}
	var after int64
	for {
		rows, err := db.Select[row](ctx, `
			select i.id, coalesce(i.title, '') as title,
				coalesce((select string_agg(su.what, chr(31) order by su.language) from item_summaries su where su.item_id = i.id), '') as whats
			from items i
			where i.id > ? and i.state = 'ready' and coalesce(i.published_at, i.created_at) > now() - interval '30 days'
			order by i.id limit 2000`, after)
		if err != nil || len(rows) == 0 {
			return err
		}
		ids, words := make([]int64, len(rows)), make([]string, len(rows))
		for k, r := range rows {
			ids[k], words[k] = r.ID, domain.MatchWords(r.Title, strings.Split(r.Whats, "\x1f")...)
		}
		if _, err := db.Exec(ctx, `
			update items i set match_words = u.words
			from unnest(?::bigint[], ?::text[]) as u(id, words) where i.id = u.id`, ids, words); err != nil {
			return err
		}
		after = rows[len(rows)-1].ID
	}
}
