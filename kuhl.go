// Package kuhl is the embedding surface of the runtime: one call with its own
// streams and exit code, no os.Exit and no flag parsing. A multicall binary
// imports this package, owns the command line itself and hands the script over.
//
// The standalone command in cmd/kuhl is the thin case of the same code: it
// reads a file or stdin, calls Command and exits with what came back.
package kuhl

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/gurucoyote/kuhl/internal/kpm"
	"github.com/gurucoyote/kuhl/internal/nodejs"
)

// Options is one run. Stdin, Stdout and Stderr default to this process's
// os.Stdin, os.Stdout and os.Stderr; a host that redirects passes its files.
type Options = nodejs.Options

// Run executes the script in opts and returns the exit code. process.exit()
// ends the run, not the process.
func Run(opts Options) int { return nodejs.Run(opts) }

// DefaultNodeVersion is what process.version reports; the truth is in
// process.versions.akmesh.
const DefaultNodeVersion = nodejs.DefaultNodeVersion

// ToolVersion is this runtime's own version.
const ToolVersion = nodejs.ToolVersion

// Command is the node command line: flags, script, stdin, exit code. name is
// what the error lines and the usage text call the program; empty means
// "kuhl". A multicall host passes the name it was invoked as.
func Command(args []string, stdin, stdout, stderr *os.File, name string) int {
	if name == "" {
		name = "kuhl"
	}
	execPath, err := os.Executable()
	if err != nil {
		execPath = os.Args[0]
	}

	var (
		source    string
		filename  string
		printExpr bool
		haveCode  bool
		script    string
		rest      []string
	)

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			if i+1 < len(args) {
				script = args[i+1]
				rest = args[i+2:]
			}
			i = len(args)
		case a == "-v" || a == "--version":
			fmt.Fprintln(stdout, "v"+nodejs.DefaultNodeVersion)
			return 0
		case a == "-h" || a == "--help":
			usage(stdout, name)
			return 0
		case a == "-e" || a == "--eval" || a == "-p" || a == "--print":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "%s: option %s requires an argument\n\n", name, a)
				usage(stderr, name)
				return 9
			}
			source = args[i+1]
			haveCode = true
			printExpr = a == "-p" || a == "--print"
			filename = "[eval]"
			rest = args[i+2:]
			i = len(args)
		case strings.HasPrefix(a, "-") && a != "-":
			fmt.Fprintf(stderr, "%s: bad option: %s\n\n", name, a)
			usage(stderr, name)
			return 9
		default:
			script = a
			rest = args[i+1:]
			i = len(args)
		}
	}

	argv := []string{execPath}
	switch {
	case haveCode:
		argv = append(argv, rest...)
		if printExpr {
			source = printWrapper(source)
		}
	case script == "-" || script == "":
		// Node reads stdin when it is not a terminal; without a terminal there
		// is no REPL to fall back to, so that is the only option here.
		if script == "" && isTerminal(stdin) {
			fmt.Fprintf(stderr, "%s: no script given and stdin is a terminal\n\n", name)
			usage(stderr, name)
			return 9
		}
		b, err := io.ReadAll(stdin)
		if err != nil {
			fmt.Fprintf(stderr, "%s: reading stdin: %v\n", name, err)
			return 1
		}
		source = string(b)
		filename = "[stdin]"
		if script == "-" {
			// Node keeps the dash itself in argv: [node, "-", a]. Only the
			// bare stdin case (no script at all) has just the program.
			argv = append(argv, "-")
		}
		argv = append(argv, rest...)
	default:
		b, err := os.ReadFile(script)
		if err != nil {
			if os.IsNotExist(err) {
				fmt.Fprintf(stderr, "%s: cannot find module '%s'\n", name, script)
			} else {
				fmt.Fprintf(stderr, "%s: %v\n", name, err)
			}
			return 1
		}
		source = string(b)
		filename = absPath(script)
		argv = append(append(argv, filename), rest...)
	}

	return nodejs.Run(nodejs.Options{
		Source:      source,
		Filename:    filename,
		NodeVersion: nodejs.DefaultNodeVersion,
		ToolVersion: nodejs.ToolVersion,
		Argv:        argv,
		Stdin:       stdin,
		Stdout:      stdout,
		Stderr:      stderr,
	})
}

// printWrapper turns -p "<expr>" into code that prints the value the way a
// terminal user expects: strings bare, everything else as JSON.
func printWrapper(expr string) string {
	return `(function () {
  var v = (` + expr + `
);
  if (typeof v === "string") { process.stdout.write(v + "\n"); return; }
  if (typeof v === "undefined") { process.stdout.write("undefined\n"); return; }
  try { process.stdout.write(JSON.stringify(v) + "\n"); }
  catch (e) { process.stdout.write(String(v) + "\n"); }
})();`
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

func absPath(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

func usage(w io.Writer, name string) {
	fmt.Fprintf(w, `Usage: %s [options] [script.js] [arguments]

Options:
  -e, --eval <code>    evaluate the code and exit
  -p, --print <code>   evaluate the code, print the result, exit
  -v, --version        print the version this runtime reports
  -h, --help           print this help

The script runs as a CommonJS module: require(), module, exports, __filename
and __dirname are available. Without a script, %s reads the program from
stdin.
`, name, name)
}

// KPMCommand runs kpm, the package manager, with the same streams. It lives
// here because internal/kpm is not importable from another module: this is the
// public handle for an embedder that wants to offer kpm next to kuhl.
func KPMCommand(args []string, stdout, stderr *os.File) int {
	return kpm.Main(args, stdout, stderr)
}
