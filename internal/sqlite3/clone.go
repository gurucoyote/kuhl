package sqlite3

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// dotClone answers ".clone FILENAME": it copies schema and rows into a new
// database file and prints one "<name>... done" line per schema object, in
// schema order, like the reference (measured, docs/measurements.md).
//
// The engine's library does not export sqlite3_backup_init, so the copy runs
// through ATTACH: tables are created in the attached schema and their rows are
// copied right after, then indexes, views and triggers follow, so a trigger
// never fires on the copied rows.
func (p *printer) dotClone(args []string, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "Usage: .clone FILENAME")
		return 1
	}
	target := args[0]
	if _, err := os.Stat(target); err == nil {
		fmt.Fprintf(stderr, "File %q already exists.\n", target)
		return 0
	}

	if msg, rc := p.run(`ATTACH DATABASE ` + quoteText(target) + ` AS srcclone`); rc != resOK {
		fmt.Fprintf(stderr, "Cannot create output database: %s\n", msg)
		return 0
	}
	defer func() {
		if msg, rc := p.run("DETACH DATABASE srcclone"); rc != resOK {
			fmt.Fprintf(stderr, ".clone: cannot detach: %s\n", msg)
		}
	}()

	type object struct{ kind, name, sql string }
	var objects []object
	stmt, _, rc := p.e.prepare(`SELECT type, name, sql FROM main.sqlite_schema ` +
		`WHERE sql IS NOT NULL AND name NOT LIKE 'sqlite_%' ORDER BY rowid`)
	if rc != resOK {
		fmt.Fprintf(stderr, ".clone: cannot read the schema: %s\n", p.e.errmsg())
		return 1
	}
	for p.e.step(stmt) == resRow {
		rawKind, _, _ := p.e.column(stmt, 0)
		rawName, _, _ := p.e.column(stmt, 1)
		rawSQL, _, _ := p.e.column(stmt, 2)
		kind := string(cutNUL(rawKind))
		name := string(cutNUL(rawName))
		sql := string(cutNUL(rawSQL))
		objects = append(objects, object{kind, name, sql})
	}
	p.e.finalize(stmt)

	for pass := 0; pass < 2; pass++ {
		for _, o := range objects {
			isTable := o.kind == "table"
			if (pass == 0) != isTable {
				continue
			}
			if msg, rc := p.run(qualify(o.sql, o.name)); rc != resOK {
				fmt.Fprintf(stderr, ".clone %s: %s\n", o.name, msg)
				return 1
			}
			if isTable {
				copySQL := "INSERT INTO srcclone." + quoteIdent(o.name) +
					" SELECT * FROM main." + quoteIdent(o.name)
				if msg, rc := p.run(copySQL); rc != resOK {
					fmt.Fprintf(stderr, ".clone %s: %s\n", o.name, msg)
					return 1
				}
			}
			fmt.Fprintf(p.w, "%s... done\n", o.name)
		}
	}
	return 0
}

// run executes one statement and returns the engine's message with its code.
func (p *printer) run(sql string) (string, int32) {
	stmt, _, rc := p.e.prepare(sql)
	if stmt == 0 {
		return p.e.errmsg(), rc
	}
	for {
		rc = p.e.step(stmt)
		if rc != resRow {
			break
		}
	}
	msg := ""
	if rc != resDone && rc != resOK {
		msg = p.e.errmsg()
	}
	p.e.finalize(stmt)
	if rc == resDone || rc == resOK {
		rc = resOK
	}
	return msg, rc
}

// qualify points a CREATE statement at the attached schema by putting
// "srcclone." in front of the object name.
func qualify(sql, name string) string {
	i := strings.Index(sql, name)
	if i < 0 {
		return sql
	}
	return sql[:i] + "srcclone." + sql[i:]
}

// quoteIdent puts a name in double quotes, doubling embedded ones.
func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// quoteText puts a value in single quotes.
func quoteText(s string) string {
	return `'` + strings.ReplaceAll(s, `'`, `''`) + `'`
}
