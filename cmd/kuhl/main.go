// Command kuhl is the standalone face of the runtime. The command line, the
// usage text and the exit code live in package kuhl, so a multicall binary
// that imports the package behaves the same as this binary.
package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/gurucoyote/kuhl"
)

// main hands over the name the binary was started as: a symlink called
// sqlite3 answers the SQLite shell, "kuhl" answers the runtime.
func main() {
	name := "kuhl"
	if len(os.Args) > 0 {
		name = strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	}
	os.Exit(kuhl.Command(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, name))
}
