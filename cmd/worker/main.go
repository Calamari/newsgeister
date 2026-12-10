// Command worker runs the queue worker, which processes queued jobs and
// workflows. It is `laravel queue:work`: arguments are queue:work options,
// such as --concurrency=4 or --stop-when-empty.
package main

import (
	"os"
	"slices"

	laravel "go.laravel.com"

	"app/bootstrap"
)

func main() {
	os.Args = slices.Insert(os.Args, 1, "queue:work")
	laravel.Run(bootstrap.Options())
}
