package migrations

import (
	"context"
	"fmt"

	"go.laravel.com/schema"
)

// The near-duplicate lookup finds candidates through four 16-bit bands of the
// simhash: two hashes at most 3 bits apart agree on at least one band.
// fetched_url and content_type keep what re-extracting stored HTML needs.
func addSimhashBandsToItems(ctx context.Context) error {
	return schema.Alter(ctx, "items", func(table *schema.Blueprint) {
		for band := range 4 {
			column := fmt.Sprintf("simhash_band%d", band)
			table.Integer(column).Nullable().StoredAs(fmt.Sprintf("(simhash >> %d) & 65535", 48-16*band))
			table.Index(column)
		}
		table.Text("fetched_url").Nullable()
		table.Text("content_type").Nullable()
	})
}
