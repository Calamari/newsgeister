// Command eval runs the scorer eval set (architecture §7.1). It is
// `laravel eval:run`: arguments are its options.
package main

import (
	"os"
	"slices"

	laravel "go.laravel.com"

	"app/bootstrap"
)

func main() {
	os.Args = slices.Insert(os.Args, 1, "eval:run")
	laravel.Run(bootstrap.Options())
}
