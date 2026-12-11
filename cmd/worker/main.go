// Command worker runs the queue worker, which processes queued jobs and
// workflows. It is `laravel queue:work`: arguments are queue:work options,
// such as --concurrency=4 or --stop-when-empty. Without --queue it works
// every queue, in order: account mail, billing (Mollie's webhook calls), the morning
// digest, then jobs.Queues (discovery, reading, agent, ingest, then scoring). Mornings
// with many digests want a worker of their own: `worker --queue=digest --concurrency=8`. `worker agent` is `laravel agent:work`
// instead: the agent queue alone, checked every 250 ms.
package main

import (
	"os"
	"slices"
	"strings"

	laravel "go.laravel.com"

	"app/accounts"
	"app/billing"
	"app/bootstrap"
	"app/digest"
	"app/jobs"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "agent" {
		os.Args[1] = "agent:work"
		laravel.Run(bootstrap.Options())
		return
	}
	os.Args = slices.Insert(os.Args, 1, "queue:work")
	if !slices.ContainsFunc(os.Args, func(arg string) bool { return strings.HasPrefix(arg, "--queue") }) {
		os.Args = append(os.Args, "--queue="+strings.Join(append([]string{accounts.MailQueue, billing.Queue, digest.Queue}, jobs.Queues...), ","))
	}
	laravel.Run(bootstrap.Options())
}
