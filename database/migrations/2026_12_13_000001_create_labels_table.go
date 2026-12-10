package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// labels are the yes/no questions the rubric asks about every article. The
// global set starts with these; rules (phase 4) add more.
func createLabelsTable(ctx context.Context) error {
	err := schema.Create(ctx, "labels", func(table *schema.Blueprint) {
		table.ID()
		table.String("key").Unique()
		table.Text("description")
		table.BigInteger("created_by_rule_id").Nullable()
		table.Timestamp("created_at").UseCurrent()
	})
	if err != nil {
		return err
	}

	for _, label := range seedLabels {
		if _, err := db.Exec(ctx, "insert into labels (key, description) values ($1, $2)", label[0], label[1]); err != nil {
			return err
		}
	}

	return nil
}

var seedLabels = [][2]string{
	{"funding_announcement", "The article announces that a company raised money (a funding round, an investment, an IPO)."},
	{"product_announcement", "The article announces a new product, feature, version or service."},
	{"listicle", "The article is a numbered or bulleted list of items (\"10 ways to …\")."},
	{"opinion", "The article argues for a personal view: a comment, column, essay or editorial."},
	{"press_release", "The article is a press release or reads like one, written by the organisation it is about."},
	{"sponsored", "The article is advertising, sponsored or paid content, or promotes affiliate links."},
	{"politics", "The article is about politics, government, elections, laws or public policy."},
	{"local", "The article is about a single city or region and mainly matters to people there."},
	{"technology", "The article is about technology, software, computers, the internet or AI."},
	{"science", "The article is about science or research: studies, discoveries, space, nature."},
	{"economy", "The article is about the economy, business, companies, markets, jobs or money."},
	{"culture", "The article is about culture: arts, books, film, music, TV, games or media."},
	{"sports", "The article is about sports."},
	{"health", "The article is about health, medicine, illness or care."},
	{"climate", "The article is about the climate, climate change, the environment or energy transition."},
}
