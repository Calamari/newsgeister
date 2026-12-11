// Command emailstyle writes the morning digest email's colours and type
// (digest/email_style_gen.go) from the design system's tokens. Run it with
// `go generate ./digest`; a test fails when the file is out of date.
package main

import (
	"flag"
	"log"
	"os"

	"app/internal/digest"
)

func main() {
	tokens := flag.String("tokens", "../resources/design-system/tokens.json", "the design tokens")
	out := flag.String("out", "email_style_gen.go", "the Go file to write")
	pkg := flag.String("package", "digest", "its package")
	flag.Parse()

	data, err := os.ReadFile(*tokens)
	if err != nil {
		log.Fatal(err)
	}
	source, err := digest.GenerateEmailStyle(data, *pkg)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, source, 0o644); err != nil {
		log.Fatal(err)
	}
}
