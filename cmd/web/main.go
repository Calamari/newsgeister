// Command web serves the NewsGeister web app (HTTP, Inertia pages, admin).
//
// It is the same program as main.go at the module root, which the laravel CLI,
// `laravel dev` and `go run .` build. Like it, it also runs any console
// command given as an argument, e.g. `web migrate`. Started under the name
// worker, fetcher or eval (the production image links those names to it),
// it is that program (entry.Args).
package main

import (
	"os"
	"path/filepath"

	laravel "go.laravel.com"

	"app/bootstrap"
	"app/entry"
)

func main() {
	os.Args = entry.Must(entry.Args(filepath.Base(os.Args[0]), os.Args))
	laravel.Run(bootstrap.Options())
}
