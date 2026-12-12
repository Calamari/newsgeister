// Command worker runs the queue worker, which processes queued jobs and
// workflows. It is `laravel queue:work`: arguments are queue:work options,
// such as --concurrency=4 or --stop-when-empty. Without --queue it works
// every queue, in queues.Order: account mail, privacy (data export and
// account deletion), billing (Mollie's webhook
// calls), the morning digest, then jobs.Queues (discovery, reading, agent,
// ingest, then scoring), one job at a time unless --concurrency says otherwise.
//
// `worker digest` works the morning digest's queue alone with 2 job slots
// (--concurrency changes that). Production runs it next to the other
// workers. Two slots keep the morning's burst from slowing the stream for
// everyone else (each digest is mostly Postgres work); more slots send a
// big morning sooner at that cost (docs/how-to/digest.md).
//
// `worker agent` is `laravel agent:work` instead: the agent queue alone,
// checked every 250 ms.
package main

import (
	"os"

	laravel "go.laravel.com"

	"app/bootstrap"
	"app/entry"
)

func main() {
	os.Args = entry.Must(entry.Args("worker", os.Args))
	laravel.Run(bootstrap.Options())
}
