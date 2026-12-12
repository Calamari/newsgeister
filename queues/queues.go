// Package queues knows the app's queues and jobs as a whole: the order a
// worker takes the queues in, the jobs the app registers, each job's
// timeout, and how long a queue's oldest job may wait before the admin
// overview warns about it.
package queues

import (
	"cmp"
	"reflect"
	"slices"
	"time"

	"go.laravel.com/queue"

	"app/accounts"
	"app/agent"
	"app/billing"
	"app/bounces"
	"app/digest"
	"app/jobs"
	"app/privacy"
	"app/social"
)

// Order is the queues in the order a worker takes them: account mail,
// someone is waiting for it; a data export or an account deletion; Mollie's webhook calls; the morning digest;
// then jobs.Queues (discovery, reading, agent, ingest, then scoring).
var Order = slices.Concat([]string{accounts.MailQueue, privacy.Queue, billing.Queue, digest.Queue}, jobs.Queues)

// Jobs are the app's job types, for laravel.Options.Jobs.
var Jobs = slices.Concat(jobs.All, agent.Jobs, social.Jobs, billing.Jobs, digest.Jobs, privacy.Jobs, bounces.Jobs)

// defaultTimeout is the queue's timeout for a job without one of its own.
const defaultTimeout = time.Minute

// Timeout is how long one attempt of the job named name may run before the
// worker stops it: the job's JobOptions().Timeout, or the queue's default
// of a minute (also for the framework's own jobs, such as
// laravel.mail.deliver, which set none).
func Timeout(name string) time.Duration {
	return cmp.Or(timeouts[name], defaultTimeout)
}

var timeouts = func() map[string]time.Duration {
	timeouts := map[string]time.Duration{}
	for _, job := range Jobs {
		name := reflect.TypeOf(job).PkgPath() + "." + reflect.TypeOf(job).Name()
		if named, ok := job.(interface{ JobName() string }); ok {
			name = named.JobName()
		}
		if with, ok := job.(interface{ JobOptions() queue.Options }); ok {
			timeouts[name] = with.JobOptions().Timeout
		}
	}
	return timeouts
}()

// waits is how long the oldest waiting job of a queue may have waited
// before the admin overview warns. Someone waits for account mail and the
// agent's reply; Mollie retries its webhook calls; the morning digest is a
// burst the digest worker clears within its window; scoring runs behind
// ingest and catches up overnight.
var waits = map[string]time.Duration{
	accounts.MailQueue:      2 * time.Minute,
	privacy.Queue:           5 * time.Minute,
	billing.Queue:           5 * time.Minute,
	digest.Queue:            30 * time.Minute,
	jobs.QueueDiscovery:     2 * time.Minute,
	jobs.QueueReading:       10 * time.Minute,
	jobs.QueueAgent:         time.Minute,
	"default":               30 * time.Minute,
	jobs.QueueEnrichPreview: 5 * time.Minute,
	jobs.QueueImages:        time.Hour,
	"enrich":                6 * time.Hour,
	"summaries":             6 * time.Hour,
	jobs.QueueLabels:        6 * time.Hour,
	"shadow":                24 * time.Hour,
}

// MaxWait is how long the oldest waiting job of the queue may have
// waited before the admin overview warns: half an hour for a queue it
// doesn't know.
func MaxWait(queue string) time.Duration {
	return cmp.Or(waits[queue], 30*time.Minute)
}

// Rank orders queues as a worker takes them, unknown ones last by name.
func Rank(a, b string) int {
	i, j := slices.Index(Order, a), slices.Index(Order, b)
	if i < 0 {
		i = len(Order)
	}
	if j < 0 {
		j = len(Order)
	}

	return cmp.Or(cmp.Compare(i, j), cmp.Compare(a, b))
}
