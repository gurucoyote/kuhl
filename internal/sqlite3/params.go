package sqlite3

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"modernc.org/libc"
	sqlite "modernc.org/sqlite/lib"
)

// dotParameter implements .parameter set|list|unset|clear, the named
// parameters the shell binds before running a statement.
func (p *printer) dotParameter(args []string, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "Usage: .parameter set NAME VALUE")
		fmt.Fprintln(stderr, "       .parameter unset NAME")
		fmt.Fprintln(stderr, "       .parameter list")
		fmt.Fprintln(stderr, "       .parameter clear")
		return 1
	}
	switch args[0] {
	case "set":
		if len(args) < 2 {
			fmt.Fprintln(stderr, "Usage: .parameter set NAME VALUE")
			return 1
		}
		name := args[1]
		value := ""
		if len(args) > 2 {
			value = strings.Join(args[2:], " ")
		}
		if !strings.HasPrefix(name, ":") && !strings.HasPrefix(name, "@") && !strings.HasPrefix(name, "$") {
			name = ":" + name
		}
		p.o.params[name] = value
		return 0
	case "unset":
		if len(args) < 2 {
			fmt.Fprintln(stderr, "Usage: .parameter unset NAME")
			return 1
		}
		name := args[1]
		if !strings.HasPrefix(name, ":") && !strings.HasPrefix(name, "@") && !strings.HasPrefix(name, "$") {
			name = ":" + name
		}
		delete(p.o.params, name)
		return 0
	case "clear":
		p.o.params = map[string]string{}
		return 0
	case "list":
		names := make([]string, 0, len(p.o.params))
		for n := range p.o.params {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			fmt.Fprintf(p.w, "%s = %s\n", n, p.o.params[n])
		}
		return 0
	default:
		fmt.Fprintf(stderr, "Error: unknown parameter command %q\n", args[0])
		return 1
	}
}

// bindNamed binds the current .parameter values to the statement and returns
// the C strings that must stay alive until the statement is finalized.
func (e *engine) bindNamed(stmt uintptr, params map[string]string) []uintptr {
	var held []uintptr
	for name, value := range params {
		zName, err := libc.CString(name)
		if err != nil {
			continue
		}
		idx := sqlite.Xsqlite3_bind_parameter_index(e.tls, stmt, zName)
		libc.Xfree(e.tls, zName)
		if idx == 0 {
			continue
		}
		z, err := libc.CString(value)
		if err != nil {
			continue
		}
		sqlite.Xsqlite3_bind_text(e.tls, stmt, idx, z, int32(len(value)), 0)
		held = append(held, z)
	}
	return held
}
