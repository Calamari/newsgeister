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
	&MakeAdmin{},
	&SetPlan{},
	&PreviewDigest{},
	&RunDigests{},
	&privacy.PruneCommand{},
	&RunBackup{},
	&RestoreTest{},
	&RestoreBackup{},
	&BackupKeygen{},
	&ForgetBounce{},
	&MonitorCheck{},
	&Doctor{},
}
