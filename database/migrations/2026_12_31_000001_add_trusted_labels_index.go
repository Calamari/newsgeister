package migrations

import (
	"context"

	"go.laravel.com/db"
)

// The admin's page of a label lists and counts the stories whose trusted
// labels have it; without this index both read every enrichment.
func addTrustedLabelsIndex(ctx context.Context) error {
	_, err := db.Exec(ctx, `create index if not exists item_enrichments_trusted_labels_index
		on item_enrichments using gin (trusted_labels)`)

	return err
}
