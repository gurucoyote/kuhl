package sqlite3

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unsafe"

	"modernc.org/libc"
	sqlite "modernc.org/sqlite/lib"
)

// dotTrace answers ".trace ?OPTIONS? FILE|stdout|stderr|off".
//
// Measured against 3.50.2 (docs/measurements.md):
//   - a target names where the lines go: stdout, stderr, or a file, which is
//     created new on every call. The target stays until another one is given.
//   - the switches choose what is reported and are read fresh on every call:
//     --stmt (the default) the statement text, --profile the text and a
//     trailing " -- N ns", --row the text once per result row, --close the
//     line "-- closing database connection"; --expanded replaces bound
//     parameters with their values, --plain goes back to the unexpanded text.
//   - every line ends the statement text with a semicolon, here as in the
//     reference; statements of triggers appear as their "-- TRIGGER x" text.
//   - ".trace" without arguments reinstates the default mask, so an earlier
//     --profile is forgotten; the target survives.
//   - "off" switches the trace off and closes the file.
//   - an unknown switch prints `Unknown option "--x" on ".trace"` on stderr
//     and exits 1. A file that cannot be opened prints `Error: cannot open
//     "x"`, leaves the trace alone and exits 0.
//   - ".open" starts a new connection without a trace, as with .auth.
func (p *printer) dotTrace(args []string, stderr io.Writer) int {
	var mask uint32
	for _, a := range args {
		switch {
		case strings.HasPrefix(a, "--"):
			switch a {
			case "--expanded":
				p.traceExpanded = true
			case "--plain":
				p.traceExpanded = false
			case "--stmt":
				mask |= sqlite.SQLITE_TRACE_STMT
			case "--profile":
				mask |= sqlite.SQLITE_TRACE_PROFILE
			case "--row":
				mask |= sqlite.SQLITE_TRACE_ROW
			case "--close":
				mask |= sqlite.SQLITE_TRACE_CLOSE
			default:
				fmt.Fprintf(stderr, "Unknown option %q on \".trace\"\n", a)
				return 1
			}
		case a == "off":
			p.traceStop()
			return 0
		case a == "stdout":
			p.traceUse(p.stdout)
		case a == "stderr":
			p.traceUse(stderr)
		default:
			f, err := os.Create(a)
			if err != nil {
				fmt.Fprintf(stderr, "Error: cannot open %q\n", a)
				return 0
			}
			p.traceUse(f)
			p.traceFile = f
		}
	}
	if mask == 0 {
		mask = sqlite.SQLITE_TRACE_STMT
	}
	p.traceMask = mask
	p.installTrace(mask)
	return 0
}

// traceUse points the trace at w; a file opened by an earlier call is closed.
func (p *printer) traceUse(w io.Writer) {
	p.traceCloseFile()
	p.traceOut = w
}

// traceCloseFile closes the file a ".trace FILE" call opened, if any.
func (p *printer) traceCloseFile() {
	if p.traceFile != nil {
		p.traceFile.Close()
		p.traceFile = nil
	}
}

// traceStop detaches the callback and forgets the target.
func (p *printer) traceStop() {
	if p.e != nil && p.e.db != 0 {
		sqlite.Xsqlite3_trace_v2(p.e.tls, p.e.db, 0, 0, 0)
	}
	p.traceReset()
}

// traceReset forgets the target without touching the connection. ".open" uses
// it after the old connection is closed, because that close still reports its
// --close line.
func (p *printer) traceReset() {
	p.traceMask = 0
	p.traceOut = nil
	p.traceCloseFile()
}

// installTrace installs the callback for mask. Without a target nothing is
// installed; the reference then traces into nothing as well.
func (p *printer) installTrace(mask uint32) {
	if p.e == nil || p.e.db == 0 || p.traceOut == nil {
		return
	}
	hookSet(p.e.db, p)
	sqlite.Xsqlite3_trace_v2(p.e.tls, p.e.db, mask, funcPointer(traceTrampoline), p.e.db)
}

// traceTrampoline is the trace_v2 callback. pArg is the database handle the
// callback was installed with.
func traceTrampoline(tls *libc.TLS, mask uint32, db, pStmt, x uintptr) int32 {
	p := hookGet(db)
	if p == nil || p.traceOut == nil {
		return 0
	}
	switch mask {
	case uint32(sqlite.SQLITE_TRACE_STMT):
		p.traceStatement(tls, pStmt, x, "")
	case uint32(sqlite.SQLITE_TRACE_ROW):
		p.traceStatement(tls, pStmt, 0, "")
	case uint32(sqlite.SQLITE_TRACE_PROFILE):
		// X points at the statement's run time in nanoseconds. It is copied
		// with memcpy instead of dereferenced through a uintptr, which vet
		// refuses, and which the generated code only gets away with because
		// it is not vetted as one package.
		var ns int64
		if x != 0 {
			libc.Xmemcpy(tls, uintptr(unsafe.Pointer(&ns)), x, 8)
		}
		p.traceStatement(tls, pStmt, 0, " -- "+strconv.FormatInt(ns, 10)+" ns")
	case uint32(sqlite.SQLITE_TRACE_CLOSE):
		p.traceLine("-- closing database connection\n")
	}
	return 0
}

// traceStatement writes one line with the statement text and suffix appended.
// A statement without text - SQLite runs statements of its own while a DDL
// statement executes, and those have none - is skipped, as the reference does.
func (p *printer) traceStatement(tls *libc.TLS, pStmt, x uintptr, suffix string) {
	s := p.traceSQLText(tls, pStmt, x)
	if s == "" {
		return
	}
	if !strings.HasSuffix(s, ";") {
		s += ";"
	}
	p.traceLine(s + suffix + "\n")
}

// traceSQLText returns the text one trace line reports. For a statement event
// the engine hands the text along; everywhere else it is read from the
// statement, expanded when --expanded is set.
func (p *printer) traceSQLText(tls *libc.TLS, pStmt, x uintptr) string {
	if p.traceExpanded && pStmt != 0 {
		if z := sqlite.Xsqlite3_expanded_sql(tls, pStmt); z != 0 {
			s := libc.GoString(z)
			sqlite.Xsqlite3_free(tls, z)
			return s
		}
	}
	if x != 0 {
		return libc.GoString(x)
	}
	if pStmt != 0 {
		if z := sqlite.Xsqlite3_sql(tls, pStmt); z != 0 {
			return libc.GoString(z)
		}
	}
	return ""
}

// traceLine writes one trace line. The statement output is flushed first, so
// that lines and rows keep the order of the reference even when the two go to
// different files or when one of them is buffered.
func (p *printer) traceLine(s string) {
	if p.traceOut == nil {
		return
	}
	p.w.Flush()
	io.WriteString(p.traceOut, s)
}
