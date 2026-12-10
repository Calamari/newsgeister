package commands

import laravel "go.laravel.com"

var All = []laravel.Command{
	&Inspire{},
	&QueuePing{},
	&RunFetcher{},
	&RunEval{},
	&ScoringBackfill{},
	&MakeAdmin{},
}
