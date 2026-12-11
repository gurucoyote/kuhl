package nodejs

import (
	"strings"

	"github.com/dop251/goja"
)

// goja's parser has no dynamic import: `await import("x")` is a syntax error, and
// a syntax error in one module makes the whole file unparsable - even when the
// branch that contains it is never taken. playwright-core's bundle has one such
// line (Kerberos proxy authentication), and that alone kept it from loading.
//
// So the loader renames the call to __kuhlImport. Same shape, same argument, and
// it answers a rejected promise that says what is missing. A script that reaches
// that branch learns the truth; every other path runs. Rewriting a language
// construct in the loader is a sharp tool, so the rewrite walks the source and
// only touches the word outside strings, comments and template text.
const dynamicImportName = "__kuhlImport"

// installDynamicImportStub defines the function the rewrite calls.
//
// import() resolves through require(): a core module or a package that loads
// already loads the same way for both, and the result is shaped like a module
// namespace ({ default: exports, ...named }). What it is not is an ES module
// graph - import() of a file with its own bindings still goes through the
// require path, and a top-level await in it is refused.
func installDynamicImportStub(vm *goja.Runtime) {
	_ = vm.Set(dynamicImportName, func(call goja.FunctionCall) goja.Value {
		spec := call.Argument(0).String()
		p, resolve, reject := vm.NewPromise()
		settled := false
		fail := func(reason goja.Value) {
			if settled {
				return
			}
			settled = true
			// node answers a failed import() with ERR_MODULE_NOT_FOUND where
			// require() says MODULE_NOT_FOUND; the message stays the one the
			// loader wrote.
			if reason != nil && !goja.IsUndefined(reason) && !goja.IsNull(reason) {
				if obj, ok := reason.(*goja.Object); ok {
					if c := obj.Get("code"); c != nil && !goja.IsUndefined(c) && c.String() == "MODULE_NOT_FOUND" {
						_ = obj.Set("code", "ERR_MODULE_NOT_FOUND")
					}
				}
			}
			if err := reject(reason); err != nil {
				panic(err)
			}
		}
		reqVal := vm.GlobalObject().Get("require")
		req, ok := goja.AssertFunction(reqVal)
		if !ok {
			fail(vm.NewGoError(&dynamicImportError{spec: spec}))
			return vm.ToValue(p)
		}
		var loaded goja.Value
		var loadErr error
		func() {
			defer func() {
				r := recover()
				if r == nil {
					return
				}
				// require() panics with a JavaScript error object; a Go error is
				// turned into one so the promise rejects with something usable.
				switch v := r.(type) {
				case *goja.Exception:
					fail(v.Value())
				case error:
					fail(vm.NewGoError(v))
				default:
					fail(vm.ToValue(v))
				}
			}()
			loaded, loadErr = req(goja.Undefined(), vm.ToValue(spec))
		}()
		if loadErr != nil {
			// A failed require answers with an error, not a panic: a promise that
			// is neither resolved nor rejected would hang forever.
			if ex, ok := loadErr.(*goja.Exception); ok {
				fail(ex.Value())
			} else {
				fail(vm.NewGoError(loadErr))
			}
			return vm.ToValue(p)
		}
		if loaded == nil {
			return vm.ToValue(p)
		}
		ns := vm.NewObject()
		_ = ns.Set("default", loaded)
		if obj, ok := loaded.(*goja.Object); ok {
			if _, isNamespace := esmNamespaces.Load(obj); isNamespace {
				// An ES module: its namespace is the answer, default export
				// included, and the require(esm) marker stays behind. Accessors
				// keep `export let` live, as in node.
				_ = ns.Delete("default")
				for _, key := range obj.Keys() {
					if key == "__esModule" {
						continue
					}
					name := key
					getter := vm.ToValue(func(goja.FunctionCall) goja.Value { return obj.Get(name) })
					_ = ns.DefineAccessorProperty(name, getter, nil, goja.FLAG_FALSE, goja.FLAG_TRUE)
				}
				if err := resolve(ns); err != nil {
					panic(err)
				}
				return vm.ToValue(p)
			}
			for _, key := range obj.Keys() {
				// Not "default" (set above) and not "__esModule": that marker
				// belongs to require(esm) and node's import() namespace does
				// not carry it (measured with node 22.20.0: Object.keys is
				// ["a","default"], not ["__esModule","a","default"]).
				if key == "default" || key == "__esModule" {
					continue
				}
				_ = ns.Set(key, obj.Get(key))
			}
		}
		if err := resolve(ns); err != nil {
			panic(err)
		}
		return vm.ToValue(p)
	})
}

type dynamicImportError struct {
	spec string
}

func (e *dynamicImportError) Error() string {
	return "dynamic import is not available in kuhl (import(" + quoteJS(e.spec) + ")); require() works for the same package"
}

func quoteJS(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}

// rewriteDynamicImport turns import( into __kuhlImport( where it is code.
//
// It is a scanner, not a parser. It knows the three ways to write text, the two
// ways to write a comment, and one piece of grammar: inside a template literal a
// ${ ... } holds code again, so the scan steps in and out of it.
func rewriteDynamicImport(src string) string {
	if !strings.Contains(src, "import") {
		return src
	}
	var b strings.Builder
	b.Grow(len(src) + 16)
	n := len(src)
	i := 0

	const (
		code = iota
		inSingle
		inDouble
		inTemplate
	)
	state := code
	// tplExprs holds one entry per open ${ ... }: the brace depth inside it. A
	// stack, not a counter: a template inside an expression opens its own.
	var tplExprs []int

	for i < n {
		c := src[i]

		switch state {
		case inSingle, inDouble:
			quote := byte('\'')
			if state == inDouble {
				quote = '"'
			}
			if c == '\\' && i+1 < n {
				b.WriteString(src[i : i+2])
				i += 2
				continue
			}
			b.WriteByte(c)
			i++
			if c == quote {
				state = code
			}
			continue

		case inTemplate:
			if c == '\\' && i+1 < n {
				b.WriteString(src[i : i+2])
				i += 2
				continue
			}
			if c == '`' {
				b.WriteByte(c)
				i++
				state = code
				continue
			}
			if c == '$' && i+1 < n && src[i+1] == '{' {
				b.WriteString("${")
				i += 2
				state = code
				tplExprs = append(tplExprs, 0)
				continue
			}
			b.WriteByte(c)
			i++
			continue
		}

		// Code.
		if c == '/' && i+1 < n && src[i+1] == '/' {
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				b.WriteString(src[i:])
				return b.String()
			}
			b.WriteString(src[i : i+j+1])
			i += j + 1
			continue
		}
		if c == '/' && i+1 < n && src[i+1] == '*' {
			j := strings.Index(src[i+2:], "*/")
			if j < 0 {
				b.WriteString(src[i:])
				return b.String()
			}
			b.WriteString(src[i : i+2+j+2])
			i += 2 + j + 2
			continue
		}
		switch c {
		case '\'':
			b.WriteByte(c)
			i++
			state = inSingle
			continue
		case '"':
			b.WriteByte(c)
			i++
			state = inDouble
			continue
		case '`':
			b.WriteByte(c)
			i++
			state = inTemplate
			continue
		}

		if c == 'i' && strings.HasPrefix(src[i:], "import") && (i == 0 || !isIdentByte(src[i-1])) {
			after := i + len("import")
			if after >= n || !isIdentByte(src[after]) {
				k := after
				for k < n && (src[k] == ' ' || src[k] == '\t' || src[k] == '\r' || src[k] == '\n') {
					k++
				}
				if k < n && src[k] == '(' {
					b.WriteString(dynamicImportName)
					i = after
					continue
				}
			}
		}

		if c == '{' && len(tplExprs) > 0 {
			tplExprs[len(tplExprs)-1]++
		}
		if c == '}' && len(tplExprs) > 0 {
			top := len(tplExprs) - 1
			if tplExprs[top] == 0 {
				// The ${ ... } ends here: back to the template's text.
				b.WriteByte(c)
				i++
				tplExprs = tplExprs[:top]
				state = inTemplate
				continue
			}
			tplExprs[top]--
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

func isIdentByte(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
}
