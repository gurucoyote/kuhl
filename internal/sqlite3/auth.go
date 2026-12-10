package sqlite3

import (
	"fmt"
	"io"

	"modernc.org/libc"
	sqlite "modernc.org/sqlite/lib"
)

// dotAuth answers ".auth ON|OFF": it prints one line for every authorization
// decision SQLite makes while a statement is prepared, like the reference.
//
// Measured against 3.50.2 (docs/measurements.md):
//   - the lines go to the current output, one per decision, as
//     `authorizer: ACTION arg1 arg2 database trigger` with NULL for an absent
//     argument and C-quoted strings for the rest.
//   - ".auth" without an argument or with a second argument prints
//     "Usage: .auth ON|OFF" on stderr and exits 1.
//   - a word that is not a boolean prints the reference's "Not a boolean
//     value" line, switches off and exits 0.
//   - ".open" starts a new connection without an authorizer, so no lines
//     follow it until .auth is given again.
//   - the shell's own authorizer never denies: every action is answered with
//     SQLITE_OK, so .auth only observes.
func (p *printer) dotAuth(args []string, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "Usage: .auth ON|OFF")
		return 1
	}
	on, ok := parseBool(args[0])
	if !ok {
		fmt.Fprintf(stderr, "ERROR: Not a boolean value: %q. Assuming \"no\".\n", args[0])
		on = false
	}
	p.setAuthorizer(on)
	return 0
}

// setAuthorizer installs or removes the callback on the current connection.
func (p *printer) setAuthorizer(on bool) {
	if p.e == nil || p.e.db == 0 {
		return
	}
	if !on {
		sqlite.Xsqlite3_set_authorizer(p.e.tls, p.e.db, 0, 0)
		p.o.auth = false
		return
	}
	hookSet(p.e.db, p)
	// The handle is passed back as the callback's argument, which is how the
	// trampoline finds its printer.
	sqlite.Xsqlite3_set_authorizer(p.e.tls, p.e.db, funcPointer(authTrampoline), p.e.db)
	p.o.auth = true
}

// authTrampoline is the C callback. SQLite passes the database handle that was
// given to sqlite3_set_authorizer as pArg. A callback without a registered
// printer denies, so a lost registration fails closed instead of allowing
// everything.
func authTrampoline(_ *libc.TLS, db uintptr, action int32, z1, z2, zDB, zTrigger uintptr) int32 {
	p := hookGet(db)
	if p == nil {
		return int32(sqlite.SQLITE_DENY)
	}
	p.authLine(action, z1, z2, zDB, zTrigger)
	return int32(sqlite.SQLITE_OK)
}

// authLine writes one decision the way the reference does.
func (p *printer) authLine(action int32, z1, z2, zDB, zTrigger uintptr) {
	name := "unknown"
	if action >= 1 && int(action) <= len(authActionNames) {
		name = authActionNames[action-1]
	}
	p.w.WriteString("authorizer: ")
	p.w.WriteString(name)
	for _, z := range [...]uintptr{z1, z2, zDB, zTrigger} {
		p.w.WriteByte(' ')
		if z == 0 {
			p.w.WriteString("NULL")
			continue
		}
		p.w.WriteString(quoteCString(libc.GoString(z)))
	}
	p.w.WriteByte('\n')
}

// authActionNames are the action codes 1 to 33 in the reference's spelling:
// SQLITE_CREATE_INDEX first, SQLITE_RECURSIVE last.
var authActionNames = []string{
	"CREATE_INDEX", "CREATE_TABLE", "CREATE_TEMP_INDEX", "CREATE_TEMP_TABLE",
	"CREATE_TEMP_TRIGGER", "CREATE_TEMP_VIEW", "CREATE_TRIGGER", "CREATE_VIEW",
	"DELETE", "DROP_INDEX", "DROP_TABLE", "DROP_TEMP_INDEX", "DROP_TEMP_TABLE",
	"DROP_TEMP_TRIGGER", "DROP_TEMP_VIEW", "DROP_TRIGGER", "DROP_VIEW",
	"INSERT", "PRAGMA", "READ", "SELECT", "TRANSACTION", "UPDATE", "ATTACH",
	"DETACH", "ALTER_TABLE", "REINDEX", "ANALYZE", "CREATE_VTABLE", "DROP_VTABLE",
	"FUNCTION", "SAVEPOINT", "RECURSIVE",
}
