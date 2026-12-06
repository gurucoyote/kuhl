// Command kpm is kuhl's package manager: it turns the lock file into
// node_modules and turns TypeScript and ES modules into CommonJS. It is a
// separate binary on purpose - the runtime stays lean, and building is this
// tool's job.
package main

import (
	"os"

	"github.com/gurucoyote/kuhl/internal/kpm"
)

func main() {
	os.Exit(kpm.Main(os.Args[1:], os.Stdout, os.Stderr))
}
