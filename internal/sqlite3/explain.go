package sqlite3

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// explainWidths are the column widths of the reference's explain mode,
// measured against 3.50.2 (docs/measurements.md): every result set is drawn
// with these widths, whatever the column names and values are, and a result
// set with more than eight columns loses all columns after the eighth.
var explainWidths = []int{4, 13, 4, 4, 4, 13, 2, 13}

// dotExplain answers ".explain ?on|off|auto?".
//
// Measured against 3.50.2 (docs/measurements.md):
//   - without an argument it means "on"; "on", "yes" and "1" switch the output
//     mode to explain, "off", "no" and "0" leave explain mode for list mode
//     but keep any other mode (a csv mode stays csv).
//   - "auto" is recognised in lower case only. It leaves the current mode
//     alone; statements that start with EXPLAIN are drawn in explain form, and
//     an EXPLAIN QUERY PLAN statement is drawn as the plan tree.
//   - any other word is answered with the reference's own line, switches
//     explain off and leaves the mode alone.
//   - the shell starts in auto, so a bare "EXPLAIN ..." already prints the
//     bytecode table.
func (p *printer) dotExplain(args []string, stderr io.Writer) int {
	v := "on"
	if len(args) > 0 {
		v = args[0]
	}
	if v == "auto" {
		p.o.explain = "auto"
		if p.o.mode == "explain" {
			p.o.mode = "list"
		}
		return 0
	}
	if on, ok := parseBool(v); ok {
		p.o.explain = ""
		if on {
			p.o.mode = "explain"
		} else if p.o.mode == "explain" {
			p.o.mode = "list"
		}
		return 0
	}
	fmt.Fprintf(stderr, "ERROR: Not a boolean value: %q. Assuming \"no\".\n", v)
	p.o.explain = ""
	if p.o.mode == "explain" {
		p.o.mode = "list"
	}
	return 0
}

// explainMode reports whether the current statement is drawn in explain form,
// either because the mode is explain or because auto picked it out.
func (p *printer) explainMode() bool {
	return p.explainRender || p.o.mode == "explain"
}

// flushExplain prints one buffered result set the way the reference draws it:
// a header line with the names cut to the fixed widths, a rule of dashes, and
// one line per row. Values are never cut or wrapped, and the last column of a
// row carries no padding.
func (p *printer) flushExplain() {
	if len(p.buf) == 0 {
		return
	}
	n := len(p.cols)
	if n > len(explainWidths) {
		n = len(explainWidths)
	}
	width := explainWidths[:n]
	for i := 0; i < n; i++ {
		name := cutRunes(p.cols[i], width[i])
		p.w.WriteString(name)
		if pad := width[i] - runeLenS(name); pad > 0 {
			p.w.WriteString(strings.Repeat(" ", pad))
		}
		if i < n-1 {
			p.w.WriteString("  ")
		}
	}
	p.w.WriteString("\n")
	for i := 0; i < n; i++ {
		p.w.WriteString(strings.Repeat("-", width[i]))
		if i < n-1 {
			p.w.WriteString("  ")
		}
	}
	p.w.WriteString("\n")
	for _, cells := range p.buf {
		for i := 0; i < n; i++ {
			var v []byte
			if i < len(cells) {
				v = cells[i].disp
			}
			p.w.Write(v)
			if i < n-1 {
				// The reference pads to the width plus the two spaces
				// between columns; a value longer than its width keeps at
				// least one space, so columns never touch.
				pad := width[i] - runeLen(v) + 2
				if pad < 1 {
					pad = 1
				}
				p.w.WriteString(strings.Repeat(" ", pad))
			}
		}
		p.w.WriteString("\n")
	}
}

// cutRunes cuts s to at most w runes. Header names in explain mode are cut,
// values are not.
func cutRunes(s string, w int) string {
	if utf8.RuneCountInString(s) <= w {
		return s
	}
	return string([]rune(s)[:w])
}

// sqlKeywords returns up to n leading keywords of sql, upper-cased, skipping
// whitespace and comments. The driver does not expose sqlite3_stmt_isexplain,
// so the statement text answers the question whether explain auto applies.
func sqlKeywords(sql string, n int) []string {
	var out []string
	i := 0
	for len(out) < n && i < len(sql) {
		c := sql[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			i++
			continue
		case strings.HasPrefix(sql[i:], "--"):
			if j := strings.IndexByte(sql[i:], '\n'); j >= 0 {
				i += j + 1
			} else {
				i = len(sql)
			}
			continue
		case strings.HasPrefix(sql[i:], "/*"):
			if j := strings.Index(sql[i+2:], "*/"); j >= 0 {
				i += j + 4
			} else {
				i = len(sql)
			}
			continue
		}
		start := i
		for i < len(sql) {
			c := sql[i]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '$') {
				break
			}
			i++
		}
		if i == start {
			break
		}
		out = append(out, strings.ToUpper(sql[start:i]))
	}
	return out
}

// startsWithExplain reports whether sql is an EXPLAIN statement.
func startsWithExplain(sql string) bool {
	kw := sqlKeywords(sql, 1)
	return len(kw) == 1 && kw[0] == "EXPLAIN"
}

// startsWithExplainQueryPlan reports whether sql is an EXPLAIN QUERY PLAN
// statement, which the reference draws as the plan tree and not as a table.
func startsWithExplainQueryPlan(sql string) bool {
	kw := sqlKeywords(sql, 3)
	return len(kw) == 3 && kw[0] == "EXPLAIN" && kw[1] == "QUERY" && kw[2] == "PLAN"
}
