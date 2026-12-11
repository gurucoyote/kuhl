package sqlite3

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"modernc.org/libc"
)

const supportedModes = "list, csv, tabs, line, column, table, box, markdown, json, quote, insert, html, ascii"
const supportedDots = ".parameter, .auth, .backup, .bail, .changes, .clone, .crlf, .databases, .dbconfig, .dbtotxt, .dump, .echo, .eqp, .exit, .explain, .filectrl, .fullschema, .headers, .help, .import, .indexes, .intck, .limit, .lint, .mode, .nullvalue, .once, .open, .output, .print, .quit, .read, .restore, .save, .schema, .separator, .show, .stats, .tables, .timeout, .timer, .trace, .version, .width"

const helpText = `Usage: sqlite3 [OPTIONS] FILENAME [SQL...]
FILENAME is the name of an SQLite database. A new database is created
if the file does not previously exist. Defaults to :memory:.

OPTIONS include:
   -ascii               set output mode to 'ascii'
   -bail                stop after hitting an error
   -box                 set output mode to 'box'
   -cmd COMMAND         run COMMAND before reading stdin
   -column              set output mode to 'column'
   -csv                 set output mode to 'csv'
   -echo                print inputs before execution
   -header              turn headers on
   -help                show this message
   -html                set output mode to 'html'
   -init FILENAME       read/process named file
   -json                set output mode to 'json'
   -line                set output mode to 'line'
   -list                set output mode to 'list'
   -markdown            set output mode to 'markdown'
   -newline SEP         set output row separator
   -noheader            turn headers off
   -nofollow            refuse to open symbolic links
   -nullvalue TEXT      text for NULL, default empty
   -quote               set output mode to 'quote'
   -readonly            open the database read-only
   -separator SEP       set output column separator
   -table               set output mode to 'table'
   -tabs                set output mode to 'tabs'
   -version             show the SQLite version

Dot commands: ` + supportedDots + `
Output modes: ` + supportedModes + `
`

// printer writes result rows and dot command answers.
type printer struct {
	w           *bufio.Writer
	stdout      io.Writer
	file        *os.File
	o           *options
	e           *engine
	cols        []string
	lineFirst   bool
	buf         [][]cell
	jsonOpen    bool
	oneShot     bool
	pendingOnce *os.File
	rowsDone    int
	// explainRender marks one statement that is drawn in explain form while
	// the mode stays what it was ("explain: auto").
	explainRender bool
	// The .trace state: out is nil while the trace is off, file is the one an
	// ".trace FILE" call opened, mask is the set of events asked for.
	traceOut      io.Writer
	traceFile     *os.File
	traceMask     uint32
	traceExpanded bool
	stmtStart     time.Time
}

// switchOutput points the printer at f, or back at stdout when f is nil.
func (p *printer) switchOutput(f *os.File) {
	p.w.Flush()
	if p.file != nil {
		p.file.Close()
		p.file = nil
	}
	if f == nil {
		p.w = bufio.NewWriter(p.stdout)
		return
	}
	p.file = f
	p.w = bufio.NewWriter(f)
}

// closeOutput flushes the last writer; Run calls it before returning.
func (p *printer) closeOutput() {
	if p.pendingOnce != nil {
		p.pendingOnce.Close()
		p.pendingOnce = nil
	}
	p.w.Flush()
	if p.file != nil {
		p.file.Close()
		p.file = nil
	}
	// A ".trace FILE" opens a second file; without this the handle outlives
	// the run, and on Windows the directory cannot be removed afterwards.
	p.traceCloseFile()
}

// parseLines feeds text line by line through the same path as stdin, so that
// a script file and a pipe behave identically.
func (p *printer) runScriptReader(r io.Reader, stderr io.Writer) int {
	br := bufio.NewReader(r)
	var buf strings.Builder
	startLine := 0
	lineNo := 0
	exit := 0

	for {
		line, err := br.ReadString('\n')
		if line != "" {
			lineNo++
			if p.o.echo {
				p.w.WriteString(line)
			}
		}
		text := strings.TrimRight(line, "\r\n")

		if buf.Len() == 0 {
			trimmed := strings.TrimSpace(text)
			switch {
			case trimmed == "":
				// nothing to do
			case strings.HasPrefix(trimmed, "."):
				code, stop := p.dot(trimmed, stderr)
				if stop {
					return code
				}
				if code != 0 {
					exit = code
					if p.o.bail {
						return exit
					}
				}
			default:
				startLine = lineNo
				buf.WriteString(text)
				buf.WriteString("\n")
			}
		} else {
			buf.WriteString(text)
			buf.WriteString("\n")
		}

		if buf.Len() > 0 && p.e.complete(buf.String()) {
			if p.pendingOnce != nil {
				p.switchOutput(p.pendingOnce)
				p.pendingOnce = nil
				p.oneShot = true
			}
			if code := p.runSQL(buf.String(), startLine, false, stderr); code != 0 {
				exit = code
				if p.o.bail {
					return exit
				}
			}
			buf.Reset()
		}
		if err != nil {
			break
		}
	}

	// A statement without its final semicolon still runs, as it does in the C
	// shell. A trailing comment leaves an empty statement and is harmless.
	if buf.Len() > 0 {
		if code := p.runSQL(buf.String(), startLine, false, stderr); code != 0 {
			exit = code
		}
	}
	return exit
}

// runScript is the -init path: the whole file, same rules as stdin.
func (p *printer) runScript(text string, stderr io.Writer) int {
	return p.runScriptReader(strings.NewReader(text), stderr)
}

// runLine handles one -cmd argument: a dot command or SQL.
func (p *printer) runLine(line string, lineNo int, stderr io.Writer) int {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, ".") {
		code, stop := p.dot(trimmed, stderr)
		if stop {
			return code
		}
		return 0
	}
	return p.runSQL(line, lineNo, false, stderr)
}

// runSQL prepares and runs every statement in sql. argv names the case where
// the SQL came from the command line: the C shell words its error differently
// there and returns the statement's result code instead of 1.
func (p *printer) runSQL(sql string, lineNo int, argv bool, stderr io.Writer) int {
	exit := 0
	for {
		if !argv {
			p.startTimer()
		}
		stmt, tail, rc := p.e.prepare(sql)
		if rc != resOK {
			p.report(stderr, argv, lineNo, "in prepare", p.e.errmsg(), 0)
			p.caret(stderr, sql)
			if argv {
				return int(rc)
			}
			return 1
		}
		if stmt == 0 {
			if strings.TrimSpace(tail) == "" {
				break
			}
			sql = tail
			continue
		}

		n := p.e.columnCount(stmt)
		stmtSQL := sql
		if tail != "" {
			stmtSQL = sql[:len(sql)-len(tail)]
		}
		// .eqp draws the plan of statements that return columns, like the
		// reference (INSERT and DDL get none).
		if p.o.eqp && n > 0 {
			p.explainQueryPlan(stmtSQL, stderr)
		}
		// Explain form applies to the whole mode, or in auto only to a
		// statement that starts with EXPLAIN; an EXPLAIN QUERY PLAN there is
		// drawn as the tree, not as its four columns (measured).
		p.explainRender = false
		planOnly := false
		switch {
		case p.o.mode == "explain":
			p.explainRender = true
		case p.o.explain == "auto" && startsWithExplain(stmtSQL):
			if startsWithExplainQueryPlan(stmtSQL) {
				planOnly = true
			} else {
				p.explainRender = true
			}
		}
		names := make([]string, n)
		for i := range names {
			names[i] = p.e.columnName(stmt, i)
		}
		held := p.e.bindNamed(stmt, p.o.params)
		if planOnly {
			p.planTree(stmt)
		}
		p.cols = names
		p.lineFirst = true
		headerDone := false

		for {
			rc = p.e.step(stmt)
			if rc == resRow {
				if planOnly {
					continue
				}
				if !headerDone {
					p.header()
					headerDone = true
				}
				cells := make([]cell, n)
				for i := range cells {
					raw, typ, isNull := p.e.column(stmt, i)
					c := cell{raw: raw, typ: typ, null: isNull}
					if isNull {
						c.disp = []byte(p.o.nullValue)
					} else {
						c.disp = cutNUL(raw)
					}
					cells[i] = c
				}
				p.row(cells)
				continue
			}
			if rc == resDone {
				break
			}
			msg := fmt.Sprintf("%s (%d)", p.e.errmsg(), rc)
			p.report(stderr, argv, lineNo, "stepping", msg, rc)
			if argv {
				exit = int(rc)
			} else {
				exit = 1
			}
			break
		}
		p.endStatement()
		p.e.finalize(stmt)
		for _, z := range held {
			libc.Xfree(p.e.tls, z)
		}
		if !argv {
			p.stopTimer()
		}

		if strings.TrimSpace(tail) == "" {
			break
		}
		sql = tail
		if exit != 0 && p.o.bail {
			return exit
		}
	}
	return exit
}

// cutNUL cuts a value where the C shell's printf %s would stop.
func cutNUL(b []byte) []byte {
	for i, c := range b {
		if c == 0 {
			return b[:i]
		}
	}
	return b
}

// caret points at the syntax error inside the statement, as the reference
// does below its "near ..." line.
func (p *printer) caret(stderr io.Writer, sql string) {
	off := int(p.e.errorOffset())
	if off < 0 || off > len(sql) {
		return
	}
	start := strings.LastIndexByte(sql[:off], '\n') + 1
	end := strings.IndexByte(sql[off:], '\n')
	var line string
	if end < 0 {
		line = sql[start:]
	} else {
		line = sql[start : off+end]
	}
	if strings.TrimSpace(line) == "" {
		return
	}
	fmt.Fprintf(stderr, "  %s\n", line)
	fmt.Fprintf(stderr, "  %s^--- error here\n", strings.Repeat(" ", off-start))
}

// report writes a statement error in the shape the C shell uses.
func (p *printer) report(stderr io.Writer, argv bool, lineNo int, phase, msg string, rc int32) {
	if argv {
		fmt.Fprintf(stderr, "Error: %s, %s\n", phase, msg)
		return
	}
	if phase == "in prepare" {
		fmt.Fprintf(stderr, "Parse error near line %d: %s\n", lineNo, msg)
		return
	}
	fmt.Fprintf(stderr, "Runtime error near line %d: %s\n", lineNo, msg)
}

// dot runs one dot command. stop reports that the program must end with code.
func (p *printer) dot(line string, stderr io.Writer) (code int, stop bool) {
	fields := splitArgs(line)
	name := strings.TrimPrefix(fields[0], ".")
	args := fields[1:]

	switch name {
	case "help":
		p.w.WriteString(helpText)
		return 0, false
	case "version":
		p.w.WriteString(version() + "\n")
		return 0, false
	case "quit", "exit":
		if len(args) > 0 {
			var c int
			fmt.Sscanf(args[0], "%d", &c)
			return c, true
		}
		return 0, true
	case "mode":
		return p.dotMode(args, stderr), false
	case "headers":
		return p.dotOnOff(args, "headers", stderr, func(on bool) { p.o.headers = on }), false
	case "echo":
		return p.dotOnOff(args, "echo", stderr, func(on bool) { p.o.echo = on }), false
	case "crlf":
		// Measured against 3.50.2 on Linux: .crlf never changes the separators
		// there, it only reports the flag on stderr ("crlf is OFF").
		fmt.Fprintln(stderr, "crlf is OFF")
		return 0, false
	case "bail":
		return p.dotOnOff(args, "bail", stderr, func(on bool) { p.o.bail = on }), false
	case "separator":
		if len(args) < 1 {
			fmt.Fprintln(stderr, "Usage: .separator COL ?ROW?")
			return 1, false
		}
		p.o.colSep = unescape(args[0])
		if len(args) > 1 {
			p.o.rowSep = unescape(args[1])
		}
		return 0, false
	case "nullvalue":
		if len(args) < 1 {
			fmt.Fprintln(stderr, "Usage: .nullvalue STRING")
			return 1, false
		}
		p.o.nullValue = unescape(args[0])
		return 0, false
	case "width":
		spec := make([]int, 0, len(args))
		for _, a := range args {
			n, err := strconv.Atoi(a)
			if err != nil {
				fmt.Fprintf(stderr, "Error: .width needs numbers, got %q\n", a)
				return 1, false
			}
			spec = append(spec, n)
		}
		p.o.widthSpec = spec
		return 0, false
	case "print":
		p.w.WriteString(strings.Join(args, " "))
		p.w.WriteString("\n")
		return 0, false
	case "output":
		if len(args) == 0 || args[0] == "stdout" || args[0] == "off" {
			p.switchOutput(nil)
			return 0, false
		}
		f, err := os.Create(args[0])
		if err != nil {
			fmt.Fprintf(stderr, "Error: cannot write %q: %v\n", args[0], err)
			return 1, false
		}
		p.switchOutput(f)
		return 0, false
	case "tables":
		return p.dotTables(args, stderr), false
	case "schema":
		return p.dotSchema(false, args, stderr), false
	case "fullschema":
		return p.dotSchema(true, args, stderr), false
	case "indexes":
		return p.dotIndexes(args, stderr), false
	case "intck":
		return p.dotIntck(args, stderr), false
	case "lint":
		return p.dotLint(args, stderr), false
	case "clone":
		return p.dotClone(args, stderr), false
	case "dbtotxt":
		return p.dotDbToText(stderr), false
	case "databases":
		return p.dotDatabases(stderr), false
	case "dbconfig":
		return p.dotDBConfig(args, stderr), false
	case "filectrl":
		return p.dotFileCtrl(args, stderr), false
	case "show":
		return p.dotShow(), false
	case "read":
		return p.dotRead(args, stderr), false
	case "import":
		return p.dotImport(args, stderr), false
	case "dump":
		return p.dotDump(args, stderr), false
	case "backup", "save":
		return p.dotBackup(args, stderr), false
	case "restore":
		return p.dotRestore(args, stderr), false
	case "open":
		return p.dotOpen(args, stderr), false
	case "changes":
		return p.dotOnOff(args, "changes", stderr, func(on bool) { p.o.changes = on }), false
	case "parameter", "param":
		return p.dotParameter(args, stderr), false
	case "timer":
		return p.dotOnOff(args, "timer", stderr, func(on bool) { p.o.timer = on }), false
	case "stats":
		return p.dotOnOff(args, "stats", stderr, func(on bool) { p.o.stats = on }), false
	case "limit":
		return p.dotLimit(args, stderr), false
	case "eqp":
		return p.dotEqp(args, stderr), false
	case "explain":
		return p.dotExplain(args, stderr), false
	case "auth":
		return p.dotAuth(args, stderr), false
	case "timeout":
		return p.dotTimeout(args, stderr), false
	case "trace":
		return p.dotTrace(args, stderr), false
	case "once":
		if len(args) == 0 {
			fmt.Fprintln(stderr, "Usage: .once FILE")
			return 1, false
		}
		f, err := os.Create(args[0])
		if err != nil {
			fmt.Fprintf(stderr, "Error: cannot write %q: %v\n", args[0], err)
			return 1, false
		}
		// .once applies to the next statement from a script or stdin, not to
		// -cmd statements (measured: golden case 037).
		p.pendingOnce = f
		return 0, false
	default:
		fmt.Fprintf(stderr, ".%s: not supported by sqlite3 (supported: %s)\n", name, supportedDots)
		return 2, true
	}
}

// dotMode sets the output mode and its defaults. A csv mode takes the column
// separator as its argument, insert mode the target table.
func (p *printer) dotMode(args []string, stderr io.Writer) int {
	if len(args) == 0 {
		p.w.WriteString(p.o.mode + "\n")
		return 0
	}
	mode := args[0]
	if !supportedMode(mode) {
		fmt.Fprintf(stderr, ".mode: unknown mode %q (supported: %s)\n", mode, supportedModes)
		return 1
	}
	rest := args[1:]
	switch mode {
	case "csv":
		// 3.50.2 ignores the separator argument of .mode csv (measured): the
		// output stays comma separated. Take it, do not act on it.
		if len(rest) > 1 {
			fmt.Fprintf(stderr, "extra argument: %q\n", rest[1])
			return 1
		}
	case "insert":
		if len(rest) > 1 {
			fmt.Fprintf(stderr, "extra argument: %q\n", rest[1])
			return 1
		}
	default:
		if len(rest) > 0 {
			fmt.Fprintf(stderr, ".mode: option %q is not supported by sqlite3\n", rest[0])
			return 1
		}
	}
	p.o.mode = mode
	applyModeDefaults(p.o)
	// Measured against 3.50.2: the .mode command switches headers on for
	// column mode, and the table-like modes start at a wrap of 60. The
	// command line flags -column and friends do neither (.show shows 0 and
	// headers off there).
	if mode == "column" {
		p.o.headers = true
	}
	switch mode {
	case "column", "table", "box", "markdown":
		p.o.wrap = 60
	}
	if mode == "csv" && len(rest) == 1 {
		// ignored, see above
	}
	if mode == "insert" && len(rest) == 1 {
		p.o.insertTable = rest[0]
	}
	return 0
}

// applyModeDefaults sets the separators a mode brings along, measured against
// 3.50.2: list, csv, tabs, quote and ascii switch them; the other modes leave
// whatever is set in place (a column mode after tabs keeps the tab). The -csv
// flag keeps LF, the .mode command takes CRLF (see parseOptions).
func applyModeDefaults(o *options) {
	switch o.mode {
	case "list":
		o.colSep, o.rowSep = "|", "\n"
	case "csv":
		o.colSep, o.rowSep = ",", "\r\n"
	case "tabs":
		o.colSep, o.rowSep = "	", "\n"
	case "quote":
		o.colSep, o.rowSep = ",", "\n"
	case "ascii":
		o.colSep, o.rowSep = "\x1f", "\x1e"
	}
}

// dotOnOff reads the on/off argument of a boolean dot command.
func (p *printer) dotOnOff(args []string, name string, stderr io.Writer, set func(bool)) int {
	if len(args) != 1 {
		fmt.Fprintf(stderr, "Usage: .%s on|off\n", name)
		return 1
	}
	switch strings.ToLower(args[0]) {
	case "on", "1", "yes", "true":
		set(true)
	case "off", "0", "no", "false":
		set(false)
	default:
		fmt.Fprintf(stderr, "Error: .%s needs on or off, got %q\n", name, args[0])
		return 1
	}
	return 0
}

// splitArgs splits a dot command line at spaces, honouring single and double
// quotes and a backslash escape, as the C shell's tokenizer does.
func splitArgs(line string) []string {
	var out []string
	var cur strings.Builder
	in := false
	quote := byte(0)
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
				continue
			}
			if c == '\\' && quote == '"' && i+1 < len(line) {
				i++
				cur.WriteByte(line[i])
				continue
			}
			cur.WriteByte(c)
		case c == '\'' || c == '"':
			quote = c
			in = true
		case c == ' ' || c == '\t':
			if in {
				out = append(out, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteByte(c)
			in = true
		}
	}
	if in {
		out = append(out, cur.String())
	}
	return out
}

// unescape turns the two-character forms \t, \n and \\ into their bytes, as
// the shell's .separator and .nullvalue do.
func unescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case 't':
				b.WriteByte('\t')
				i++
				continue
			case 'n':
				b.WriteByte('\n')
				i++
				continue
			case '\\':
				b.WriteByte('\\')
				i++
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// supportedMode tells whether the output mode exists in this build.
func supportedMode(mode string) bool {
	switch mode {
	case "list", "csv", "tabs", "line", "column", "table", "box", "markdown",
		"json", "quote", "insert", "html", "ascii":
		return true
	}
	return false
}

// osReadFile is os.ReadFile behind a variable, so the -init path can be
// exercised without the file system in tests.
var osReadFile = os.ReadFile
