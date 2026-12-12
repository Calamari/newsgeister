// Package entry turns a program's arguments into the console command it
// runs. The binaries in cmd/ are one program under four names (web,
// worker, fetcher, eval); the production image ships it once, with the
// other names linked to it, and the name it is started by picks the
// command (docs/how-to/deploy.md).
package entry

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"app/digest"
	"app/queues"
)

// DigestSlots is how many digests `worker digest` builds and sends at once
// unless --concurrency says otherwise.
const DigestSlots = "2"

// Args are the console arguments for args (os.Args) when the program runs
// as program: "worker", "fetcher", "eval", or "web" (also "main", as
// `go run` names it), whose arguments stay as they are. Any other name is
// refused: a link with a typo would otherwise start the web server where
// a worker was meant to run.
func Args(program string, args []string) ([]string, error) {
	switch strings.TrimSuffix(program, ".exe") {
	case "worker":
		return worker(args), nil
	case "fetcher":
		return slices.Insert(slices.Clone(args), 1, "fetcher:run"), nil
	case "eval":
		return slices.Insert(slices.Clone(args), 1, "eval:run"), nil
	case "web", "main":
		return args, nil
	}

	return nil, fmt.Errorf("%q isn't one of this program's names: start it as web, worker, fetcher or eval", program)
}

// Must exits with status 2 and the error when Args refused the name.
func Must(args []string, err error) []string {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	return args
}

// worker: `worker agent` is agent:work; `worker digest` is the digest
// queue alone with DigestSlots; anything else is queue:work, on every
// queue in queues.Order unless --queue says otherwise.
func worker(args []string) []string {
	args = slices.Clone(args)
	if len(args) > 1 && args[1] == "agent" {
		args[1] = "agent:work"
		return args
	}
	if len(args) > 1 && args[1] == "digest" {
		args = slices.Delete(args, 1, 2)
		args = slices.Insert(args, 1, "queue:work", "--queue="+digest.Queue)
		if !slices.ContainsFunc(args, func(arg string) bool { return strings.HasPrefix(arg, "--concurrency") }) {
			args = append(args, "--concurrency="+DigestSlots)
		}
		return args
	}
	args = slices.Insert(args, 1, "queue:work")
	if !slices.ContainsFunc(args, func(arg string) bool { return strings.HasPrefix(arg, "--queue") }) {
		args = append(args, "--queue="+strings.Join(queues.Order, ","))
	}

	return args
}
