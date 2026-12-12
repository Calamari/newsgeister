// Command eval runs the scorer eval set (architecture §7.1). It is
// `laravel eval:run`: arguments are its options.
package main

import (
	"os"

	laravel "go.laravel.com"

	"app/bootstrap"
	"app/entry"
)

func main() {
	os.Args = entry.Must(entry.Args("eval", os.Args))
	laravel.Run(bootstrap.Options())
}
