package sqlite3

// The module surface: what node:sqlite needs from this package. The shell in
// this package prints; the module hands values to JavaScript. Both talk to the
// same engine, and the split keeps the printers out of the module's way.

import (
	"runtime"

	"modernc.org/libc"
	sqlite "modernc.org/sqlite/lib"
)

// ValueKind says which field of a Value carries the data.
type ValueKind byte

const (
	KindNull  ValueKind = 'n'
	KindInt   ValueKind = 'i'
	KindFloat ValueKind = 'f'
	KindText  ValueKind = 's'
	KindBlob  ValueKind = 'b'
)

// Value is one bound parameter or one returned cell.
type Value struct {
	Kind  ValueKind
	Int   int64
	Float float64
	Text  string
	Blob  []byte
}

func NullValue() Value           { return Value{Kind: KindNull} }
func IntValue(v int64) Value     { return Value{Kind: KindInt, Int: v} }
func FloatValue(v float64) Value { return Value{Kind: KindFloat, Float: v} }
func TextValue(v string) Value   { return Value{Kind: KindText, Text: v} }
func BlobValue(v []byte) Value   { return Value{Kind: KindBlob, Blob: v} }

// Error is a failed statement with the engine's own result code, so callers
// can report what node calls errcode.
type Error struct {
	Code int
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func (e *engine) moduleError() error {
	if e == nil || e.db == 0 {
		return &Error{Code: 1, Msg: "database is closed"}
	}
	// node reports the extended result code (2067 for a UNIQUE violation),
	// which is what libraries read off err.errcode.
	return &Error{Code: int(sqlite.Xsqlite3_extended_errcode(e.tls, e.db)), Msg: e.errmsg()}
}

// Conn is one connection as the module sees it.
type Conn struct {
	e *engine
}

// OpenModule opens path the way node:sqlite opens a database: read-write and
// created when missing, or read-only.
func OpenModule(path string, readOnly bool) (*Conn, error) {
	e, rc, msg := openEngine(path, readOnly, false)
	if e == nil {
		return nil, &Error{Code: int(rc), Msg: msg}
	}
	// The shell's defensive mode and its trusted_schema setting are the
	// shell's choices; a module connection behaves like node's, which leaves
	// them at the engine defaults.
	var res int32
	e.dbConfig(sqlite.SQLITE_DBCONFIG_DEFENSIVE, 0, &res)
	e.dbConfig(sqlite.SQLITE_DBCONFIG_TRUSTED_SCHEMA, 1, &res)
	runtime.KeepAlive(&res)
	return &Conn{e: e}, nil
}

func (c *Conn) Close() error {
	if c == nil || c.e == nil {
		return nil
	}
	c.e.close()
	c.e = nil
	return nil
}

func (c *Conn) IsOpen() bool { return c != nil && c.e != nil && c.e.db != 0 }

// Exec runs every statement in sql and drops the rows, like DatabaseSync.exec.
func (c *Conn) Exec(sql string) error {
	if !c.IsOpen() {
		return &Error{Code: 1, Msg: "database is closed"}
	}
	rest := sql
	for {
		stmt, tail, rc := c.e.prepare(rest)
		if rc != resOK {
			return c.e.moduleError()
		}
		if stmt == 0 {
			return nil
		}
		for {
			rc = c.e.step(stmt)
			if rc == resRow {
				continue
			}
			break
		}
		c.e.finalize(stmt)
		if rc != resDone {
			return c.e.moduleError()
		}
		if tail == "" {
			return nil
		}
		rest = tail
	}
}

// InTransaction reports whether the connection is inside BEGIN ... COMMIT,
// which node exposes as DatabaseSync.isTransaction.
func (c *Conn) InTransaction() bool {
	if !c.IsOpen() {
		return false
	}
	return sqlite.Xsqlite3_get_autocommit(c.e.tls, c.e.db) == 0
}

// Version is the SQLite library version, what process.versions.sqlite reports.
func Version() string {
	tls := libc.NewTLS()
	defer tls.Close()
	return libc.GoString(sqlite.Xsqlite3_libversion(tls))
}

// Changes and LastInsertRowid read the two numbers a statement's run() answers.
func (c *Conn) Changes() int64 {
	if !c.IsOpen() {
		return 0
	}
	return int64(sqlite.Xsqlite3_changes64(c.e.tls, c.e.db))
}

func (c *Conn) LastInsertRowid() int64 {
	if !c.IsOpen() {
		return 0
	}
	return int64(sqlite.Xsqlite3_last_insert_rowid(c.e.tls, c.e.db))
}

// Location is what node calls DatabaseSync.location: the file behind a schema.
func (c *Conn) Location(name string) string {
	if !c.IsOpen() {
		return ""
	}
	z, err := libc.CString(name)
	if err != nil {
		return ""
	}
	defer libc.Xfree(c.e.tls, z)
	return libc.GoString(sqlite.Xsqlite3_db_filename(c.e.tls, c.e.db, z))
}

// Backup copies the database into path, like DatabaseSync.backup.
func (c *Conn) Backup(path string) error {
	if !c.IsOpen() {
		return &Error{Code: 1, Msg: "database is closed"}
	}
	dst, rc, msg := openEngine(path, false, false)
	if dst == nil {
		return &Error{Code: int(rc), Msg: msg}
	}
	defer dst.close()

	zMain, err := libc.CString("main")
	if err != nil {
		return &Error{Code: 1, Msg: err.Error()}
	}
	defer libc.Xfree(c.e.tls, zMain)
	b := sqlite.Xsqlite3_backup_init(dst.tls, dst.db, zMain, c.e.db, zMain)
	if b == 0 {
		return dst.moduleError()
	}
	_ = dst
	for {
		rc = sqlite.Xsqlite3_backup_step(dst.tls, b, -1)
		if rc == sqlite.SQLITE_DONE || rc == sqlite.SQLITE_OK {
			break
		}
		if rc == sqlite.SQLITE_BUSY || rc == sqlite.SQLITE_LOCKED {
			continue
		}
		sqlite.Xsqlite3_backup_finish(dst.tls, b)
		return dst.moduleError()
	}
	sqlite.Xsqlite3_backup_finish(dst.tls, b)
	return nil
}

// Stmt is one prepared statement.
type Stmt struct {
	e      *engine
	stmt   uintptr
	names  []string
	source string
}

// Prepare prepares exactly one statement. A tail with more SQL is an error, as
// in node: DatabaseSync.prepare takes one statement, and exec takes many.
func (c *Conn) Prepare(sql string) (*Stmt, error) {
	if !c.IsOpen() {
		return nil, &Error{Code: 1, Msg: "database is closed"}
	}
	stmt, tail, rc := c.e.prepare(sql)
	if rc != resOK {
		return nil, c.e.moduleError()
	}
	if stmt == 0 {
		// node compiles the empty string and fails later with a finalized
		// statement; the code (21, SQLITE_MISUSE) is what marks it.
		return nil, &Error{Code: int(sqlite.SQLITE_MISUSE), Msg: "statement has been finalized"}
	}
	// More SQL after the first statement is ignored, as node ignores it.
	_ = tail
	n := int(sqlite.Xsqlite3_bind_parameter_count(c.e.tls, stmt))
	names := make([]string, n)
	for i := 1; i <= n; i++ {
		names[i-1] = libc.GoString(sqlite.Xsqlite3_bind_parameter_name(c.e.tls, stmt, int32(i)))
	}
	return &Stmt{e: c.e, stmt: stmt, names: names, source: sql}, nil
}

func (s *Stmt) Close() {
	if s == nil || s.e == nil || s.stmt == 0 {
		return
	}
	s.e.finalize(s.stmt)
	s.stmt = 0
}

func (s *Stmt) NumParams() int { return len(s.names) }

// SourceSQL is the text the statement was prepared from, and ExpandedSQL the
// same text with its parameters filled in, which node reports as sourceSQL and
// expandedSQL.
func (s *Stmt) SourceSQL() string { return s.source }

func (s *Stmt) ExpandedSQL() string {
	if s == nil || s.stmt == 0 {
		return ""
	}
	z := sqlite.Xsqlite3_expanded_sql(s.e.tls, s.stmt)
	if z == 0 {
		return ""
	}
	defer sqlite.Xsqlite3_free(s.e.tls, z)
	return libc.GoString(z)
}

// ParamName is the name SQLite gives parameter i (1-based): ":name", "@name"
// or a bare number. index turns that name into a bind index, 0 when unknown.
func (s *Stmt) ParamName(i int) string {
	if i < 1 || i > len(s.names) {
		return ""
	}
	return s.names[i-1]
}

func (s *Stmt) ParamIndex(name string) int {
	z, err := libc.CString(name)
	if err != nil {
		return 0
	}
	defer libc.Xfree(s.e.tls, z)
	return int(sqlite.Xsqlite3_bind_parameter_index(s.e.tls, s.stmt, z))
}

// BindIndex binds one value to a 1-based index.
func (s *Stmt) BindIndex(i int, v Value) error {
	tls := s.e.tls
	var rc int32
	switch v.Kind {
	case KindNull:
		rc = sqlite.Xsqlite3_bind_null(tls, s.stmt, int32(i))
	case KindInt:
		rc = sqlite.Xsqlite3_bind_int64(tls, s.stmt, int32(i), v.Int)
	case KindFloat:
		rc = sqlite.Xsqlite3_bind_double(tls, s.stmt, int32(i), v.Float)
	case KindText:
		z, err := libc.CString(v.Text)
		if err != nil {
			return &Error{Code: 1, Msg: err.Error()}
		}
		// TRANSIENT: SQLite copies, so the C string may go right after.
		rc = sqlite.Xsqlite3_bind_text(tls, s.stmt, int32(i), z, int32(len(v.Text)), sqlite.SQLITE_TRANSIENT)
		libc.Xfree(tls, z)
	case KindBlob:
		if len(v.Blob) == 0 {
			rc = sqlite.Xsqlite3_bind_blob(tls, s.stmt, int32(i), 0, 0, sqlite.SQLITE_TRANSIENT)
			break
		}
		// libc.CString copies the whole slice including NUL bytes, so it
		// carries a blob as well as a text.
		z, err := libc.CString(string(v.Blob))
		if err != nil {
			return &Error{Code: 1, Msg: err.Error()}
		}
		rc = sqlite.Xsqlite3_bind_blob(tls, s.stmt, int32(i), z, int32(len(v.Blob)), sqlite.SQLITE_TRANSIENT)
		libc.Xfree(tls, z)
	default:
		return &Error{Code: 1, Msg: "unknown value kind"}
	}
	if rc != resOK {
		return s.e.moduleError()
	}
	return nil
}

// Step advances the statement: true means a row is ready, false that it is
// done. Any other result is an error.
func (s *Stmt) Step() (bool, error) {
	rc := s.e.step(s.stmt)
	switch rc {
	case resRow:
		return true, nil
	case resDone:
		return false, nil
	}
	return false, s.e.moduleError()
}

// Reset clears the bound values, so the statement can run again.
func (s *Stmt) Reset() {
	sqlite.Xsqlite3_reset(s.e.tls, s.stmt)
	sqlite.Xsqlite3_clear_bindings(s.e.tls, s.stmt)
}

func (s *Stmt) ColumnCount() int { return s.e.columnCount(s.stmt) }

func (s *Stmt) ColumnNames() []string {
	n := s.ColumnCount()
	out := make([]string, n)
	for i := 0; i < n; i++ {
		out[i] = s.e.columnName(s.stmt, i)
	}
	return out
}

// Value reads column i (0-based) as the engine holds it. Integers stay int64
// (node hands them out as numbers until they stop being exact), text is text
// and a blob is bytes.
func (s *Stmt) Value(i int) Value {
	raw, typ, isNull := s.e.column(s.stmt, i)
	switch {
	case isNull:
		return NullValue()
	case typ == typeInteger:
		return IntValue(int64(sqlite.Xsqlite3_column_int64(s.e.tls, s.stmt, int32(i))))
	case typ == typeFloat:
		return FloatValue(float64(sqlite.Xsqlite3_column_double(s.e.tls, s.stmt, int32(i))))
	case typ == typeBlob:
		return BlobValue(raw)
	default:
		return TextValue(string(raw))
	}
}

// DeclType is the declared column type, which the shell shows in .fullschema
// style output; kept here so a later module option can use it.
func (s *Stmt) DeclType(i int) string {
	return libc.GoString(sqlite.Xsqlite3_column_decltype(s.e.tls, s.stmt, int32(i)))
}
