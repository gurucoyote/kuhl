package sqlite3

import (
	"fmt"
	"io"
	"runtime"
	"unsafe"

	"modernc.org/libc"
	"modernc.org/libc/sys/types"
	sqlite "modernc.org/sqlite/lib"
)

// dbConfig asks the engine for one SQLITE_DBCONFIG_* value, or sets it.
//
// sqlite3_db_config is variadic: the switch takes one int and one int*.
// modernc's driver builds that list the same way (libc.VaList, one 8-byte slot
// per argument), so this is the proven pattern and not a guess.
// onoff is 1 or 0 to set, -1 to read the current value; res receives the value
// that holds after the call, which is what the reference prints.
func (e *engine) dbConfig(op int32, onoff int32, res *int32) int32 {
	const vaSlot = 8
	bp := libc.Xmalloc(e.tls, types.Size_t(2*vaSlot))
	if bp == 0 {
		return sqlite.SQLITE_NOMEM
	}
	defer libc.Xfree(e.tls, bp)
	return sqlite.Xsqlite3_db_config(e.tls, e.db, op, libc.VaList(bp, onoff, uintptr(unsafe.Pointer(res))))
}

// dbConfigFlag is one row of the reference's list; the list is alphabetical
// there, and the names are the reference's names (measured, docs/measurements.md).
type dbConfigFlag struct {
	name string
	op   int32
}

var dbConfigFlags = []dbConfigFlag{
	{"attach_create", sqlite.SQLITE_DBCONFIG_ENABLE_ATTACH_CREATE},
	{"attach_write", sqlite.SQLITE_DBCONFIG_ENABLE_ATTACH_WRITE},
	{"comments", sqlite.SQLITE_DBCONFIG_ENABLE_COMMENTS},
	{"defensive", sqlite.SQLITE_DBCONFIG_DEFENSIVE},
	{"dqs_ddl", sqlite.SQLITE_DBCONFIG_DQS_DDL},
	{"dqs_dml", sqlite.SQLITE_DBCONFIG_DQS_DML},
	{"enable_fkey", sqlite.SQLITE_DBCONFIG_ENABLE_FKEY},
	{"enable_qpsg", sqlite.SQLITE_DBCONFIG_ENABLE_QPSG},
	{"enable_trigger", sqlite.SQLITE_DBCONFIG_ENABLE_TRIGGER},
	{"enable_view", sqlite.SQLITE_DBCONFIG_ENABLE_VIEW},
	{"fts3_tokenizer", sqlite.SQLITE_DBCONFIG_ENABLE_FTS3_TOKENIZER},
	{"legacy_alter_table", sqlite.SQLITE_DBCONFIG_LEGACY_ALTER_TABLE},
	{"legacy_file_format", sqlite.SQLITE_DBCONFIG_LEGACY_FILE_FORMAT},
	{"load_extension", sqlite.SQLITE_DBCONFIG_ENABLE_LOAD_EXTENSION},
	{"no_ckpt_on_close", sqlite.SQLITE_DBCONFIG_NO_CKPT_ON_CLOSE},
	{"reset_database", sqlite.SQLITE_DBCONFIG_RESET_DATABASE},
	{"reverse_scanorder", sqlite.SQLITE_DBCONFIG_REVERSE_SCANORDER},
	{"stmt_scanstatus", sqlite.SQLITE_DBCONFIG_STMT_SCANSTATUS},
	{"trigger_eqp", sqlite.SQLITE_DBCONFIG_TRIGGER_EQP},
	{"trusted_schema", sqlite.SQLITE_DBCONFIG_TRUSTED_SCHEMA},
	{"writable_schema", sqlite.SQLITE_DBCONFIG_WRITABLE_SCHEMA},
}

// dbConfigNameWidth is the column the reference right-aligns the names in: its
// longest name, legacy_alter_table, takes 18 characters, and every name gets one
// space more.
const dbConfigNameWidth = 19

// dotDBConfig answers ".dbconfig [NAME [on|off]]": with no argument it lists the
// switches, with a name it prints the state, and with both it sets and prints
// the state that holds afterwards.
func (p *printer) dotDBConfig(args []string, stderr io.Writer) int {
	line := func(name string, on bool) {
		word := "off"
		if on {
			word = "on"
		}
		fmt.Fprintf(p.w, "%*s %s\n", dbConfigNameWidth, name, word)
	}
	state := func(f dbConfigFlag) (bool, int32) {
		var res int32
		rc := p.e.dbConfig(f.op, -1, &res)
		runtime.KeepAlive(&res)
		return res != 0, rc
	}

	if len(args) == 0 {
		for _, f := range dbConfigFlags {
			on, rc := state(f)
			if rc != resOK {
				fmt.Fprintf(stderr, ".dbconfig %s: the engine refuses the read (result code %d)\n", f.name, rc)
				continue
			}
			line(f.name, on)
		}
		return 0
	}

	name := args[0]
	var found *dbConfigFlag
	for i := range dbConfigFlags {
		if dbConfigFlags[i].name == name {
			found = &dbConfigFlags[i]
			break
		}
	}
	if found == nil {
		fmt.Fprintf(stderr, "Error: unknown dbconfig %q\n", args[0])
		fmt.Fprintln(stderr, `Enter ".dbconfig" with no arguments for a list`)
		return 0
	}
	if len(args) >= 2 {
		// The reference reads a boolean, and a number that is not zero counts
		// as on; anything else earns its error line and means off. Extra
		// arguments are ignored (measured).
		on, ok := parseBool(args[1])
		if !ok {
			if n, isNum := atoiStrict(args[1]); isNum {
				on, ok = n != 0, true
			}
		}
		if !ok {
			fmt.Fprintf(stderr, "ERROR: Not a boolean value: %q. Assuming \"no\".\n", args[1])
			on = false
		}
		onoff := int32(0)
		if on {
			onoff = 1
		}
		var res int32
		rc := p.e.dbConfig(found.op, onoff, &res)
		runtime.KeepAlive(&res)
		if rc != resOK {
			fmt.Fprintf(stderr, ".dbconfig %s: the engine refuses the setting (result code %d)\n", found.name, rc)
			return 0
		}
		line(found.name, res != 0)
		return 0
	}

	on, rc := state(*found)
	if rc != resOK {
		fmt.Fprintf(stderr, ".dbconfig %s: the engine refuses the read (result code %d)\n", found.name, rc)
		return 0
	}
	line(found.name, on)
	return 0
}
