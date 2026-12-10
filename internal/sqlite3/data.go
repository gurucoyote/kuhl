package sqlite3

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"modernc.org/libc"
	sqlite "modernc.org/sqlite/lib"
)

// queryStrings runs a metadata query and returns every row as text.
func (p *printer) queryStrings(sql string) ([][]string, error) {
	stmt, _, rc := p.e.prepare(sql)
	if rc != resOK || stmt == 0 {
		return nil, fmt.Errorf("%s", p.e.errmsg())
	}
	defer p.e.finalize(stmt)
	n := p.e.columnCount(stmt)
	var rows [][]string
	for {
		rc := p.e.step(stmt)
		if rc == resRow {
			row := make([]string, n)
			for i := range row {
				raw, _, isNull := p.e.column(stmt, i)
				if !isNull {
					row[i] = string(raw)
				}
			}
			rows = append(rows, row)
			continue
		}
		if rc == resDone {
			return rows, nil
		}
		return rows, fmt.Errorf("%s", p.e.errmsg())
	}
}

// dotTables implements .tables [PATTERN].
func (p *printer) dotTables(args []string, stderr io.Writer) int {
	pat := "%"
	if len(args) > 0 {
		pat = args[0]
	}
	rows, err := p.queryStrings("SELECT name FROM sqlite_schema WHERE type IN ('table','view')" +
		" AND name NOT LIKE 'sqlite_%' AND name NOT LIKE '%_shadow' AND name LIKE " + sqlQuote(pat) +
		" ORDER BY name")
	if err != nil {
		fmt.Fprintf(stderr, "Error: %s\n", err)
		return 1
	}
	names := make([]string, 0, len(rows))
	for _, r := range rows {
		names = append(names, r[0])
	}
	p.printColumns(names)
	return 0
}

// dotIndexes implements .indexes ?PATTERN?.
func (p *printer) dotIndexes(args []string, stderr io.Writer) int {
	pat := "%"
	if len(args) > 0 {
		pat = args[0]
	}
	rows, err := p.queryStrings("SELECT name FROM sqlite_schema WHERE type='index'" +
		" AND name NOT LIKE 'sqlite_%' AND tbl_name LIKE " + sqlQuote(pat) + " ORDER BY name")
	if err != nil {
		fmt.Fprintf(stderr, "Error: %s\n", err)
		return 1
	}
	names := make([]string, 0, len(rows))
	for _, r := range rows {
		names = append(names, r[0])
	}
	p.printColumns(names)
	return 0
}

// printColumns lays names out the way .tables does: padded to the longest
// name plus two, as many columns per line as fit in 80 characters.
func (p *printer) printColumns(names []string) {
	if len(names) == 0 {
		return
	}
	max := 0
	for _, n := range names {
		if l := runeLenS(n); l > max {
			max = l
		}
	}
	perRow := 80 / (max + 2)
	if perRow < 1 {
		perRow = 1
	}
	rows := (len(names) + perRow - 1) / perRow
	for r := 0; r < rows; r++ {
		for c := 0; c < perRow; c++ {
			i := r + c*rows
			if i >= len(names) {
				continue
			}
			name := names[i]
			last := c == perRow-1 || i+rows >= len(names)
			p.w.WriteString(name)
			if last {
				p.w.WriteString(strings.Repeat(" ", max-runeLenS(name)))
				continue
			}
			p.w.WriteString(strings.Repeat(" ", max+2-runeLenS(name)))
		}
		p.w.WriteByte('\n')
	}
}

// dotSchema implements .schema [PATTERN] and .fullschema.
func (p *printer) dotSchema(full bool, args []string, stderr io.Writer) int {
	where := "sql IS NOT NULL AND name NOT LIKE 'sqlite_%'"
	if len(args) > 0 {
		pat := sqlQuote(args[0])
		where += " AND (name LIKE " + pat + " OR tbl_name LIKE " + pat + ")"
	}
	rows, err := p.queryStrings("SELECT type, name, sql FROM sqlite_schema WHERE " + where + " ORDER BY rowid")
	if err != nil {
		fmt.Fprintf(stderr, "Error: %s\n", err)
		return 1
	}
	for _, r := range rows {
		typ, name, sql := r[0], r[1], r[2]
		if typ == "table" {
			sql = addIfNotExists(sql)
		}
		p.w.WriteString(strings.TrimRight(sql, ";"))
		if typ == "view" && !full {
			cols := p.viewColumns(name)
			p.w.WriteString("\n/* " + name + "(" + strings.Join(cols, ",") + ") */")
		}
		p.w.WriteString(";\n")
	}
	if full {
		p.w.WriteString("/* No STAT tables available */\n")
	}
	return 0
}

// isShadowTable reports whether stored SQL belongs to a table the shell dumps
// with IF NOT EXISTS inside a virtual table's block.
func isShadowTable(sql string) bool {
	return strings.HasPrefix(sql, "CREATE TABLE '") || strings.HasPrefix(sql, `CREATE TABLE "`)
}

// shadowSchema inserts IF NOT EXISTS into a shadow table definition.
func shadowSchema(sql string) string {
	const prefix = "CREATE TABLE "
	if !strings.HasPrefix(strings.ToUpper(sql), prefix) {
		return sql
	}
	rest := sql[len(prefix):]
	if strings.HasPrefix(rest, "IF NOT EXISTS ") {
		return sql
	}
	return sql[:len(prefix)] + "IF NOT EXISTS " + rest
}

// addIfNotExists mirrors the reference: .schema prints "CREATE TABLE IF NOT
// EXISTS" for a table whose stored SQL quotes the table name (measured with
// 3.50.2; unquoted names keep their stored spelling).
func addIfNotExists(sql string) string {
	upper := strings.ToUpper(sql)
	const prefix = "CREATE TABLE "
	if !strings.HasPrefix(upper, prefix) {
		return sql
	}
	rest := sql[len(prefix):]
	if strings.HasPrefix(rest, "IF NOT EXISTS ") || !strings.HasPrefix(rest, `"`) {
		return sql
	}
	return sql[:len(prefix)] + "IF NOT EXISTS " + rest
}

// viewColumns lists the column names of a view, which .schema prints after a
// view definition.
func (p *printer) viewColumns(name string) []string {
	rows, err := p.queryStrings("PRAGMA table_info(" + sqlQuoteIdent(name) + ")")
	if err != nil {
		return nil
	}
	cols := make([]string, 0, len(rows))
	for _, r := range rows {
		if len(r) > 1 {
			cols = append(cols, r[1])
		}
	}
	return cols
}

// dotDatabases implements .databases.
func (p *printer) dotDatabases(stderr io.Writer) int {
	rows, err := p.queryStrings("PRAGMA database_list")
	if err != nil {
		fmt.Fprintf(stderr, "Error: %s\n", err)
		return 1
	}
	mode := "r/w"
	if p.o.readOnly {
		mode = "r/o"
	}
	for _, r := range rows {
		if len(r) < 3 {
			continue
		}
		file := r[2]
		if file == "" {
			file = `""`
		}
		fmt.Fprintf(p.w, "%s: %s %s\n", r[1], file, mode)
	}
	return 0
}

// dotShow implements .show.
func (p *printer) dotShow() int {
	onoff := func(b bool) string {
		if b {
			return "on"
		}
		return "off"
	}
	output := "stdout"
	if p.file != nil {
		output = p.file.Name()
	}
	fmt.Fprintf(p.w, "%12s: %s\n", "echo", onoff(p.o.echo))
	fmt.Fprintf(p.w, "%12s: %s\n", "eqp", onoff(p.o.eqp))
	// The reference answers "on" while explain mode is active and otherwise
	// repeats its own setting (docs/measurements.md).
	explain := p.o.explain
	if p.o.mode == "explain" {
		explain = "on"
	} else if explain != "auto" {
		explain = "off"
	}
	fmt.Fprintf(p.w, "%12s: %s\n", "explain", explain)
	fmt.Fprintf(p.w, "%12s: %s\n", "headers", onoff(p.o.headers))
	fmt.Fprintf(p.w, "%12s: %s\n", "mode", p.modeLine())
	fmt.Fprintf(p.w, "%12s: %s\n", "nullvalue", quoteCString(p.o.nullValue))
	fmt.Fprintf(p.w, "%12s: %s\n", "output", output)
	fmt.Fprintf(p.w, "%12s: %s\n", "colseparator", quoteCString(p.o.colSep))
	fmt.Fprintf(p.w, "%12s: %s\n", "rowseparator", quoteCString(p.o.rowSep))
	fmt.Fprintf(p.w, "%12s: %s\n", "stats", onoff(p.o.stats))
	widths := make([]string, len(p.o.widthSpec))
	for i, w := range p.o.widthSpec {
		widths[i] = strconv.Itoa(w)
	}
	width := strings.Join(widths, " ")
	if width != "" {
		// The reference writes a space after every width, including the
		// last one (measured).
		width += " "
	}
	fmt.Fprintf(p.w, "%12s: %s\n", "width", width)
	fmt.Fprintf(p.w, "%12s: %s\n", "filename", p.o.dbName)
	return 0
}

// modeLine is the value .show prints for the mode. Measured against 3.50.2:
// tabs is the list mode with a tab separator, and the four table-like modes
// name their wrapping settings; the command line flags leave a wrap of 0.
func (p *printer) modeLine() string {
	switch p.o.mode {
	case "tabs":
		return "list"
	case "column", "table", "box", "markdown":
		wordwrap := "off"
		if p.o.wordwrap {
			wordwrap = "on"
		}
		return fmt.Sprintf("%s --wrap %d --wordwrap %s --noquote", p.o.mode, p.o.wrap, wordwrap)
	}
	return p.o.mode
}

// dotRead implements .read FILE.
func (p *printer) dotRead(args []string, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "Usage: .read FILE")
		return 1
	}
	data, err := osReadFile(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "Error: cannot open %q: %v\n", args[0], err)
		return 1
	}
	return p.runScript(string(data), stderr)
}

// sqlQuote renders s as an SQL string literal.
func sqlQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// sqlQuoteIdent quotes an identifier as "name".
func sqlQuoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// quoteCString quotes a string the way the reference's output_quoted_string
// does (measured against 3.50.2): backslash and quote are escaped, tab,
// newline, carriage return and form feed get their letter, every other
// control character becomes a three-digit octal escape ("\001", "\177").
func quoteCString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		case '\f':
			b.WriteString(`\f`)
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\%03o`, r)
				continue
			}
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// dotImport implements .import FILE TABLE.
func (p *printer) dotImport(args []string, stderr io.Writer) int {
	file := ""
	table := ""
	skip := 0
	csv := false
	ascii := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--csv":
			csv = true
		case "--ascii":
			ascii = true
		case "--skip":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Usage: .import FILE TABLE")
				return 1
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil {
				fmt.Fprintf(stderr, "Error: --skip needs a number, got %q\n", args[i])
				return 1
			}
			skip = n
		case "-v":
			// accepted, no extra output
		default:
			if file == "" {
				file = args[i]
			} else if table == "" {
				table = args[i]
			} else {
				fmt.Fprintf(stderr, ".import: unexpected argument %q\n", args[i])
				return 1
			}
		}
	}
	if file == "" || table == "" {
		fmt.Fprintln(stderr, "Usage: .import FILE TABLE")
		return 1
	}
	f, err := os.Open(file)
	if err != nil {
		fmt.Fprintf(stderr, "Error: cannot open %q\n", file)
		return 1
	}
	defer f.Close()

	sep := p.o.colSep
	rowSep := p.o.rowSep
	if csv {
		sep, rowSep = ",", "\n"
	}
	if ascii {
		sep, rowSep = "\x1f", "\x1e"
	}
	rows, err := readSeparated(f, sep, rowSep)
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}
	for i := 0; i < skip && i < len(rows); i++ {
		rows = rows[1:]
	}
	if len(rows) == 0 {
		return 0
	}
	exists := p.tableExists(table)
	if !exists {
		cols := rows[0]
		var b strings.Builder
		b.WriteString("CREATE TABLE IF NOT EXISTS " + sqlQuoteIdent(table) + "(\n")
		for i, c := range cols {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(sqlQuoteIdent(c) + " TEXT")
		}
		b.WriteString(")")
		if _, err := p.execSQL(b.String()); err != nil {
			fmt.Fprintf(stderr, "Error: %v\n", err)
			return 1
		}
		rows = rows[1:]
	}
	if len(rows) == 0 {
		return 0
	}
	ncols := len(rows[0])
	insert := "INSERT INTO " + sqlQuoteIdent(table) + " VALUES(" + strings.TrimSuffix(strings.Repeat("?,", ncols), ",") + ")"
	for _, row := range rows {
		if len(row) != ncols {
			fmt.Fprintf(stderr, "Error: expected %d columns but found %d - filling the rest with NULL\n", ncols, len(row))
			for len(row) < ncols {
				row = append(row, "")
			}
		}
		if err := p.insertRow(insert, row); err != nil {
			fmt.Fprintf(stderr, "Error: %v\n", err)
			return 1
		}
	}
	// Measured: after .import the shell prints later rows with LF even when
	// the csv mode was in force before.
	p.o.rowSep = "\n"
	return 0
}

// tableExists reports whether name is a table or view in the main schema.
func (p *printer) tableExists(name string) bool {
	rows, err := p.queryStrings("SELECT 1 FROM sqlite_schema WHERE type IN ('table','view') AND name=" + sqlQuote(name))
	return err == nil && len(rows) > 0
}

// execSQL runs a statement without a result set.
func (p *printer) execSQL(sql string) (int, error) {
	stmt, _, rc := p.e.prepare(sql)
	if rc != resOK {
		return 0, fmt.Errorf("%s", p.e.errmsg())
	}
	if stmt == 0 {
		return 0, nil
	}
	defer p.e.finalize(stmt)
	for {
		rc := p.e.step(stmt)
		if rc == resDone {
			return 0, nil
		}
		if rc != resRow {
			return int(rc), fmt.Errorf("%s", p.e.errmsg())
		}
	}
}

// insertRow binds text values to placeholders and runs the insert.
func (p *printer) insertRow(sql string, vals []string) error {
	stmt, _, rc := p.e.prepare(sql)
	if rc != resOK || stmt == 0 {
		return fmt.Errorf("%s", p.e.errmsg())
	}
	defer p.e.finalize(stmt)
	// The pointers must stay alive until xStep has copied the values; with a
	// nil destructor SQLite treats them as SQLITE_STATIC.
	var held []uintptr
	defer func() {
		for _, z := range held {
			libc.Xfree(p.e.tls, z)
		}
	}()
	for i := 1; i <= len(vals); i++ {
		z, err := libc.CString(vals[i-1])
		if err != nil {
			return err
		}
		held = append(held, z)
		sqlite.Xsqlite3_bind_text(p.e.tls, stmt, int32(i), z, int32(len(vals[i-1])), 0)
	}
	rc = p.e.step(stmt)
	if rc != resDone {
		return fmt.Errorf("%s", p.e.errmsg())
	}
	return nil
}

// readSeparated reads separated text into rows, honouring double quotes.
func readSeparated(r io.Reader, colSep, rowSep string) ([][]string, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if rowSep == "\r\n" {
		data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	}
	rs := byte('\n')
	if len(rowSep) > 0 && !strings.Contains(rowSep, "\n") {
		rs = rowSep[0]
	}
	cs := byte('|')
	if len(colSep) > 0 {
		cs = colSep[0]
	}
	var rows [][]string
	var row []string
	var field strings.Builder
	inQuotes := false
	flushField := func() {
		row = append(row, field.String())
		field.Reset()
	}
	flushRow := func() {
		flushField()
		rows = append(rows, row)
		row = nil
	}
	for i := 0; i < len(data); i++ {
		c := data[i]
		if inQuotes {
			if c == '"' {
				if i+1 < len(data) && data[i+1] == '"' {
					field.WriteByte('"')
					i++
					continue
				}
				inQuotes = false
				continue
			}
			field.WriteByte(c)
			continue
		}
		switch c {
		case '"':
			inQuotes = true
		case cs:
			flushField()
		case rs:
			flushRow()
		default:
			field.WriteByte(c)
		}
	}
	if field.Len() > 0 || len(row) > 0 {
		flushRow()
	}
	return rows, nil
}

// dotBackup implements .backup ?DB? FILE.
func (p *printer) dotBackup(args []string, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "missing FILENAME argument on .backup")
		return 1
	}
	file := args[len(args)-1]
	dest, _, msg := openEngine(file, false, false)
	if dest == nil {
		fmt.Fprintf(stderr, "Error: %s\n", msg)
		return 1
	}
	defer dest.close()
	if rc := backup(p.e, dest); rc != resOK {
		fmt.Fprintf(stderr, "Error: %s\n", dest.errmsg())
		return int(rc)
	}
	return 0
}

// dotRestore implements .restore ?DB? FILE, the reverse direction.
func (p *printer) dotRestore(args []string, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "missing FILENAME argument on .restore")
		return 1
	}
	file := args[len(args)-1]
	src, _, msg := openEngine(file, false, false)
	if src == nil {
		fmt.Fprintf(stderr, "Error: %s\n", msg)
		return 1
	}
	defer src.close()
	if rc := backup(src, p.e); rc != resOK {
		fmt.Fprintf(stderr, "Error: %s\n", p.e.errmsg())
		return int(rc)
	}
	return 0
}

// backup copies every page from src into dst with SQLite's backup API.
func backup(src, dst *engine) int32 {
	main := func(e *engine) uintptr {
		z, _ := libc.CString("main")
		return z
	}
	zMainSrc := main(src)
	zMainDst := main(dst)
	defer libc.Xfree(src.tls, zMainSrc)
	defer libc.Xfree(src.tls, zMainDst)
	b := sqlite.Xsqlite3_backup_init(dst.tls, dst.db, zMainDst, src.db, zMainSrc)
	if b == 0 {
		return dst.errcode()
	}
	rc := sqlite.Xsqlite3_backup_step(dst.tls, b, -1)
	sqlite.Xsqlite3_backup_finish(dst.tls, b)
	if rc == sqlite.SQLITE_DONE {
		return resOK
	}
	return rc
}

// dotOpen implements .open ?OPTIONS? FILE.
func (p *printer) dotOpen(args []string, stderr io.Writer) int {
	file := ""
	readOnly := p.o.readOnly
	noFollow := p.o.noFollow
	for _, a := range args {
		switch a {
		case "--readonly":
			readOnly = true
		case "--nofollow":
			noFollow = true
		default:
			file = a
		}
	}
	if file == "" {
		fmt.Fprintln(stderr, "Usage: .open ?--readonly? ?--nofollow? FILE")
		return 1
	}
	ne, _, msg := openEngine(file, readOnly, noFollow)
	if ne == nil {
		// Measured: the C shell reports the failure and continues on a fresh
		// in-memory database instead of keeping the old connection.
		fmt.Fprintf(stderr, "Error: unable to open database %q: %s\n", file, msg)
		fmt.Fprintf(stderr, "Notice: using substitute in-memory database instead of %q\n", file)
		ne, _, _ = openEngine(":memory:", false, false)
		if ne == nil {
			return 1
		}
		file = ":memory:"
	}
	p.e.close()
	p.traceReset()
	p.e = ne
	// The reference's new connection has no authorizer either (measured): the
	// lines stop after .open until .auth is given again.
	p.o.auth = false
	p.o.dbName = file
	p.o.readOnly = readOnly
	p.o.noFollow = noFollow
	return 0
}

// startTimer records the moment a statement starts.
func (p *printer) startTimer() {
	if p.o.timer {
		p.stmtStart = time.Now()
	}
}

// stopTimer prints the run time line after a statement from stdin.
func (p *printer) stopTimer() {
	if !p.o.timer || p.stmtStart.IsZero() {
		return
	}
	d := time.Since(p.stmtStart)
	p.stmtStart = time.Time{}
	fmt.Fprintf(p.w, "Run Time: real %.3f user %.6f sys %.6f\n", d.Seconds(), 0.0, 0.0)
}

var _ = bufio.NewReader

// dotDump implements .dump ?PATTERN...?.
func (p *printer) dotDump(args []string, stderr io.Writer) int {
	patterns := args
	rows, err := p.queryStrings("SELECT type, name, sql FROM sqlite_schema WHERE sql IS NOT NULL" +
		" AND name NOT LIKE 'sqlite_%' ORDER BY rowid")
	if err != nil {
		fmt.Fprintf(stderr, "Error: %s\n", err)
		return 1
	}
	hasVirtual := false
	for _, r := range rows {
		if r[0] == "table" && strings.HasPrefix(strings.ToUpper(strings.TrimSpace(r[2])), "CREATE VIRTUAL") {
			hasVirtual = true
			break
		}
	}
	if hasVirtual {
		p.w.WriteString("/* WARNING: Script requires that SQLITE_DBCONFIG_DEFENSIVE be disabled */\n")
	}
	p.w.WriteString("PRAGMA foreign_keys=OFF;\nBEGIN TRANSACTION;\n")
	warned := false
	match := func(name string) bool {
		if len(patterns) == 0 {
			return true
		}
		for _, pat := range patterns {
			if likeMatch(pat, name) {
				return true
			}
		}
		return false
	}
	// Tables with their rows first, then views, triggers and indexes, each
	// group in schema order.
	for _, typ := range []string{"table", "view", "trigger", "index"} {
		for _, r := range rows {
			if r[0] != typ || !match(r[1]) {
				continue
			}
			sql := strings.TrimRight(r[2], ";")
			if typ == "table" && strings.HasPrefix(strings.ToUpper(strings.TrimSpace(sql)), "CREATE VIRTUAL") {
				if !warned {
					p.w.WriteString("PRAGMA writable_schema=ON;\n")
					warned = true
				}
				fmt.Fprintf(p.w, "INSERT INTO sqlite_schema(type,name,tbl_name,rootpage,sql)VALUES('table',%s,%s,0,%s);\n",
					sqlQuote(r[1]), sqlQuote(r[1]), sqlQuote(sql))
				continue
			}
			if typ == "table" && isShadowTable(sql) {
				sql = shadowSchema(sql)
			}
			p.w.WriteString(sql + ";\n")
			if typ == "table" {
				if code := p.dumpRows(r[1], stderr); code != 0 {
					return code
				}
			}
		}
	}
	if p.tableExists("sqlite_sequence") {
		if code := p.dumpRows("sqlite_sequence", stderr); code != 0 {
			return code
		}
	}
	if warned {
		p.w.WriteString("PRAGMA writable_schema=OFF;\n")
	}
	p.w.WriteString("COMMIT;\n")
	return 0
}

// dumpRows writes the INSERT statements of one table.
func (p *printer) dumpRows(table string, stderr io.Writer) int {
	info, err := p.queryStrings("PRAGMA table_xinfo(" + sqlQuoteIdent(table) + ")")
	if err != nil {
		fmt.Fprintf(stderr, "Error: %s\n", err)
		return 1
	}
	var cols []string
	for _, r := range info {
		hidden := "0"
		if len(r) > 6 {
			hidden = r[6]
		}
		if hidden == "2" || hidden == "3" {
			continue
		}
		if len(r) > 1 {
			cols = append(cols, sqlQuoteIdent(r[1]))
		}
	}
	if len(cols) == 0 {
		return 0
	}
	sel := "SELECT " + strings.Join(cols, ",") + " FROM " + sqlQuoteIdent(table)
	stmt, _, rc := p.e.prepare(sel)
	if rc != resOK || stmt == 0 {
		fmt.Fprintf(stderr, "Error: %s\n", p.e.errmsg())
		return 1
	}
	defer p.e.finalize(stmt)
	n := p.e.columnCount(stmt)
	for {
		rc := p.e.step(stmt)
		if rc == resDone {
			return 0
		}
		if rc != resRow {
			fmt.Fprintf(stderr, "Error: %s\n", p.e.errmsg())
			return 1
		}
		var b strings.Builder
		b.WriteString("INSERT INTO " + quoteName(table) + " VALUES(")
		for i := 0; i < n; i++ {
			if i > 0 {
				b.WriteByte(',')
			}
			raw, typ, isNull := p.e.column(stmt, i)
			b.WriteString(dumpValue(raw, typ, isNull))
		}
		b.WriteString(");\n")
		p.w.WriteString(b.String())
	}
}

// quoteName quotes an identifier only when its plain spelling is not safe.
func quoteName(s string) string {
	if s == "" {
		return `""`
	}
	for i, c := range []byte(s) {
		ok := c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || i > 0 && c >= '0' && c <= '9'
		if !ok {
			return sqlQuoteIdent(s)
		}
	}
	return s
}

// dumpValue renders one value the way .dump does.
func dumpValue(raw []byte, typ int32, isNull bool) string {
	if isNull {
		return "NULL"
	}
	switch typ {
	case typeBlob:
		return "X'" + hexString(raw) + "'"
	case typeInteger, typeFloat:
		return string(raw)
	default:
		control := false
		for _, c := range raw {
			if c < 0x20 {
				control = true
				break
			}
		}
		if !control {
			return "'" + strings.ReplaceAll(string(raw), "'", "''") + "'"
		}
		var b strings.Builder
		b.WriteString("unistr('")
		for _, c := range raw {
			switch {
			case c == '\'':
				b.WriteString("''")
			case c == '\\':
				b.WriteString(`\\`)
			case c < 0x20:
				fmt.Fprintf(&b, `\u%04x`, c)
			default:
				b.WriteByte(c)
			}
		}
		b.WriteString("')")
		return b.String()
	}
}

// likeMatch applies an SQL LIKE pattern (case insensitive, % and _) in Go.
func likeMatch(pat, s string) bool {
	return likeMatchBytes(strings.ToLower(pat), strings.ToLower(s))
}

func likeMatchBytes(pat, s string) bool {
	for len(pat) > 0 {
		switch pat[0] {
		case '%':
			for len(pat) > 0 && pat[0] == '%' {
				pat = pat[1:]
			}
			if len(pat) == 0 {
				return true
			}
			for i := 0; i <= len(s); i++ {
				if likeMatchBytes(pat, s[i:]) {
					return true
				}
			}
			return false
		case '_':
			if len(s) == 0 {
				return false
			}
			pat, s = pat[1:], s[1:]
		default:
			if len(s) == 0 || pat[0] != s[0] {
				return false
			}
			pat, s = pat[1:], s[1:]
		}
	}
	return len(s) == 0
}
