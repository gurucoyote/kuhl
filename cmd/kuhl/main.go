// Command node runs JavaScript files with goja and the Node.js compatibility
// modules in internal/nodejs. It is meant to be handed to an agent that expects
// kuhl: same flags for the common cases, same argv shape, same error codes.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"kuhl/internal/nodejs"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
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
			fmt.Println("v" + nodejs.DefaultNodeVersion)
			return 0
		case a == "-h" || a == "--help":
			usage(os.Stdout)
			return 0
		case a == "-e" || a == "--eval" || a == "-p" || a == "--print":
			if i+1 >= len(args) {
				fmt.Fprintf(os.Stderr, "kuhl: option %s requires an argument\n\n", a)
				usage(os.Stderr)
				return 9
			}
			source = args[i+1]
			haveCode = true
			printExpr = a == "-p" || a == "--print"
			filename = "[eval]"
			rest = args[i+2:]
			i = len(args)
		case strings.HasPrefix(a, "-") && a != "-":
			fmt.Fprintf(os.Stderr, "kuhl: bad option: %s\n\n", a)
			usage(os.Stderr)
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
		if script == "" && isTerminal(os.Stdin) {
			fmt.Fprintln(os.Stderr, "kuhl: no script given and stdin is a terminal")
			fmt.Fprintln(os.Stderr, "")
			usage(os.Stderr)
			return 9
		}
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintf(os.Stderr, "kuhl: reading stdin: %v\n", err)
			return 1
		}
		source = string(b)
		filename = "[stdin]"
		argv = append(argv, rest...)
	default:
		b, err := os.ReadFile(script)
		if err != nil {
			if os.IsNotExist(err) {
				fmt.Fprintf(os.Stderr, "kuhl: cannot find module '%s'\n", script)
			} else {
				fmt.Fprintf(os.Stderr, "kuhl: %v\n", err)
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

func usage(w io.Writer) {
	fmt.Fprint(w, `Usage: kuhl [options] [script.js] [arguments]

Options:
  -e, --eval <code>    evaluate the code and exit
  -p, --print <code>   evaluate the code, print the result, exit
  -v, --version        print the version this runtime reports
  -h, --help           print this help

The script runs as a CommonJS module: require(), module, exports, __filename
and __dirname are available. Without a script, kuhl reads the program from
stdin.
`)
}
