package sqlite3

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	sqlite "modernc.org/sqlite/lib"
)

// sqliteLimit is one row of ".limit": the name the shell prints and the
// SQLITE_LIMIT_* id behind it. The order is SQLite's own id order, which is the
// order the C shell prints (measured against 3.50.2, docs/measurements.md).
//
// The last three exist because this engine is 3.54.1 and not the 3.50.2 the
// reference shell was built from; a shell of 3.54 would list them too. Hiding
// them would make ".limit parser_depth" answer "unknown limit" while the engine
// enforces that limit.
type sqliteLimit struct {
	name string
	id   int32
}

var sqliteLimits = []sqliteLimit{
	{"length", sqlite.SQLITE_LIMIT_LENGTH},
	{"sql_length", sqlite.SQLITE_LIMIT_SQL_LENGTH},
	{"column", sqlite.SQLITE_LIMIT_COLUMN},
	{"expr_depth", sqlite.SQLITE_LIMIT_EXPR_DEPTH},
	{"compound_select", sqlite.SQLITE_LIMIT_COMPOUND_SELECT},
	{"vdbe_op", sqlite.SQLITE_LIMIT_VDBE_OP},
	{"function_arg", sqlite.SQLITE_LIMIT_FUNCTION_ARG},
	{"attached", sqlite.SQLITE_LIMIT_ATTACHED},
	{"like_pattern_length", sqlite.SQLITE_LIMIT_LIKE_PATTERN_LENGTH},
	{"variable_number", sqlite.SQLITE_LIMIT_VARIABLE_NUMBER},
	{"trigger_depth", sqlite.SQLITE_LIMIT_TRIGGER_DEPTH},
	{"worker_threads", sqlite.SQLITE_LIMIT_WORKER_THREADS},
	{"parser_depth", sqlite.SQLITE_LIMIT_PARSER_DEPTH},
	{"schema", sqlite.SQLITE_LIMIT_SCHEMA},
	{"trigger_steps", sqlite.SQLITE_LIMIT_TRIGGER_STEPS},
}

// limitNameWidth is the name column of ".limit": the longest name plus one
// space, which is what the reference prints (measured: 14 spaces before
// "column", golden case 064).
var limitNameWidth = func() int {
	w := 0
	for _, l := range sqliteLimits {
		if len(l.name) > w {
			w = len(l.name)
		}
	}
	return w + 1
}()

// dotLimit answers ".limit": no arguments lists every limit, a name prints one,
// a name and a value sets one and prints the value the engine settled on (the
// reference clamps, e.g. ".limit length 5" answers 30).
func (p *printer) dotLimit(args []string, stderr io.Writer) int {
	if len(args) == 0 {
		for _, l := range sqliteLimits {
			p.printLimit(l, p.e.limit(l.id, -1))
		}
		return 0
	}
	lim, ok := findLimit(args[0])
	if !ok {
		fmt.Fprintf(stderr, "unknown limit: %q\n", args[0])
		// The reference names ".limits" here; it is what a user reads, so the
		// text stays as it was measured (golden case 064).
		fmt.Fprintln(stderr, `enter ".limits" with no arguments for a list.`)
		return 1
	}
	switch len(args) {
	case 1:
		p.printLimit(lim, p.e.limit(lim.id, -1))
		return 0
	case 2:
		// Xsqlite3_limit answers the value it held before a change, so the row
		// is re-read: the reference shows what the engine settled on after
		// clamping (".limit length 5" answers 30, golden case 065).
		p.e.limit(lim.id, int32(atoiC(args[1])))
		p.printLimit(lim, p.e.limit(lim.id, -1))
		return 0
	default:
		fmt.Fprintln(stderr, "Usage: .limit NAME ?NEW-VALUE?")
		return 1
	}
}

// printLimit writes one "name value" row. It ignores the output mode: the
// reference pads the name to one column in every mode (measured).
func (p *printer) printLimit(l sqliteLimit, v int32) {
	fmt.Fprintf(p.w, "%*s %d\n", limitNameWidth, l.name, v)
}

// findLimit matches the name the way the reference does: case-insensitive, and
// the full name is required (".limit len" is unknown).
func findLimit(name string) (sqliteLimit, bool) {
	for _, l := range sqliteLimits {
		if strings.EqualFold(l.name, name) {
			return l, true
		}
	}
	return sqliteLimit{}, false
}

// dotTimeout answers ".timeout MS": it only sets the busy timeout. The reference
// prints nothing, and a missing or unparsable value is 0 (atoi), so a bare
// ".timeout" is a no-op (golden case 065).
func (p *printer) dotTimeout(args []string, stderr io.Writer) int {
	_ = stderr
	if len(args) == 0 {
		return 0
	}
	p.e.busyTimeout(int32(atoiC(args[0])))
	return 0
}

// atoiC reads a number the way C's atoi does: leading space allowed, no digits
// means 0, everything after the digits is ignored.
func atoiC(s string) int {
	s = strings.TrimLeft(s, " \t")
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == start {
		return 0
	}
	n, err := strconv.Atoi(s[:i])
	if err != nil {
		return 0
	}
	return n
}
