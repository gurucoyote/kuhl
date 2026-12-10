package sqlite3

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"
)

// cell is one column of one row: what the mode prints (disp), the raw bytes
// (a BLOB keeps every byte), its storage class, and whether it is NULL.
type cell struct {
	disp []byte
	raw  []byte
	typ  int32
	null bool
}

// headerCells turns the column names into a row, for the modes that print a
// header as part of the table.
func headerCells(names []string) []cell {
	cells := make([]cell, len(names))
	for i, n := range names {
		cells[i] = cell{disp: []byte(n), raw: []byte(n), typ: typeText}
	}
	return cells
}

// header prints the column names when the mode and the headers setting want
// them. Columnar modes always print them as part of flush.
func (p *printer) header() {
	if p.explainMode() {
		return
	}
	switch p.o.mode {
	case "list", "csv", "tabs", "line", "insert", "quote", "json", "html", "ascii":
		if !p.o.headers {
			return
		}
	}
	switch p.o.mode {
	case "column", "table", "box", "markdown":
		return
	}
	p.row(headerCells(p.cols))
}

// row either streams one row or keeps it for a columnar mode.
func (p *printer) row(cells []cell) {
	if p.explainMode() {
		p.buf = append(p.buf, cells)
		return
	}
	switch p.o.mode {
	case "column", "table", "box", "markdown":
		p.buf = append(p.buf, cells)
		return
	}
	p.writeRow(cells)
}

// endStatement closes the result set: it flushes buffered rows, ends a JSON
// array and returns a .once redirection to stdout.
func (p *printer) endStatement() {
	switch {
	case p.explainMode():
		p.flushExplain()
		p.explainRender = false
	case p.o.mode == "json":
		p.endJSON()
	case p.o.mode == "column", p.o.mode == "table", p.o.mode == "box", p.o.mode == "markdown":
		p.flushTable()
	}
	p.buf = nil
	if p.oneShot {
		p.oneShot = false
		p.switchOutput(nil)
	}
}

// flushTable computes the widths of one result set and prints it.
func (p *printer) flushTable() {
	if len(p.buf) == 0 {
		// The C shell prints nothing at all when a result set is empty, not
		// even the header row.
		return
	}
	n := len(p.cols)
	width := make([]int, n)
	for i, name := range p.cols {
		width[i] = runeLenS(name)
	}
	for _, cells := range p.buf {
		for i := 0; i < n && i < len(cells); i++ {
			c := cells[i]
			if c.null {
				continue
			}
			for _, line := range splitLines(c.disp) {
				if l := runeLen(line); l > width[i] {
					width[i] = l
				}
			}
		}
	}
	right := make([]bool, n)
	// .width: positive sets the width, negative sets it and right aligns,
	// zero leaves the computed width.
	for i, spec := range p.o.widthSpec {
		if i >= n || spec == 0 {
			continue
		}
		if spec < 0 {
			width[i] = -spec
			right[i] = true
			continue
		}
		width[i] = spec
		right[i] = false
	}

	switch p.o.mode {
	case "column":
		p.columnHeader(width)
		for _, cells := range p.buf {
			p.columnRow(cells, width, right)
		}
	case "table":
		p.border(width, '-', '+', '+', '+')
		p.framedRow(headerCells(p.cols), width, '|', true)
		p.border(width, '-', '+', '+', '+')
		for _, cells := range p.buf {
			p.framedRow(cells, width, '|', false)
		}
		p.border(width, '-', '+', '+', '+')
	case "box":
		p.border(width, '─', '┌', '┬', '┐')
		p.framedRow(headerCells(p.cols), width, '│', true)
		p.border(width, '─', '├', '┼', '┤')
		for _, cells := range p.buf {
			p.framedRow(cells, width, '│', false)
		}
		p.border(width, '─', '└', '┴', '┘')
	case "markdown":
		p.framedRow(headerCells(p.cols), width, '|', true)
		p.w.WriteByte('|')
		for i := range p.cols {
			if i > 0 {
				p.w.WriteByte('|')
			}
			p.w.WriteString(strings.Repeat("-", width[i]+2))
		}
		p.w.WriteString("|\n")
		for _, cells := range p.buf {
			p.framedRow(cells, width, '|', false)
		}
	}
}

// columnHeader prints the names and the dashed rule of column mode.
func (p *printer) columnHeader(width []int) {
	for i, name := range p.cols {
		if i > 0 {
			p.w.WriteString("  ")
		}
		p.w.WriteString(name)
		if pad := width[i] - runeLenS(name); pad > 0 {
			p.w.WriteString(strings.Repeat(" ", pad))
		}
	}
	p.w.WriteString("\n")
	for i := range p.cols {
		if i > 0 {
			p.w.WriteString("  ")
		}
		p.w.WriteString(strings.Repeat("-", width[i]))
	}
	p.w.WriteString("\n")
}

func (p *printer) columnRow(cells []cell, width []int, right []bool) {
	var lines [][][]byte
	height := 1
	for i := range p.cols {
		var v []byte
		if i < len(cells) {
			v = cells[i].disp
		}
		w := wrapLines(v, width[i])
		lines = append(lines, w)
		if len(w) > height {
			height = len(w)
		}
	}
	if len(p.o.widthSpec) > 0 && p.rowsDone > 0 {
		p.w.WriteByte('\n')
	}
	p.rowsDone++
	for line := 0; line < height; line++ {
		for i := range p.cols {
			if i > 0 {
				p.w.WriteString("  ")
			}
			var v []byte
			if i < len(lines) && line < len(lines[i]) {
				v = lines[i][line]
			}
			pad := width[i] - runeLen(v)
			if pad < 0 {
				pad = 0
			}
			if right[i] {
				p.w.WriteString(strings.Repeat(" ", pad))
				p.w.Write(v)
			} else {
				p.w.Write(v)
				p.w.WriteString(strings.Repeat(" ", pad))
			}
		}
		p.w.WriteByte('\n')
	}
}

// border writes a full rule of a table or box.
func (p *printer) border(width []int, fill, left, mid, right rune) {
	p.w.WriteRune(left)
	for i, w := range width {
		if i > 0 {
			p.w.WriteRune(mid)
		}
		p.w.WriteString(strings.Repeat(string(fill), w+2))
	}
	p.w.WriteRune(right)
	p.w.WriteByte('\n')
}

// framedRow writes one row of table, box or markdown mode with one space of
// padding per cell. The header is centered, values are left aligned.
func (p *printer) framedRow(cells []cell, width []int, sep rune, centered bool) {
	var all [][][]byte
	height := 1
	for i := range p.cols {
		var d []byte
		if i < len(cells) {
			d = cells[i].disp
		}
		w := wrapLines(d, width[i])
		all = append(all, w)
		if len(w) > height {
			height = len(w)
		}
	}
	for line := 0; line < height; line++ {
		p.w.WriteRune(sep)
		for i := range p.cols {
			p.w.WriteByte(' ')
			var v []byte
			if i < len(all) && line < len(all[i]) {
				v = all[i][line]
			}
			pad := width[i] - runeLen(v)
			if pad < 0 {
				pad = 0
			}
			if centered {
				l := pad / 2
				p.w.WriteString(strings.Repeat(" ", l))
				p.w.Write(v)
				p.w.WriteString(strings.Repeat(" ", pad-l))
			} else {
				p.w.Write(v)
				p.w.WriteString(strings.Repeat(" ", pad))
			}
			p.w.WriteByte(' ')
			p.w.WriteRune(sep)
		}
		p.w.WriteByte('\n')
	}
}

// writeRow streams one row for the non-columnar modes.
func (p *printer) writeRow(cells []cell) {
	switch p.o.mode {
	case "list":
		p.w.Write(join(cells, p.o.colSep))
		p.w.WriteString(p.o.rowSep)
	case "tabs":
		p.w.Write(join(cells, "\t"))
		p.w.WriteString(p.o.rowSep)
	case "csv":
		for i, c := range cells {
			if i > 0 {
				p.w.WriteString(p.o.colSep)
			}
			if c.null {
				p.w.Write(c.disp)
				continue
			}
			p.w.Write(csvField(c.disp, p.o.colSep))
		}
		p.w.WriteString(p.o.rowSep)
	case "line":
		if !p.lineFirst {
			p.w.WriteByte('\n')
		}
		p.lineFirst = false
		// Line mode pads the names to at least five columns, or to the
		// longest name when that is longer (measured against 3.50.2).
		width := 5
		for _, n := range p.cols {
			if runeLenS(n) > width {
				width = runeLenS(n)
			}
		}
		for i, c := range cells {
			name := p.nameFor(i)
			if pad := width - runeLenS(name); pad > 0 {
				p.w.WriteString(strings.Repeat(" ", pad))
			}
			p.w.WriteString(name)
			p.w.WriteString(" = ")
			p.w.Write(c.disp)
			p.w.WriteByte('\n')
		}
	case "insert":
		p.w.WriteString("INSERT INTO ")
		p.w.WriteString(p.o.insertTable)
		p.w.WriteString(" VALUES(")
		for i, c := range cells {
			if i > 0 {
				p.w.WriteByte(',')
			}
			if c.null {
				p.w.WriteString("NULL")
				continue
			}
			p.w.Write(sqlLiteral(c, true))
		}
		p.w.WriteString(");\n")
	case "quote":
		for i, c := range cells {
			if i > 0 {
				p.w.WriteString(p.o.colSep)
			}
			if c.null {
				p.w.WriteString("NULL")
				continue
			}
			p.w.Write(sqlLiteral(c, false))
		}
		p.w.WriteString(p.o.rowSep)
	case "json":
		p.writeJSONRow(cells)
	case "html":
		p.w.WriteString("<TR>")
		for _, c := range cells {
			p.w.WriteString("<TD>")
			p.w.WriteString(htmlEscape(c.disp))
			p.w.WriteString("</TD>\n")
		}
		p.w.WriteString("</TR>\n")
	case "ascii":
		for i, c := range cells {
			if i > 0 {
				p.w.WriteByte(0x1f)
			}
			p.w.Write(c.disp)
		}
		p.w.WriteByte(0x1e)
	}
}

func (p *printer) writeJSONRow(cells []cell) {
	if !p.jsonOpen {
		p.jsonOpen = true
		p.w.WriteByte('[')
	} else {
		p.w.WriteString(",\n")
	}
	p.w.WriteByte('{')
	for i, c := range cells {
		if i > 0 {
			p.w.WriteByte(',')
		}
		p.w.Write(jsonString([]byte(p.nameFor(i))))
		p.w.WriteByte(':')
		if c.null {
			p.w.WriteString("null")
			continue
		}
		switch c.typ {
		case typeInteger, typeFloat:
			p.w.Write(c.raw)
		case typeBlob:
			p.w.Write(jsonBytes(c.raw))
		default:
			p.w.Write(jsonString(c.raw))
		}
	}
	p.w.WriteByte('}')
}

func (p *printer) endJSON() {
	if !p.jsonOpen {
		return
	}
	p.jsonOpen = false
	p.w.WriteString("]\n")
}

func (p *printer) nameFor(i int) string {
	if i < len(p.cols) {
		return p.cols[i]
	}
	return ""
}

// helpers

func runeLen(v []byte) int { return utf8.RuneCount(v) }

// wrapLines splits a value at its newlines and at the column width, which the
// columnar modes use when .width makes a column narrower than its value.
func wrapLines(v []byte, width int) [][]byte {
	if width <= 0 {
		return splitLines(v)
	}
	var out [][]byte
	for _, line := range splitLines(v) {
		if bytes.IndexByte(line, '\t') >= 0 {
			var b []byte
			col := 0
			for _, ch := range string(line) {
				if ch == '\t' {
					n := 8 - col%8
					b = append(b, bytes.Repeat([]byte{' '}, n)...)
					col += n
					continue
				}
				b = append(b, []byte(string(ch))...)
				col++
			}
			line = b
		}
		if runeLen(line) <= width {
			out = append(out, line)
			continue
		}
		runes := []rune(string(line))
		for len(runes) > width {
			out = append(out, []byte(string(runes[:width])))
			runes = runes[width:]
		}
		out = append(out, []byte(string(runes)))
	}
	if len(out) == 0 {
		out = [][]byte{{}}
	}
	return out
}

// splitLines splits a value at the newlines the shell prints literally.
func splitLines(v []byte) [][]byte {
	if bytes.IndexByte(v, '\n') < 0 {
		return [][]byte{v}
	}
	return bytes.Split(v, []byte{'\n'})
}

func runeLenS(s string) int { return utf8.RuneCountInString(s) }

func join(cells []cell, sep string) []byte {
	var b bytes.Buffer
	for i, c := range cells {
		if i > 0 {
			b.WriteString(sep)
		}
		b.Write(c.disp)
	}
	return b.Bytes()
}

// csvField quotes a field the way sqlite3's csv mode does (measured against
// 3.50.2): quote it when it is empty or holds a space, a control character,
// anything non-ASCII, a quote, an apostrophe or the separator. Punctuation
// such as + / : ; | stays unquoted.
func csvField(v []byte, sep string) []byte {
	s := byte(',')
	if len(sep) > 0 {
		s = sep[0]
	}
	need := len(v) == 0
	for _, c := range v {
		if c <= ' ' || c >= 0x7f || c == '"' || c == '\'' || c == s {
			need = true
			break
		}
	}
	if !need {
		return v
	}
	var b bytes.Buffer
	b.WriteByte('"')
	for _, c := range v {
		if c == '"' {
			b.WriteByte('"')
		}
		b.WriteByte(c)
	}
	b.WriteByte('"')
	return b.Bytes()
}

// sqlLiteral renders one value the way quote and insert mode do: numbers as
// they stand, NULL as NULL, text in single quotes with doubled quotes, a BLOB
// as X'hex'.
func sqlLiteral(c cell, unistr bool) []byte {
	switch c.typ {
	case typeBlob:
		return []byte("X'" + hexString(c.raw) + "'")
	case typeInteger, typeFloat:
		return c.raw
	default:
		if unistr {
			for _, ch := range c.raw {
				if ch < 0x20 {
					return []byte(dumpValue(c.raw, typeText, false))
				}
			}
		}
		var b bytes.Buffer
		b.WriteByte('\'')
		b.Write(bytes.ReplaceAll(c.raw, []byte("'"), []byte("''")))
		b.WriteByte('\'')
		return b.Bytes()
	}
}

func hexString(v []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, len(v)*2)
	for _, c := range v {
		out = append(out, digits[c>>4], digits[c&0xf])
	}
	return string(out)
}

// jsonString escapes a byte string for JSON. A BLOB is handed in byte by byte,
// which is how the shell shows it (every byte as \u00XX when it is not
// printable).
func jsonString(v []byte) []byte { return jsonEscape(v, false) }

// jsonBytes is the form for a BLOB: every non-ASCII byte becomes \u00XX.
func jsonBytes(v []byte) []byte { return jsonEscape(v, true) }

func jsonEscape(v []byte, escapeHigh bool) []byte {
	var b bytes.Buffer
	b.WriteByte('"')
	for _, c := range v {
		switch c {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if c < 0x20 || (escapeHigh && c >= 0x7f) {
				fmt.Fprintf(&b, `\u%04x`, c)
			} else {
				b.WriteByte(c)
			}
		}
	}
	b.WriteByte('"')
	return b.Bytes()
}

func htmlEscape(v []byte) string {
	var b bytes.Buffer
	for _, c := range v {
		switch c {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '\'':
			b.WriteString("&#39;")
		case '"':
			b.WriteString("&quot;")
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}
