package commands

import (
	laravel "go.laravel.com"

	"app/privacy"
)

var All = []laravel.Command{
	&Inspire{},
	&QueuePing{},
	&WorkAgent{},
	&RunFetcher{},
	&RunEval{},
	&ScoringBackfill{},
	&ImagesBackfill{},
	&MakeAdmin{},
	&SetPlan{},
	&PreviewDigest{},
	&RunDigests{},
	&privacy.PruneCommand{},
	&RunBackup{},
	&RestoreTest{},
	&RestoreBackup{},
	&ForgetBounce{},
	&MonitorCheck{},
	&Doctor{},
}
