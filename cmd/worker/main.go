// Command worker runs the queue worker, which processes queued jobs and
// workflows. It is `laravel queue:work`: arguments are queue:work options,
// such as --concurrency=4 or --stop-when-empty. Without --queue it works
// every queue, in order: account mail, billing (Mollie's webhook calls), the
// morning digest, then jobs.Queues (discovery, reading, agent, ingest, then
// scoring), one job at a time unless --concurrency says otherwise.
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
	"slices"
	"strings"

	laravel "go.laravel.com"

	"app/accounts"
	"app/billing"
	"app/bootstrap"
	"app/digest"
	"app/jobs"
)

// digestSlots is how many digests `worker digest` builds and sends at once
// unless --concurrency says otherwise.
const digestSlots = "2"

func main() {
	os.Args = arguments(os.Args)
	laravel.Run(bootstrap.Options())
}

// arguments turns the worker's arguments into the command's.
func arguments(args []string) []string {
	args = slices.Clone(args)
	if len(args) > 1 && args[1] == "agent" {
		args[1] = "agent:work"
		return args
	}
	if len(args) > 1 && args[1] == "digest" {
		args = slices.Delete(args, 1, 2)
		args = slices.Insert(args, 1, "queue:work", "--queue="+digest.Queue)
		if !slices.ContainsFunc(args, func(arg string) bool { return strings.HasPrefix(arg, "--concurrency") }) {
			args = append(args, "--concurrency="+digestSlots)
		}
		return args
	}
	args = slices.Insert(args, 1, "queue:work")
	if !slices.ContainsFunc(args, func(arg string) bool { return strings.HasPrefix(arg, "--queue") }) {
		args = append(args, "--queue="+strings.Join(append([]string{accounts.MailQueue, billing.Queue, digest.Queue}, jobs.Queues...), ","))
	}

	return args
}
