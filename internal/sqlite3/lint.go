package sqlite3

import (
	"fmt"
	"io"
	"strings"
)

// dotIntck answers ".intck STEPS_PER_UNLOCK": it runs PRAGMA integrity_check
// and reports how many steps the check took and how many error rows it found,
// like the reference ("18 steps, 0 errors").
//
// The step count is the engine's, not a constant: both shells walk the check
// row by row, so the number follows the file. That is why the golden case for
// ".intck" is recorded from the reference and may need its number adjusted when
// the engine moves (docs/measurements.md).
func (p *printer) dotIntck(args []string, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "Usage: .intck STEPS_PER_UNLOCK")
		return 1
	}
	steps, ok := atoiStrict(args[0])
	if !ok || steps <= 0 {
		fmt.Fprintln(stderr, "Usage: .intck STEPS_PER_UNLOCK")
		return 1
	}

	stmt, _, rc := p.e.prepare("PRAGMA integrity_check")
	if stmt == 0 {
		fmt.Fprintf(stderr, "Error: %s\n", p.e.errmsg())
		return int(rc & 0xff)
	}
	defer p.e.finalize(stmt)

	count := 0
	errs := 0
	for {
		count++
		rc := p.e.step(stmt)
		if rc == resDone {
			break
		}
		if rc != resRow {
			fmt.Fprintf(stderr, "Error: %s\n", p.e.errmsg())
			return int(rc & 0xff)
		}
		raw, _, _ := p.e.column(stmt, 0)
		if line := string(cutNUL(raw)); line != "ok" {
			errs++
			p.w.WriteString(line + "\n")
		}
	}
	fmt.Fprintf(p.w, "%d steps, %d errors\n", count, errs)
	return 0
}

// dotLint answers ".lint SUB-COMMAND": the reference knows one sub-command,
// "fkey-indexes", which names the indexes a foreign key needs but has not.
func (p *printer) dotLint(args []string, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "Usage lint sub-command ?switches...?")
		fmt.Fprintln(stderr, "Where sub-commands are:")
		fmt.Fprintln(stderr, "    fkey-indexes")
		return 0
	}
	switch args[0] {
	case "fkey-indexes":
		return p.lintFkeyIndexes(stderr)
	default:
		fmt.Fprintf(stderr, "Unknown lint sub-command %q\n", args[0])
		return 1
	}
}

// lintFkeyIndexes prints one CREATE INDEX line per foreign key whose columns are
// not the leftmost columns of any index, in the reference's shape:
//
//	CREATE INDEX 'c_x_y' ON 'c'('x', 'y'); --> p(a,b)
func (p *printer) lintFkeyIndexes(stderr io.Writer) int {
	tableRows, err := p.queryStrings("SELECT name FROM main.sqlite_schema " +
		"WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY rowid")
	if err != nil {
		fmt.Fprintf(stderr, ".lint: %v\n", err)
		return 1
	}
	for _, row := range tableRows {
		table := row[0]
		fks, msg, rc := p.foreignKeys(table)
		if rc != resOK {
			fmt.Fprintf(stderr, ".lint %s: %s\n", table, msg)
			return 1
		}
		indexed, msg, rc := p.indexPrefixes(table)
		if rc != resOK {
			fmt.Fprintf(stderr, ".lint %s: %s\n", table, msg)
			return 1
		}
		for _, fk := range fks {
			if covered(fk.cols, indexed) {
				continue
			}
			name := table + "_" + strings.Join(fk.cols, "_")
			fmt.Fprintf(p.w, "CREATE INDEX '%s' ON '%s'('%s'); --> %s(%s)\n",
				name, table, strings.Join(fk.cols, "', '"), fk.parent,
				strings.Join(fk.parentCols, ","))
		}
	}
	return 0
}

// fk is one foreign key: the child columns and the parent table with its columns.
type fk struct {
	cols       []string
	parent     string
	parentCols []string
}

// foreignKeys reads PRAGMA foreign_key_list for one table. The pragma returns
// one row per column of the key; the id groups the columns and seq orders them.
func (p *printer) foreignKeys(table string) ([]fk, string, int32) {
	stmt, _, rc := p.e.prepare("PRAGMA foreign_key_list(" + quoteIdent(table) + ")")
	if stmt == 0 {
		return nil, p.e.errmsg(), rc
	}
	defer p.e.finalize(stmt)

	type row struct {
		id, seq  int
		parent   string
		from, to string
	}
	var rows []row
	for p.e.step(stmt) == resRow {
		idRaw, _, _ := p.e.column(stmt, 0)
		seqRaw, _, _ := p.e.column(stmt, 1)
		parentRaw, _, _ := p.e.column(stmt, 2)
		fromRaw, _, _ := p.e.column(stmt, 3)
		toRaw, _, _ := p.e.column(stmt, 4)
		rows = append(rows, row{
			id:     int(atoiBytes(idRaw)),
			seq:    int(atoiBytes(seqRaw)),
			parent: string(cutNUL(parentRaw)),
			from:   string(cutNUL(fromRaw)),
			to:     string(cutNUL(toRaw)),
		})
	}
	// The pragma gives the columns of one key in seq order, so a pass over ids
	// in order of first appearance is enough.
	var out []fk
	seen := map[int]bool{}
	for _, r := range rows {
		if seen[r.id] {
			continue
		}
		seen[r.id] = true
		var item fk
		item.parent = r.parent
		for _, q := range rows {
			if q.id != r.id {
				continue
			}
			item.cols = append(item.cols, q.from)
			item.parentCols = append(item.parentCols, q.to)
		}
		out = append(out, item)
	}
	return out, "", resOK
}

// indexPrefixes returns the leftmost column list of every index of the table.
func (p *printer) indexPrefixes(table string) ([][]string, string, int32) {
	nameRows, err := p.queryStrings("SELECT name FROM pragma_index_list(" + quoteText(table) + ")")
	if err != nil {
		return nil, err.Error(), resOK
	}
	var out [][]string
	for _, nr := range nameRows {
		colRows, err := p.queryStrings("SELECT name FROM pragma_index_info(" + quoteText(nr[0]) + ")")
		if err != nil {
			return nil, err.Error(), resOK
		}
		var cols []string
		for _, cr := range colRows {
			cols = append(cols, cr[0])
		}
		out = append(out, cols)
	}
	return out, "", resOK
}

// covered says whether some index starts with exactly the foreign key columns.
func covered(cols []string, indexes [][]string) bool {
	for _, idx := range indexes {
		if len(idx) < len(cols) {
			continue
		}
		match := true
		for i, c := range cols {
			if idx[i] != c {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
