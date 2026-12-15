package seeders

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"

	"app/internal/domain"
	"app/internal/store"
	"app/services"
)

//go:embed data/sources.json
var sourcesJSON []byte

// seedSource is an entry of data/sources.json. Origin ("owner" for feeds the
// product owner picked, "suggested" for the phase 1 list) and HypeHeavy
// document the list; they aren't stored.
type seedSource struct {
	Title     string `json:"title"`
	URL       string `json:"url"`
	SiteURL   string `json:"site_url"`
	Kind      string `json:"kind"`
	Language  string `json:"language"`
	Category  string `json:"category"`
	Origin    string `json:"origin"`
	HypeHeavy bool   `json:"hype_heavy"`
}

// sources adds the seed feeds, or updates them when they exist.
func sources(ctx context.Context) error {
	var seeds []seedSource
	if err := json.Unmarshal(sourcesJSON, &seeds); err != nil {
		return fmt.Errorf("data/sources.json: %w", err)
	}

	st := services.From(ctx).Store
	for _, seed := range seeds {
		err := st.UpsertSource(ctx, store.SeedSource{
			URL:      seed.URL,
			Title:    seed.Title,
			Kind:     domain.SourceKind(seed.Kind),
			Language: seed.Language,
			SiteURL:  seed.SiteURL,
			Category: domain.SourceCategory(seed.Category),
		})
		if err != nil {
			return fmt.Errorf("seed %s: %w", seed.URL, err)
		}
	}

	return nil
}
