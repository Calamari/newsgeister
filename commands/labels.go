package commands

import (
	"context"

	"go.laravel.com/console"

	"app/jobs"
)

// TranslateLabels queues the translation of every label that lacks one
// of the app's languages, such as all of them after a language is added
// (docs/how-to/translations.md). The schedule runs it daily.
type TranslateLabels struct{}

func (*TranslateLabels) Name() string { return "labels:translate" }
func (*TranslateLabels) Description() string {
	return "Queue the translation of labels that lack one of the app's languages"
}

func (*TranslateLabels) Run(ctx context.Context, c *console.Console) error {
	n, err := jobs.TranslateLabels(ctx)
	if err != nil {
		return err
	}
	c.Successf("Queued %d labels for translation on the labels queue. Run `make worker` to work through them.", n)

	return nil
}

func translateLabels(ctx context.Context) error {
	_, err := jobs.TranslateLabels(ctx)
	return err
}
