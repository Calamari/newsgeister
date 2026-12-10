// Command worker runs the queue worker, which processes queued jobs and
// workflows. It is `laravel queue:work`: arguments are queue:work options,
// such as --concurrency=4 or --stop-when-empty. Without --queue it works the
// mail queue (verification and reset links) and the discovery queue
// ("Add a source") ahead of the default (ingest) queue.
package main

import (
	"os"
	"slices"
	"strings"

	laravel "go.laravel.com"

	"app/bootstrap"
)

func main() {
	os.Args = slices.Insert(os.Args, 1, "queue:work")
	if !slices.ContainsFunc(os.Args, func(arg string) bool { return strings.HasPrefix(arg, "--queue") }) {
		os.Args = append(os.Args, "--queue=mail,discovery,default")
	}
	laravel.Run(bootstrap.Options())
}
