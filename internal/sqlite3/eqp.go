package sqlite3

import (
	"fmt"
	"io"
	"strings"
)

// dotEqp answers ".eqp": it switches automatic EXPLAIN QUERY PLAN on or off.
//
// Measured against 3.50.2 (docs/measurements.md):
//   - ".eqp on" prints "QUERY PLAN" and the plan as a tree before the rows of a
//     statement that returns columns; statements without columns (INSERT, DDL)
//     get no plan.
//   - a value that is not a boolean is answered with
//     `ERROR: Not a boolean value: "x". Assuming "no".` and switches off, exit 0.
//   - "full", "trace" and "trigger" are accepted there; this shell rejects them with
//     a line naming the supported values, because the bytecode dump is not
//     implemented (deviation, docs/design/sqlite3.md).
func (p *printer) dotEqp(args []string, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "Usage: .eqp off|on|trace|trigger|full")
		return 1
	}
	if on, ok := parseBool(args[0]); ok {
		p.o.eqp = on
		return 0
	}
	switch strings.ToLower(args[0]) {
	case "full", "trace", "trigger":
		fmt.Fprintf(stderr, ".eqp: %q is not supported by sqlite3 (supported: on, off)\n", args[0])
		return 2
	default:
		// The reference's own words; the statement stream continues.
		fmt.Fprintf(stderr, "ERROR: Not a boolean value: %q. Assuming \"no\".\n", args[0])
		p.o.eqp = false
		return 0
	}
}

// explainQueryPlan prints the plan of stmtSQL the way the reference draws it:
// a header line, then one line per plan row, indented by the parent chain, with
// "|--" for a row that has siblings below it and "`--" for the last one.
func (p *printer) explainQueryPlan(stmtSQL string, stderr io.Writer) {
	stmt, _, rc := p.e.prepare("EXPLAIN QUERY PLAN " + stmtSQL)
	if rc != resOK || stmt == 0 {
		// A statement SQLite cannot plan is left to the statement itself; the
		// real error belongs to the real statement.
		if stmt != 0 {
			p.e.finalize(stmt)
		}
		return
	}
	defer p.e.finalize(stmt)
	p.planTree(stmt)
}

// planTree draws the rows of a prepared EXPLAIN QUERY PLAN statement as the
// reference's tree. The statement is stepped to its end here.
func (p *printer) planTree(stmt uintptr) {
	type planRow struct {
		id, parent int
		detail     string
	}
	var rows []planRow
	for {
		rc := p.e.step(stmt)
		if rc != resRow {
			break
		}
		rawID, _, _ := p.e.column(stmt, 0)
		rawParent, _, _ := p.e.column(stmt, 1)
		rawDetail, _, _ := p.e.column(stmt, 3)
		rows = append(rows, planRow{
			id:     int(atoiBytes(rawID)),
			parent: int(atoiBytes(rawParent)),
			detail: string(cutNUL(rawDetail)),
		})
	}
	if len(rows) == 0 {
		return
	}

	p.w.WriteString("QUERY PLAN\n")
	var walk func(parent int, prefix string)
	walk = func(parent int, prefix string) {
		var kids []planRow
		for _, r := range rows {
			if r.parent == parent {
				kids = append(kids, r)
			}
		}
		for i, r := range kids {
			last := i == len(kids)-1
			connector := "|--"
			if last {
				connector = "`--"
			}
			p.w.WriteString(prefix)
			p.w.WriteString(connector)
			p.w.WriteString(r.detail)
			p.w.WriteString("\n")
			child := prefix + "|  "
			if last {
				child = prefix + "   "
			}
			walk(r.id, child)
		}
	}
	walk(0, "")
}

// atoiBytes reads a decimal number from a value column, 0 when it is not one.
func atoiBytes(b []byte) int {
	n := 0
	for _, c := range b {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	return n
}
