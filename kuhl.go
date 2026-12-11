// Package kuhl is the embedding surface of the runtime: one call with its own
// streams and exit code, no os.Exit and no flag parsing. A multicall binary
// imports this package, owns the command line itself and hands the script over.
//
// The standalone command in cmd/kuhl is the thin case of the same code: it
// reads a file or stdin, calls Command and exits with what came back.
package kuhl

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/gurucoyote/kuhl/internal/nodejs"
	"github.com/gurucoyote/kuhl/internal/sqlite3"
)

// Options is one run. Stdin, Stdout and Stderr default to this process's
// os.Stdin, os.Stdout and os.Stderr; a host that redirects passes its files.
type Options = nodejs.Options

// Run executes the script in opts and returns the exit code. process.exit()
// ends the run, not the process.
func Run(opts Options) int { return nodejs.Run(opts) }

// DefaultNodeVersion is what process.version reports; the truth is in
// process.versions.kuhl.
const DefaultNodeVersion = nodejs.DefaultNodeVersion

// ToolVersion is this runtime's own version. A release build stamps
// nodejs.ToolVersion, and this copy is taken after that, at init.
var ToolVersion = nodejs.ToolVersion

// Command is the node command line: flags, script, stdin, exit code. name is
// what the error lines and the usage text call the program; empty means
// "kuhl". A multicall host passes the name it was invoked as.
func Command(args []string, stdin, stdout, stderr *os.File, name string) int {
	if name == "" {
		name = "kuhl"
	}
	// The sqlite3 shell rides in this binary as a second name: started as
	// "sqlite3" by a symlink, or as "kuhl sqlite3". What it answers is the C
	// shell's command line, not ours (internal/sqlite3, taken from akmesh).
	if name == "sqlite3" {
		return sqlite3.Run(args, stdin, stdout, stderr)
	}
	if len(args) > 0 && args[0] == "sqlite3" {
		return sqlite3.Run(args[1:], stdin, stdout, stderr)
	}
	if isRunCommand(args) {
		return runCommand(args[1:], stdout, stderr, name, name+" run")
	}
	execPath, err := os.Executable()
	if err != nil {
		execPath = os.Args[0]
	}
	// When a multicall host runs us, the file on disk carries another name
	// (akmesh) and the command is this one. A child that starts the file again
	// has to be started under the command name, or the host's dispatcher will
	// not know what it is looking at.
	selfName := ""
	if base := strings.TrimSuffix(filepath.Base(execPath), ".exe"); !strings.EqualFold(base, name) {
		selfName = name
	}

	var (
		source    string
		filename  string
		printExpr bool
		haveCode  bool
		script    string
		rest      []string
		allow     []string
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
			// What a script sees as process.version, not this program's own
			// version - packages pick their code path on it. The tool's version
			// is asked for separately, the way akmesh answers `akmesh v0.2.0`.
			fmt.Fprintln(stdout, "v"+nodejs.DefaultNodeVersion)
			return 0
		case a == "--kuhl-version" || a == "-V":
			fmt.Fprintf(stdout, "%s v%s\n", name, nodejs.ToolVersion)
			return 0
		case a == "-h" || a == "--help":
			usage(stdout, name)
			return 0
		case a == "--allow-process":
			// Visible in the command line on purpose: a permission that sits in
			// the argv can be read in a process list and in a CI file.
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "%s: option %s requires an argument\n\n", name, a)
				usage(stderr, name)
				return 9
			}
			allow = append(allow, args[i+1])
			i++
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
		if script == "" && nodejs.IsTerminal(stdin) {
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
		Source:         source,
		Filename:       filename,
		NodeVersion:    nodejs.DefaultNodeVersion,
		ToolVersion:    nodejs.ToolVersion,
		Argv:           argv,
		Stdin:          stdin,
		Stdout:         stdout,
		Stderr:         stderr,
		AllowProcesses: allow,
		SelfName:       selfName,
	})
}

// printWrapper turns -p "<code>" into code that prints the value of the last
// expression, the way node -p does: the argument is a script, not an
// expression, so "1+1; 2+2" answers 4 and a declaration may come first.
// eval() in a function scope gives exactly that completion value and keeps
// its declarations out of the global object.
func printWrapper(code string) string {
	quoted, err := json.Marshal(code)
	if err != nil {
		quoted = []byte(`""`)
	}
	return `(function () {
  var v = eval(` + string(quoted) + `);
  if (typeof v === "string") { process.stdout.write(v + "\n"); return; }
  if (typeof v === "undefined") { process.stdout.write("undefined\n"); return; }
  try { process.stdout.write(JSON.stringify(v) + "\n"); }
  catch (e) { process.stdout.write(String(v) + "\n"); }
})();`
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
  -v, --version        print the version this runtime reports (process.version)
  -V, --kuhl-version   print this program's own version
  -h, --help           print this help
  --allow-process <n>  let scripts start the program <n> (path, name or *);
                       repeatable. Without it child_process loads but every
                       start is refused. Playwright needs the browser path.

The script runs as a CommonJS module: require(), module, exports, __filename
and __dirname are available. Without a script, %s reads the program from
stdin.

A second name: started as sqlite3, or with "sqlite3" as the first argument,
this program is the SQLite shell (database file, SQL and .commands, or stdin),
with the same command line as the sqlite3 program.
`, name, name)
}
