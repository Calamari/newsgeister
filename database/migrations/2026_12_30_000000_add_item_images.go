package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Follow-up to launch readiness: articles' pictures, served from our own
// host (docs/how-to/ingest.md, Pictures; ADR 0009).
//
//   - item_images: an item's picture: where it came from, and either the
//     key of the stored WebP variants (status ready) or why there is none
//     (failed, skipped). There is no foreign key to items on purpose: the
//     daily purge finds the rows of items that are gone and deletes their
//     files before the row; a cascade would leave the files behind.
//   - sources.show_images: the admin's switch to show no pictures of a
//     source.
func addItemImages(ctx context.Context) error {
	for _, statement := range []string{
		`create table item_images (
			item_id bigint primary key,
			source_url text not null,
			status text not null check (status in ('ready', 'failed', 'skipped')),
			key text,
			widths integer[] not null default '{}',
			width integer,
			height integer,
			source_type text,
			bytes integer not null default 0,
			reason text,
			error text,
			process_ms integer,
			created_at timestamp(0) without time zone not null,
			updated_at timestamp(0) without time zone not null,
			check ((status = 'ready') = (key is not null))
		)`,
		`create index item_images_key_index on item_images (key) where key is not null`,
		`create index item_images_created_at_index on item_images (created_at)`,
		`alter table sources add column show_images boolean not null default true`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
