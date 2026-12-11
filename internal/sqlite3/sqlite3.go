package sqlite3

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

// options are the command line settings of one invocation. They start at the
// values the C shell uses, so an empty argument list behaves like "sqlite3".
type options struct {
	dbName      string
	mode        string
	headers     bool
	nullValue   string
	colSep      string
	rowSep      string
	bail        bool
	echo        bool
	readOnly    bool
	noFollow    bool
	cmds        []string
	initFile    string
	sql         []string
	wantVersion bool
	widthSpec   []int
	insertTable string
	stats       bool
	timer       bool
	eqp         bool
	changes     bool
	// explain is the reference's "explain" setting: "" (off), "on" (the mode
	// is explain) or "auto" (statements that start with EXPLAIN are shown in
	// explain form). "on" is carried by mode alone.
	explain string
	// auth is ".auth ON": the authorizer callback is installed on this
	// connection and prints one line per decision.
	auth bool
	// wrap and wordwrap are the table-like modes' line-wrapping settings that
	// .show reports. The .mode command sets a wrap of 60, the command line
	// flags leave 0; the settings are not applied to the rendered widths.
	wrap     int
	wordwrap bool
	params   map[string]string
}

func defaultOptions() *options {
	return &options{
		dbName: ":memory:",
		mode:   "list",
		// The C shell starts in auto (measured: a bare ".show" prints
		// "explain: auto"), so a plain "EXPLAIN ..." is drawn in explain form.
		explain:     "auto",
		colSep:      "|",
		rowSep:      "\n",
		nullValue:   "",
		insertTable: "table",
		params:      map[string]string{},
	}
}

// flagList is what an unknown option prints. The C shell leaves the agent with
// "unknown option", which is not enough to recover; ours names the flags.
const flagList = "-ascii -bail -batch -box -cmd -column -csv -echo -header -help " +
	"-html -init -interactive -json -line -list -markdown -newline -noheader " +
	"-nofollow -nullvalue -quote -readonly -separator -table -tabs -version"

// parseOptions reads the arguments up to the database name. Everything after
// the name is SQL, joined with spaces like the C shell does.
func parseOptions(args []string) (*options, int, string) {
	o := defaultOptions()
	var positional []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			positional = append(positional, args[i:]...)
			break
		}
		next := func() (string, bool) {
			if i+1 >= len(args) {
				return "", false
			}
			i++
			return args[i], true
		}
		switch a {
		case "-help", "--help":
			return nil, 0, "help"
		case "-version", "--version":
			o.wantVersion = true
		case "-bail":
			o.bail = true
		case "-echo":
			o.echo = true
		case "-readonly":
			o.readOnly = true
		case "-nofollow":
			o.noFollow = true
		case "-header":
			o.headers = true
		case "-noheader":
			o.headers = false
		case "-newline":
			s, ok := next()
			if !ok {
				return nil, 2, "-newline needs a SEP argument"
			}
			o.rowSep = s
		case "-separator":
			s, ok := next()
			if !ok {
				return nil, 2, "-separator needs a SEP argument"
			}
			o.colSep = s
		case "-nullvalue":
			s, ok := next()
			if !ok {
				return nil, 2, "-nullvalue needs a TEXT argument"
			}
			o.nullValue = s
		case "-cmd":
			s, ok := next()
			if !ok {
				return nil, 2, "-cmd needs a COMMAND argument"
			}
			o.cmds = append(o.cmds, s)
		case "-init":
			s, ok := next()
			if !ok {
				return nil, 2, "-init needs a FILENAME argument"
			}
			o.initFile = s
		case "-list", "-csv", "-tabs", "-line", "-column", "-box", "-table",
			"-markdown", "-quote", "-html", "-ascii", "-json":
			o.mode = strings.TrimPrefix(a, "-")
			applyModeDefaults(o)
			if o.mode == "csv" {
				// The -csv flag keeps LF; .mode csv switches to CRLF
				// (measured against 3.50.2).
				o.rowSep = "\n"
			}
		case "-batch", "-interactive":
			// Both are accepted and change nothing: stdin is read the same way
			// whether or not a terminal is attached, because this shell never
			// answers prompts.
		default:
			return nil, 2, "unknown option: " + a + "\nsupported options: " + flagList
		}
	}

	if len(positional) > 0 {
		o.dbName = positional[0]
		o.sql = positional[1:]
	}
	return o, 0, ""
}

// Run executes one sqlite3 invocation and returns the process exit status:
// 0 on success, SQLite's own result code for a failed statement given on the
// command line, 1 for a failed statement read from stdin (the C shell does the
// same), 2 for a rejected call.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	o, code, msg := parseOptions(args)
	if o == nil {
		if msg == "help" {
			fmt.Fprint(stdout, helpText)
			return 0
		}
		fmt.Fprintln(stderr, "sqlite3: "+msg)
		return code
	}
	if o.wantVersion {
		fmt.Fprintln(stdout, version())
		return 0
	}
	if !supportedMode(o.mode) {
		fmt.Fprintf(stderr, "sqlite3: output mode %q is not implemented yet (supported: %s)\n", o.mode, supportedModes)
		return 1
	}

	e, _, openMsg := openEngine(o.dbName, o.readOnly, o.noFollow)
	if e == nil {
		// The C shell reports an open failure as 1, not as SQLite's 14
		// (measured against 3.50.2, see docs/measurements.md).
		fmt.Fprintf(stderr, "Error: unable to open database %q: %s\n", o.dbName, openMsg)
		return 1
	}
	out := bufio.NewWriter(stdout)
	defer out.Flush()
	p := &printer{w: out, stdout: stdout, o: o, e: e}
	defer p.closeOutput()
	// Close whatever connection is current at the end: .open replaces p.e and
	// closes the old one, so closing the engine opened above would leave the
	// replacement's handle (and a trace file) open - on Windows the file then
	// stays locked and the test's temp dir cannot be removed.
	defer func() { p.e.close() }()

	for _, c := range o.cmds {
		if code := p.runLine(c, 0, stderr); code != 0 {
			return code
		}
	}
	if o.initFile != "" {
		data, err := osReadFile(o.initFile)
		if err != nil {
			fmt.Fprintf(stderr, "Error: cannot open %q: %v\n", o.initFile, err)
			return 1
		}
		if code := p.runScript(string(data), stderr); code != 0 && o.bail {
			return code
		}
	}

	if len(o.sql) > 0 {
		// Leading dot commands are executed one argument at a time; the rest
		// is SQL, joined like the C shell does.
		i := 0
		last := 0
		for ; i < len(o.sql); i++ {
			arg := strings.TrimSpace(o.sql[i])
			if !strings.HasPrefix(arg, ".") {
				break
			}
			code, stop := p.dot(arg, stderr)
			if stop {
				return code
			}
			if code != 0 {
				last = code
				if o.bail {
					return code
				}
			}
		}
		if i < len(o.sql) {
			sql := strings.Join(o.sql[i:], " ")
			if o.echo {
				p.w.WriteString(sql + "\n")
			}
			return p.runSQL(sql, 0, true, stderr)
		}
		return last
	}
	return p.runScriptReader(stdin, stderr)
}
