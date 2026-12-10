package nodejs

// node:sqlite over the engine in internal/sqlite3 (modernc.org/sqlite, no CGO).
// Bridge: globalThis.__kuhlSqlite.
//
// Everything here is synchronous on purpose: node's DatabaseSync and
// StatementSync are synchronous, and every call stays inside the loop, so no
// goja value crosses a goroutine boundary.
//
// Errors travel as an envelope ({__error, code, message, errcode}); the JS
// side throws an Error carrying those properties, the way node reports them.
// Rows travel as {types, values}: the type letter per column ("n" null, "i"
// integer as decimal digits, "f" float, "s" text, "b" blob), so a 64-bit
// integer never passes through a double.

import (
	"math/big"

	"github.com/dop251/goja"

	"github.com/gurucoyote/kuhl/internal/sqlite3"
)

type sqliteBridge struct {
	conns map[int]*sqlite3.Conn
	stmts map[int]*sqlite3.Stmt
	stmtC map[int]int
	next  int
}

func (b *sqliteBridge) id() int {
	b.next++
	return b.next
}

func installSQLite(rt *goja.Runtime) {
	b := &sqliteBridge{conns: map[int]*sqlite3.Conn{}, stmts: map[int]*sqlite3.Stmt{}, stmtC: map[int]int{}}

	fail := func(err error) goja.Value {
		code := "ERR_SQLITE_ERROR"
		errcode := 1
		msg := err.Error()
		if e, ok := err.(*sqlite3.Error); ok {
			errcode = e.Code
			msg = e.Msg
		}
		obj := rt.NewObject()
		_ = obj.Set("__error", true)
		_ = obj.Set("code", code)
		_ = obj.Set("message", msg)
		_ = obj.Set("errcode", errcode)
		return obj
	}

	conn := func(v goja.Value) *sqlite3.Conn { return b.conns[int(v.ToInteger())] }
	stmt := func(v goja.Value) *sqlite3.Stmt { return b.stmts[int(v.ToInteger())] }

	_ = rt.Set("__kuhlSqlite", map[string]any{
		"open": func(call goja.FunctionCall) goja.Value {
			path := arg(call, 0).String()
			readOnly := call.Argument(1).ToBoolean()
			c, err := sqlite3.OpenModule(path, readOnly)
			if err != nil {
				return fail(err)
			}
			id := b.id()
			b.conns[id] = c
			return rt.ToValue(id)
		},
		"close": func(call goja.FunctionCall) goja.Value {
			id := int(call.Argument(0).ToInteger())
			for sid, cid := range b.stmtC {
				if cid == id {
					b.stmts[sid].Close()
					delete(b.stmts, sid)
					delete(b.stmtC, sid)
				}
			}
			if c, ok := b.conns[id]; ok {
				_ = c.Close()
				delete(b.conns, id)
			}
			return goja.Null()
		},
		"isOpen": func(call goja.FunctionCall) goja.Value {
			c := conn(call.Argument(0))
			return rt.ToValue(c != nil && c.IsOpen())
		},
		"exec": func(call goja.FunctionCall) goja.Value {
			c := conn(call.Argument(0))
			if c == nil {
				return fail(&sqlite3.Error{Code: 1, Msg: "database is not open"})
			}
			if err := c.Exec(arg(call, 1).String()); err != nil {
				return fail(err)
			}
			return goja.Null()
		},
		"changes": func(call goja.FunctionCall) goja.Value {
			if c := conn(call.Argument(0)); c != nil {
				return rt.ToValue(c.Changes())
			}
			return rt.ToValue(0)
		},
		"lastInsertRowid": func(call goja.FunctionCall) goja.Value {
			if c := conn(call.Argument(0)); c != nil {
				return rt.ToValue(c.LastInsertRowid())
			}
			return rt.ToValue(0)
		},
		"location": func(call goja.FunctionCall) goja.Value {
			if c := conn(call.Argument(0)); c != nil {
				return rt.ToValue(c.Location(arg(call, 1).String()))
			}
			return rt.ToValue("")
		},
		"backup": func(call goja.FunctionCall) goja.Value {
			c := conn(call.Argument(0))
			if c == nil {
				return fail(&sqlite3.Error{Code: 1, Msg: "database is not open"})
			}
			if err := c.Backup(arg(call, 1).String()); err != nil {
				return fail(err)
			}
			return goja.Null()
		},
		"prepare": func(call goja.FunctionCall) goja.Value {
			cid := int(call.Argument(0).ToInteger())
			c := b.conns[cid]
			if c == nil {
				return fail(&sqlite3.Error{Code: 1, Msg: "database is not open"})
			}
			st, err := c.Prepare(arg(call, 1).String())
			if err != nil {
				return fail(err)
			}
			sid := b.id()
			b.stmts[sid] = st
			b.stmtC[sid] = cid
			names := make([]string, st.NumParams())
			for i := 1; i <= st.NumParams(); i++ {
				names[i-1] = st.ParamName(i)
			}
			obj := rt.NewObject()
			_ = obj.Set("id", sid)
			_ = obj.Set("params", rt.ToValue(names))
			_ = obj.Set("sourceSQL", st.SourceSQL())
			_ = obj.Set("expandedSQL", st.ExpandedSQL())
			return obj
		},
		"finalize": func(call goja.FunctionCall) goja.Value {
			sid := int(call.Argument(0).ToInteger())
			if st, ok := b.stmts[sid]; ok {
				st.Close()
				delete(b.stmts, sid)
				delete(b.stmtC, sid)
			}
			return goja.Null()
		},
		"bind": func(call goja.FunctionCall) goja.Value {
			st := stmt(call.Argument(0))
			if st == nil {
				return fail(&sqlite3.Error{Code: 1, Msg: "statement is not open"})
			}
			v, err := bindArg(rt, call.Argument(2))
			if err != nil {
				return fail(err)
			}
			if err := st.BindIndex(int(call.Argument(1).ToInteger()), v); err != nil {
				return fail(err)
			}
			return goja.Null()
		},
		// bindName binds ":name", "@name" or "$name". It answers false when the
		// statement has no such parameter, which node reports as an error only
		// when bare names are disabled.
		"bindName": func(call goja.FunctionCall) goja.Value {
			st := stmt(call.Argument(0))
			if st == nil {
				return fail(&sqlite3.Error{Code: 1, Msg: "statement is not open"})
			}
			idx := st.ParamIndex(arg(call, 1).String())
			if idx == 0 {
				return rt.ToValue(false)
			}
			v, err := bindArg(rt, call.Argument(2))
			if err != nil {
				return fail(err)
			}
			if err := st.BindIndex(idx, v); err != nil {
				return fail(err)
			}
			return rt.ToValue(true)
		},
		"step": func(call goja.FunctionCall) goja.Value {
			st := stmt(call.Argument(0))
			if st == nil {
				return fail(&sqlite3.Error{Code: 1, Msg: "statement is not open"})
			}
			row, err := st.Step()
			if err != nil {
				return fail(err)
			}
			return rt.ToValue(row)
		},
		"inTransaction": func(call goja.FunctionCall) goja.Value {
			if c := conn(call.Argument(0)); c != nil {
				return rt.ToValue(c.InTransaction())
			}
			return rt.ToValue(false)
		},
		"expanded": func(call goja.FunctionCall) goja.Value {
			st := stmt(call.Argument(0))
			if st == nil {
				return rt.ToValue("")
			}
			return rt.ToValue(st.ExpandedSQL())
		},
		"reset": func(call goja.FunctionCall) goja.Value {
			if st := stmt(call.Argument(0)); st != nil {
				st.Reset()
			}
			return goja.Null()
		},
		"columnNames": func(call goja.FunctionCall) goja.Value {
			if st := stmt(call.Argument(0)); st != nil {
				return rt.ToValue(st.ColumnNames())
			}
			return rt.ToValue([]string{})
		},
		"row": func(call goja.FunctionCall) goja.Value {
			st := stmt(call.Argument(0))
			if st == nil {
				return fail(&sqlite3.Error{Code: 1, Msg: "statement is not open"})
			}
			n := st.ColumnCount()
			types := make([]string, n)
			values := make([]any, n)
			for i := 0; i < n; i++ {
				v := st.Value(i)
				switch v.Kind {
				case sqlite3.KindNull:
					types[i] = "n"
				case sqlite3.KindInt:
					types[i] = "i"
					values[i] = formatInt(v.Int)
				case sqlite3.KindFloat:
					types[i] = "f"
					values[i] = v.Float
				case sqlite3.KindText:
					types[i] = "s"
					values[i] = v.Text
				case sqlite3.KindBlob:
					types[i] = "b"
					values[i] = rt.NewArrayBuffer(v.Blob)
				}
			}
			obj := rt.NewObject()
			_ = obj.Set("types", rt.ToValue(types))
			_ = obj.Set("values", rt.ToValue(values))
			return obj
		},
	})
}

// formatInt writes an int64 as decimal digits, so JS can build a BigInt from
// it without a lossy double in between.
func formatInt(v int64) string {
	return big.NewInt(v).String()
}

// bindArg reads one JS value as a bindable parameter: null/undefined, number
// (integral numbers as int64), bigint, string, boolean, Buffer or typed array.
func bindArg(rt *goja.Runtime, v goja.Value) (sqlite3.Value, error) {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return sqlite3.NullValue(), nil
	}
	switch x := v.Export().(type) {
	case string:
		return sqlite3.TextValue(x), nil
	case bool:
		if x {
			return sqlite3.IntValue(1), nil
		}
		return sqlite3.IntValue(0), nil
	case int64:
		return sqlite3.IntValue(x), nil
	case float64:
		if x == float64(int64(x)) {
			return sqlite3.IntValue(int64(x)), nil
		}
		return sqlite3.FloatValue(x), nil
	case *big.Int:
		if x.IsInt64() {
			return sqlite3.IntValue(x.Int64()), nil
		}
		return sqlite3.Value{}, &sqlite3.Error{Code: 1, Msg: "ERR_OUT_OF_RANGE: the value does not fit a 64-bit integer"}
	default:
		if b := argBytes(rt, v); b != nil {
			return sqlite3.BlobValue(b), nil
		}
		return sqlite3.NullValue(), nil
	}
}
