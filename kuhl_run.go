package kuhl

import (
	"fmt"
	"os"
	"strings"

	"github.com/gurucoyote/kuhl/internal/brurun"
)

// runUsage is what "kuhl run --help" prints.
const runUsage = `usage: kuhl run <collection-dir> [options]

Runs every .bru file in the collection, in meta.seq order.

  --env <name>          environment from environments/<name>.bru
  --env-var k=v         set a variable for this run (repeatable, wins)
  --reporter console    one line per request and test (default)
  --reporter json       machine-readable summary
  --bail                stop after the first failure
  --insecure            do not verify TLS certificates (self-signed test servers)
  --data <file.csv>     run the collection once per row, columns are variables
  --output <file>       write the report to a file; script output stays on stdout
`

// isRunCommand reports whether the argument list starts a collection run. A file
// named "run" keeps working as a script.
func isRunCommand(args []string) bool {
	if len(args) == 0 || args[0] != "run" {
		return false
	}
	if _, err := os.Stat("run"); err == nil {
		return false
	}
	return true
}

// Bruno runs a Bruno collection, the same as "kuhl run" with the arguments that
// follow "run". It is the entry for a host that embeds kuhl under its own command
// (name appears in error lines): unlike Command it never takes "run" for a script
// in the working directory, and it reads no stdin.
func Bruno(args []string, stdout, stderr *os.File, name string) int {
	if name == "" {
		name = "kuhl"
	}
	return runCommand(args, stdout, stderr, name, name)
}

// runCommand parses the flags of "kuhl run" and returns the process exit code:
// 0 when every test passed, 1 otherwise, 9 for a bad invocation.
//
// cmd is how the help names the call: "kuhl run" for the binary, the host's own
// command (e.g. "bssd-installer bruno") for an embedding host.
func runCommand(args []string, stdout, stderr *os.File, name, cmd string) int {
	usage := strings.Replace(runUsage, "kuhl run", cmd, 1)
	opts := brurun.Options{Out: stdout, ErrOut: stderr, EnvVars: map[string]string{}, Reporter: "console"}
	dir, output := "", ""

	need := func(i int, flag string) (string, bool) {
		if i+1 >= len(args) {
			fmt.Fprintf(stderr, "%s: option %s requires an argument\n\n%s", name, flag, usage)
			return "", false
		}
		return args[i+1], true
	}

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			fmt.Fprint(stdout, usage)
			return 0
		case a == "--env" || a == "-e":
			v, ok := need(i, a)
			if !ok {
				return 9
			}
			opts.Env = v
			i++
		case a == "--env-var":
			v, ok := need(i, a)
			if !ok {
				return 9
			}
			k, val, found := strings.Cut(v, "=")
			if !found || k == "" {
				fmt.Fprintf(stderr, "%s: --env-var needs k=v, got %q\n", name, v)
				return 9
			}
			opts.EnvVars[k] = val
			i++
		case a == "--reporter":
			v, ok := need(i, a)
			if !ok {
				return 9
			}
			if v != "console" && v != "json" {
				fmt.Fprintf(stderr, "%s: unknown reporter %q (console, json)\n", name, v)
				return 9
			}
			opts.Reporter = v
			i++
		case a == "--data":
			v, ok := need(i, a)
			if !ok {
				return 9
			}
			opts.Data = v
			i++
		case a == "--output":
			v, ok := need(i, a)
			if !ok {
				return 9
			}
			output = v
			i++
		case a == "--bail":
			opts.Bail = true
		case a == "--insecure":
			opts.Insecure = true
		case strings.HasPrefix(a, "-") && a != "-":
			fmt.Fprintf(stderr, "%s: unknown option %s\n\n%s", name, a, usage)
			return 9
		default:
			if dir != "" {
				fmt.Fprintf(stderr, "%s: one collection at a time, got %q and %q\n", name, dir, a)
				return 9
			}
			dir = a
		}
	}
	if dir == "" {
		fmt.Fprintf(stderr, "%s: %s needs a collection directory\n\n%s", name, cmd, usage)
		return 9
	}
	opts.Dir = dir
	if output != "" {
		f, err := os.Create(output)
		if err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", name, err)
			return 9
		}
		defer f.Close()
		opts.ReportOut = f
	}

	sum, err := brurun.Run(opts)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return 1
	}
	if !sum.OK() {
		return 1
	}
	return 0
}
