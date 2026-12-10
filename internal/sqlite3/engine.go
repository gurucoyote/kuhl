// Package sqlite3 implements the sqlite3 command: a command line shell for
// SQLite databases, built on the CGo-free engine modernc.org/sqlite.
//
// It talks to the engine through the generated C API (modernc.org/sqlite/lib)
// and not through database/sql: the shell needs column types, raw bytes for
// BLOBs, the text rendering SQLite itself uses, and the result codes, none of
// which survive the database/sql abstraction unchanged.
package sqlite3

import (
	"fmt"
	"runtime"
	"unsafe"

	"modernc.org/libc"
	sqlite "modernc.org/sqlite/lib"
)

// engine is one open database connection plus the per-goroutine C state the
// generated code needs.
type engine struct {
	tls *libc.TLS
	db  uintptr
}

// sqlite's open flags.
const (
	openReadOnly  = sqlite.SQLITE_OPEN_READONLY
	openReadWrite = sqlite.SQLITE_OPEN_READWRITE
	openCreate    = sqlite.SQLITE_OPEN_CREATE
	openNoFollow  = sqlite.SQLITE_OPEN_NOFOLLOW
)

// result codes the loop compares against.
const (
	resOK   = sqlite.SQLITE_OK
	resRow  = sqlite.SQLITE_ROW
	resDone = sqlite.SQLITE_DONE

	typeInteger = sqlite.SQLITE_INTEGER
	typeFloat   = sqlite.SQLITE_FLOAT
	typeText    = sqlite.SQLITE_TEXT
	typeBlob    = sqlite.SQLITE_BLOB
	typeNull    = sqlite.SQLITE_NULL
)

// openEngine opens path. The returned result code is SQLite's own, so the
// caller can hand it back as the process exit status like the C shell does.
func openEngine(path string, readOnly, noFollow bool) (*engine, int32, string) {
	flags := int32(openReadWrite | openCreate)
	if readOnly {
		flags = openReadOnly
	}
	if noFollow {
		flags |= openNoFollow
	}

	tls := libc.NewTLS()
	zPath, err := libc.CString(path)
	if err != nil {
		tls.Close()
		return nil, 1, err.Error()
	}
	defer libc.Xfree(tls, zPath)

	// SQLite writes the handle through this pointer. It lives on the heap so a
	// stack move during the call cannot invalidate it.
	pdb := new(uintptr)
	rc := sqlite.Xsqlite3_open_v2(tls, zPath, uintptr(unsafe.Pointer(pdb)), flags, 0)
	runtime.KeepAlive(pdb)

	e := &engine{tls: tls, db: *pdb}
	if rc != 0 {
		msg := e.errmsg()
		e.close()
		return nil, rc, msg
	}
	// The reference shell starts with defensive mode on (measured with a fresh
	// database: ".dbconfig defensive" answers "on"). It is a protection of the
	// shell, not of the file, so this happens here and not in the caller.
	// The same measurement gives load_extension on and trusted_schema off: those
	// are the shell's own choices, not the engine's compile-time defaults.
	var res int32
	e.dbConfig(sqlite.SQLITE_DBCONFIG_DEFENSIVE, 1, &res)
	e.dbConfig(sqlite.SQLITE_DBCONFIG_ENABLE_LOAD_EXTENSION, 1, &res)
	e.dbConfig(sqlite.SQLITE_DBCONFIG_TRUSTED_SCHEMA, 0, &res)
	runtime.KeepAlive(&res)
	return e, 0, ""
}

// close releases the connection and the C state. Closing twice is harmless.
func (e *engine) close() {
	if e == nil || e.tls == nil {
		return
	}
	if e.db != 0 {
		// The hook registration goes after the close: a --close trace line is
		// reported during it and still needs its printer.
		sqlite.Xsqlite3_close_v2(e.tls, e.db)
		hookForget(e.db)
		e.db = 0
	}
	e.tls.Close()
	e.tls = nil
}

func (e *engine) errmsg() string {
	if e == nil || e.db == 0 {
		return "out of memory"
	}
	return libc.GoString(sqlite.Xsqlite3_errmsg(e.tls, e.db))
}

func (e *engine) errcode() int32 {
	if e == nil || e.db == 0 {
		return 1
	}
	return sqlite.Xsqlite3_errcode(e.tls, e.db)
}

// errorOffset is the byte offset of the syntax error in the last statement,
// or -1 when SQLite does not know one.
func (e *engine) errorOffset() int32 {
	if e == nil || e.db == 0 {
		return -1
	}
	return sqlite.Xsqlite3_error_offset(e.tls, e.db)
}

// limit reads one SQLITE_LIMIT_* value, or sets it when newVal is not negative.
// SQLite returns the value that holds after the call, so a clamped setting is
// answered with what the engine really uses.
func (e *engine) limit(id, newVal int32) int32 {
	if e == nil || e.db == 0 {
		return 0
	}
	return sqlite.Xsqlite3_limit(e.tls, e.db, id, newVal)
}

// busyTimeout sets how long a locked table is retried, in milliseconds.
func (e *engine) busyTimeout(ms int32) {
	if e == nil || e.db == 0 {
		return
	}
	sqlite.Xsqlite3_busy_timeout(e.tls, e.db, ms)
}

// complete reports whether text is a complete SQL statement, using SQLite's
// own parser. The interactive rule of the C shell is the same call.
func (e *engine) complete(text string) bool {
	z, err := libc.CString(text)
	if err != nil {
		return true
	}
	defer libc.Xfree(e.tls, z)
	return sqlite.Xsqlite3_complete(e.tls, z) != 0
}

// prepare prepares the first statement in sql and returns it with the tail
// that follows. stmt is 0 when sql holds only whitespace and comments; tail is
// then empty.
func (e *engine) prepare(sql string) (stmt uintptr, tail string, rc int32) {
	z, err := libc.CString(sql)
	if err != nil {
		return 0, "", 1
	}
	defer libc.Xfree(e.tls, z)

	pstmt := new(uintptr)
	ptail := new(uintptr)
	rc = sqlite.Xsqlite3_prepare_v2(e.tls, e.db, z, -1, uintptr(unsafe.Pointer(pstmt)), uintptr(unsafe.Pointer(ptail)))
	runtime.KeepAlive(pstmt)
	runtime.KeepAlive(ptail)
	if rc != resOK {
		return 0, "", rc
	}
	stmt = *pstmt
	if stmt == 0 {
		return 0, "", resOK
	}
	off := int(*ptail - z)
	if off < 0 || off > len(sql) {
		off = len(sql)
	}
	return stmt, sql[off:], resOK
}

func (e *engine) finalize(stmt uintptr) {
	sqlite.Xsqlite3_finalize(e.tls, stmt)
}

func (e *engine) step(stmt uintptr) int32 {
	return sqlite.Xsqlite3_step(e.tls, stmt)
}

func (e *engine) columnCount(stmt uintptr) int {
	return int(sqlite.Xsqlite3_column_count(e.tls, stmt))
}

// columnName returns the name the statement gives column i, which the shell
// prints in header mode.
func (e *engine) columnName(stmt uintptr, i int) string {
	return libc.GoString(sqlite.Xsqlite3_column_name(e.tls, stmt, int32(i)))
}

// column returns column i as SQLite holds it: the raw bytes (a BLOB keeps its
// full length, text keeps everything up to its byte count), its storage class
// and whether it is NULL.
func (e *engine) column(stmt uintptr, i int) (raw []byte, typ int32, isNull bool) {
	col := int32(i)
	typ = sqlite.Xsqlite3_column_type(e.tls, stmt, col)
	if typ == typeNull {
		return nil, typ, true
	}
	n := int(sqlite.Xsqlite3_column_bytes(e.tls, stmt, col))
	if n <= 0 {
		return nil, typ, false
	}
	var p uintptr
	if typ == typeBlob {
		p = sqlite.Xsqlite3_column_blob(e.tls, stmt, col)
	} else {
		p = sqlite.Xsqlite3_column_text(e.tls, stmt, col)
	}
	if p == 0 {
		return nil, typ, false
	}
	// libc.GoBytes is a view on SQLite's memory, not a copy: a buffered row
	// would change under us when the next step reuses the page. Copy it.
	b := append([]byte(nil), libc.GoBytes(p, n)...)
	return b, typ, false
}

// version and sourceID are what -version and .version print.
func version() string {
	tls := libc.NewTLS()
	defer tls.Close()
	return fmt.Sprintf("%s %s (64-bit)", libc.GoString(sqlite.Xsqlite3_libversion(tls)), libc.GoString(sqlite.Xsqlite3_sourceid(tls)))
}
