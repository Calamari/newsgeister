// Command fetcher runs the feed fetcher loop. It is `laravel fetcher:run`:
// arguments are its options, such as --once.
package main

import (
	"os"

	laravel "go.laravel.com"

	"app/bootstrap"
	"app/entry"
)

func main() {
	os.Args = entry.Must(entry.Args("fetcher", os.Args))
	laravel.Run(bootstrap.Options())
}
