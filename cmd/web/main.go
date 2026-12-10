// Command web serves the NewsGeister web app (HTTP, Inertia pages, admin).
//
// It is the same program as main.go at the module root, which the laravel CLI,
// `laravel dev` and `go run .` build. Like it, it also runs any console
// command given as an argument, e.g. `web migrate`.
package main

import (
	laravel "go.laravel.com"

	"app/bootstrap"
)

func main() {
	laravel.Run(bootstrap.Options())
}
