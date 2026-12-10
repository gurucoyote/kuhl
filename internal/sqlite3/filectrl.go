package sqlite3

import (
	"fmt"
	"io"
	"runtime"
	"strconv"
	"strings"
	"unsafe"

	sqlite "modernc.org/sqlite/lib"
)

// fileControl passes one SQLITE_FCNTL_* call to the engine with a pointer to
// an int64 or to a text buffer, whichever the control expects.
func (e *engine) fileControl(op int32, pArg uintptr) int32 {
	return sqlite.Xsqlite3_file_control(e.tls, e.db, uintptr(unsafe.Pointer(&mainDBName[0])), op, pArg)
}

var mainDBName = [5]byte{'m', 'a', 'i', 'n', 0}

// fcKind says what an argument and an answer look like for one file-control.
type fcKind int

const (
	fcReadInt  fcKind = iota // no argument, prints the current number
	fcSetInt                 // number argument, prints the number afterwards
	fcSetQuiet               // number argument, prints nothing
	fcBool                   // optional boolean, prints the number afterwards
	fcText                   // no argument, prints a string
)

// fcOp is one entry of the reference's table; the names and their argument
// placeholders are the ones the reference prints for ".filectrl" (measured,
// docs/measurements.md).
type fcOp struct {
	name  string
	arg   string // argument placeholder as the reference shows it
	op    int32
	kind  fcKind
	usage string // the usage line the reference prints, without ".filectrl "
}

var fcOps = []fcOp{
	{"chunk_size", "SIZE", sqlite.SQLITE_FCNTL_CHUNK_SIZE, fcSetQuiet, "chunk_size SIZE"},
	{"data_version", "", sqlite.SQLITE_FCNTL_DATA_VERSION, fcReadInt, "data_version "},
	{"has_moved", "", sqlite.SQLITE_FCNTL_HAS_MOVED, fcReadInt, "has_moved "},
	{"lock_timeout", "MILLISEC", sqlite.SQLITE_FCNTL_LOCK_TIMEOUT, fcSetQuiet, "lock_timeout MILLISEC"},
	{"persist_wal", "[BOOLEAN]", sqlite.SQLITE_FCNTL_PERSIST_WAL, fcBool, "persist_wal [BOOLEAN]"},
	{"psow", "[BOOLEAN]", sqlite.SQLITE_FCNTL_POWERSAFE_OVERWRITE, fcBool, "psow [BOOLEAN]"},
	{"reserve_bytes", "[N]", sqlite.SQLITE_FCNTL_RESERVE_BYTES, fcSetInt, "reserve_bytes [N]"},
	{"size_limit", "[LIMIT]", sqlite.SQLITE_FCNTL_SIZE_LIMIT, fcSetInt, "size_limit [LIMIT]"},
	{"tempfilename", "", sqlite.SQLITE_FCNTL_TEMPFILENAME, fcText, "tempfilename "},
}

// dotFileCtrl answers ".filectrl NAME [ARG]": it reads and writes one of the
// engine's file controls. The answers follow the reference: the value after the
// call on standard output, a usage line on standard output with exit 1, an
// unknown name on standard error with exit 0.
func (p *printer) dotFileCtrl(args []string, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "--help" {
		p.w.WriteString("Available file-controls:\n")
		for _, o := range fcOps {
			p.w.WriteString("  .filectrl " + o.name + " " + o.arg + "\n")
		}
		if len(args) == 0 {
			return 1
		}
		return 0
	}
	var found *fcOp
	for i := range fcOps {
		if fcOps[i].name == args[0] {
			found = &fcOps[i]
			break
		}
	}
	if found == nil {
		fmt.Fprintf(stderr, "Error: unknown file-control: %s\n", args[0])
		fmt.Fprintln(stderr, `Use ".filectrl --help" for help`)
		return 0
	}

	// One 8-byte cell covers every numeric control; the text control gets a
	// separate buffer.
	cell := make([]int64, 1)
	ptr := uintptr(unsafe.Pointer(&cell[0]))
	argc := len(args) - 1

	usage := func() int {
		p.w.WriteString("Usage: .filectrl " + found.usage + "\n")
		return 1
	}

	switch found.kind {
	case fcReadInt:
		if argc != 0 {
			return usage()
		}
	case fcSetInt, fcSetQuiet:
		if argc > 1 || (argc == 0 && found.kind == fcSetQuiet) {
			return usage()
		}
		if argc == 1 {
			n, ok := atoiStrict(args[1])
			if !ok {
				return usage()
			}
			cell[0] = n
		}
	case fcBool:
		if argc > 1 {
			return usage()
		}
		if argc == 1 {
			on, ok := parseBool(args[1])
			if !ok {
				fmt.Fprintf(stderr, "ERROR: Not a boolean value: %q. Assuming \"no\".\n", args[1])
				on = false
			}
			cell[0] = 0
			if on {
				cell[0] = 1
			}
		}
	case fcText:
		if argc != 0 {
			return usage()
		}
		buf := make([]byte, 4096)
		rc := p.e.fileControl(found.op, uintptr(unsafe.Pointer(&buf[0])))
		runtime.KeepAlive(buf)
		if rc != resOK {
			fmt.Fprintf(stderr, ".filectrl %s: not implemented by this engine (result code %d)\n", found.name, rc)
			return 0
		}
		name := string(cutNUL(buf))
		p.w.WriteString(name + "\n")
		return 0
	}

	rc := p.e.fileControl(found.op, ptr)
	runtime.KeepAlive(cell)
	if rc != resOK {
		// The Go VFS behind the engine answers only some of the controls
		// (measured: size_limit and lock_timeout come back with a result code
		// the file layer raises). Saying so beats printing a number nobody
		// produced; docs/design/sqlite3.md keeps the deviation.
		fmt.Fprintf(stderr, ".filectrl %s: not implemented by this engine (result code %d)\n", found.name, rc)
		return 0
	}
	if found.kind == fcSetQuiet {
		return 0
	}
	p.w.WriteString(strconv.FormatInt(cell[0], 10) + "\n")
	return 0
}

// atoiStrict reads a whole decimal number, the way the shell reads an integer
// argument of a file-control.
func atoiStrict(s string) (int64, bool) {
	if s == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// parseBool reads the boolean spellings the shell accepts: on, yes and 1 for
// true, off, no and 0 for false, compared without case. "true" is NOT accepted
// by the reference (measured), so it is not accepted here either.
func parseBool(s string) (bool, bool) {
	switch strings.ToLower(s) {
	case "on", "yes", "1":
		return true, true
	case "off", "no", "0":
		return false, true
	}
	return false, false
}
