package commands

import laravel "go.laravel.com"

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
}
