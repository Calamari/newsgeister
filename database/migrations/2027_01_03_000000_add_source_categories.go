package migrations

import (
	"context"

	"go.laravel.com/db"
)

// The catalogue shows what a source is about. Seeded sources get theirs
// from the seed list, others from an admin; until then they have none.
func addSourceCategories(ctx context.Context) error {
	_, err := db.Exec(ctx, `alter table sources add column if not exists category text`)

	return err
}
