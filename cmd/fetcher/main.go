// Command fetcher runs the feed fetcher loop. It is `laravel fetcher:run`:
// arguments are its options, such as --once.
package main

import (
	"os"
	"slices"

	laravel "go.laravel.com"

	"app/bootstrap"
)

func main() {
	os.Args = slices.Insert(os.Args, 1, "fetcher:run")
	laravel.Run(bootstrap.Options())
}
