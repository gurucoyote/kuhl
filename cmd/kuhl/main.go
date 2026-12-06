// Command kuhl is the standalone face of the runtime. The command line, the
// usage text and the exit code live in package kuhl, so a multicall binary
// that imports the package behaves the same as this binary.
package main

import (
	"os"

	"github.com/gurucoyote/kuhl"
)

func main() {
	os.Exit(kuhl.Command(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, "kuhl"))
}
