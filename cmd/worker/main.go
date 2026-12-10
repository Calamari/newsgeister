// Command worker runs the queue worker, which processes queued jobs and
// workflows. It is `laravel queue:work`: arguments are queue:work options,
// such as --concurrency=4 or --stop-when-empty. Without --queue it works
// every queue, in order: account mail, then jobs.Queues (discovery, reading,
// ingest, then scoring).
package main

import (
	"os"
	"slices"
	"strings"

	laravel "go.laravel.com"

	"app/accounts"
	"app/bootstrap"
	"app/jobs"
)

func main() {
	os.Args = slices.Insert(os.Args, 1, "queue:work")
	if !slices.ContainsFunc(os.Args, func(arg string) bool { return strings.HasPrefix(arg, "--queue") }) {
		os.Args = append(os.Args, "--queue="+strings.Join(append([]string{accounts.MailQueue}, jobs.Queues...), ","))
	}
	laravel.Run(bootstrap.Options())
}
