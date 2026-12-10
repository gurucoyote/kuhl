package sqlite3

import (
	"fmt"
	"io"
	"strings"
)

// dotDbToText answers ".dbtotxt": a hex dump of every page that the reference
// can read back with --hexdb. The format is taken from shell.c of SQLite
// 3.50.2 (shell_dbtotxt_command), not guessed:
//
//	| size N pagesize P filename NAME
//	| page P offset O
//	|  <off>: <16 hex byte pairs>   <16 visible characters>
//	| end NAME
//
// All-zero 16-byte lines are skipped, and a page label is written only before
// the first line that is not all zero. Visible is space to tilde except
// {, }, " and \. The name is the base name of the main database file; the
// reference reads it from "PRAGMA databases", which this engine answers with
// no rows, so the fallback "unk.db" is what both shells print.
func (p *printer) dotDbToText(stderr io.Writer) int {
	pageSize, ok := p.pragmaInt("page_size")
	if !ok || pageSize < 512 || pageSize > 65536 || pageSize&(pageSize-1) != 0 {
		return p.dbtotxtError(stderr)
	}
	pageCount, ok := p.pragmaInt("page_count")
	if !ok {
		return p.dbtotxtError(stderr)
	}
	if pageCount < 1 {
		return 1
	}

	name := "unk.db"
	if stmt, _, _ := p.e.prepare("PRAGMA databases"); stmt != 0 {
		if p.e.step(stmt) == resRow {
			if raw, _, isNull := p.e.column(stmt, 2); !isNull {
				if s := nameFromPath(string(cutNUL(raw))); s != "" {
					name = s
				}
			}
		}
		p.e.finalize(stmt)
	}

	fmt.Fprintf(p.w, "| size %d pagesize %d filename %s\n",
		int64(pageCount)*int64(pageSize), pageSize, name)

	stmt, _, _ := p.e.prepare("SELECT pgno, data FROM sqlite_dbpage ORDER BY pgno")
	if stmt == 0 {
		return p.dbtotxtError(stderr)
	}
	defer p.e.finalize(stmt)

	var rc int32
	for {
		rc = p.e.step(stmt)
		if rc == resDone {
			break
		}
		if rc != resRow {
			return p.dbtotxtError(stderr)
		}
		pgno := columnInt(p, stmt, 0)
		data, _, _ := p.e.column(stmt, 1)
		label := false
		for i := 0; i < pageSize; i += 16 {
			line := make([]byte, 16)
			copy(line, data[i:min(i+16, len(data))])
			if allZero(line) {
				continue
			}
			if !label {
				fmt.Fprintf(p.w, "| page %d offset %d\n", pgno, int64(pgno-1)*int64(pageSize))
				label = true
			}
			fmt.Fprintf(p.w, "|  %5d:", i)
			for _, b := range line {
				fmt.Fprintf(p.w, " %02x", b)
			}
			p.w.WriteString("   ")
			for _, b := range line {
				p.w.WriteByte(visibleByte(b))
			}
			p.w.WriteString("\n")
		}
	}
	fmt.Fprintf(p.w, "| end %s\n", name)
	return 0
}

func (p *printer) dbtotxtError(stderr io.Writer) int {
	if msg := p.e.errmsg(); msg != "" {
		fmt.Fprintf(stderr, "ERROR: %s\n", msg)
	}
	return 1
}

// pragmaInt runs one of the two pragmas the dump needs. Its single result row
// carries the value in column 0.
func (p *printer) pragmaInt(name string) (int, bool) {
	stmt, _, _ := p.e.prepare("PRAGMA " + name)
	if stmt == 0 {
		return 0, false
	}
	defer p.e.finalize(stmt)
	if p.e.step(stmt) != resRow {
		return 0, false
	}
	return columnInt(p, stmt, 0), true
}

func columnInt(p *printer, stmt uintptr, i int) int {
	raw, _, isNull := p.e.column(stmt, i)
	if isNull {
		return 0
	}
	n := 0
	for _, c := range raw {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func allZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}

// visibleByte is the reference's bShow table: printable ASCII except {, },
// quote and backslash; everything else is a dot.
func visibleByte(b byte) byte {
	if b >= ' ' && b <= '~' && b != '{' && b != '}' && b != '"' && b != '\\' {
		return b
	}
	return '.'
}

// nameFromPath returns the part after the last slash, as the reference does.
func nameFromPath(s string) string {
	if i := strings.LastIndexByte(s, '/'); i >= 0 {
		return s[i+1:]
	}
	return s
}
