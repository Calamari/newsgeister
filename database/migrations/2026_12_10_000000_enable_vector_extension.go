package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// pgvector holds embeddings (item_enrichments.embedding, later users.taste_vector).
func enableVectorExtension(ctx context.Context) error {
	return schema.EnsureVectorExtension(ctx)
}
