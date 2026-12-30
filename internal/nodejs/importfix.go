package nodejs

import (
	"maps"
	"slices"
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

// installDynamicImportStub defines the functions the rewrite calls.
//
// import() resolves through the loader: a core module or a package that loads
// already loads the same way for both, and the result is shaped like a module
// namespace ({ default: exports, ...named }, keys sorted as node lists them);
// ms tells an ES module's namespace from CommonJS exports. A module graph with
// top-level await goes through importESM instead (esmgraph.go).
//
// Every module gets its own __kuhlImport bound to its directory (see the
// wrapper in compileModule), so a relative specifier resolves against the
// calling file, not against the entry script, as in node. The global name
// stays for code evaluated outside a module.
func installDynamicImportStub(vm *goja.Runtime, ms *moduleSystem) {
	installFileURLs(vm)
	_ = vm.Set(dynamicImportName, ms.importFunc(""))
	_ = vm.Set("__kuhlImportFor", func(call goja.FunctionCall) goja.Value {
		return ms.importFunc(call.Argument(0).String())
	})
	// esbuild's __toESM helper gets isNodeMode=1 for static imports in its
	// CommonJS output, which wraps default around whatever require returned.
	// That is right for CommonJS exports but wrong for an ES module namespace
	// (require(esm) shows default as the module's default export); the helper
	// asks this whether the object came from our ESM loader.
	_ = vm.Set("__kuhlIsESMNamespace", func(v goja.Value) bool {
		obj, ok := v.(*goja.Object)
		return ok && ms.esmNamespaces[obj]
	})
	// new Function("file", "return import(file)") is how bundlers keep a
	// dynamic import out of their own transform (Vite 2 does exactly this).
	// The constructor's source is code too, so it takes the same rewrite;
	// without it goja fails to parse the import keyword. Its __kuhlImport is
	// the global one, which resolves a file URL or an absolute path as given.
	// async function has a constructor of its own, reached through a prototype.
	for _, src := range []string{"Function", "(async function () {}).constructor", "(function* () {}).constructor"} {
		orig, err := vm.RunString(src)
		if err != nil {
			panic(err)
		}
		wrapFunctionConstructor(vm, orig.(*goja.Object))
	}
}

// wrapFunctionConstructor puts a constructor that rewrites import() in the place
// of orig. It is a native one, so new, a plain call and a subclass work, and
// (function () {}).constructor === Function stays true.
func wrapFunctionConstructor(vm *goja.Runtime, orig *goja.Object) {
	name := orig.Get("name")
	proto := orig.Get("prototype").(*goja.Object)
	var wrapped *goja.Object
	wrapped = vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		args := slices.Clone(call.Arguments)
		if last := len(args) - 1; last >= 0 {
			args[last] = vm.ToValue(rewriteDynamicImport(args[last].String()))
		}
		fn, err := vm.New(orig, args...)
		if err != nil {
			panic(err)
		}
		if call.NewTarget != nil && call.NewTarget != wrapped {
			if p, ok := call.NewTarget.Get("prototype").(*goja.Object); ok {
				_ = fn.SetPrototype(p)
			}
		}
		return fn
	}).(*goja.Object)
	_ = wrapped.DefineDataProperty("name", name, goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = wrapped.DefineDataProperty("length", vm.ToValue(1), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	_ = wrapped.DefineDataProperty("prototype", proto, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	_ = proto.DefineDataProperty("constructor", wrapped, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	if name.String() == "Function" {
		_ = vm.GlobalObject().DefineDataProperty("Function", wrapped, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	} else {
		_ = wrapped.SetPrototype(vm.Get("Function").(*goja.Object))
	}
}

// hideInternals takes kuhl's own globals out of Object.keys(globalThis) and
// for in, where leak checks of test runners and environment copies find them.
func hideInternals(vm *goja.Runtime) {
	global := vm.GlobalObject()
	for _, name := range global.Keys() {
		if strings.HasPrefix(name, "__kuhl") {
			_ = global.DefineDataProperty(name, global.Get(name), goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
		}
	}
}

// importFunc is __kuhlImport bound to one module directory; an empty dir means
// the global require, which is how evaluated code without a module reaches it.
func (ms *moduleSystem) importFunc(baseDir string) goja.Value {
	vm := ms.rt
	return vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return ms.importSpec(call.Argument(0).String(), baseDir)
	})
}

func (ms *moduleSystem) importSpec(spec, baseDir string) goja.Value {
	vm := ms.rt
	p, resolve, reject := vm.NewPromise()
	settled := false
	fail := func(reason goja.Value) {
		if settled {
			return
		}
		settled = true
		importCode(reason)
		if err := reject(reason); err != nil {
			panic(err)
		}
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
				fail(moduleNotFound(vm, spec, v))
			default:
				fail(vm.ToValue(v))
			}
		}()
		dir := baseDir
		if dir == "" {
			dir = cwd()
		}
		loaded, loadErr = ms.loadMode(spec, dir, true)
	}()
	if e, ok := loadErr.(*esmError); ok && e.rec != nil {
		return vm.ToValue(ms.importESM(e.rec))
	}
	if loadErr != nil {
		// A failed require answers with an error, not a panic: a promise that
		// is neither resolved nor rejected would hang forever.
		if ex, ok := loadErr.(*goja.Exception); ok {
			fail(ex.Value())
		} else {
			fail(moduleNotFound(vm, spec, loadErr))
		}
		return vm.ToValue(p)
	}
	if loaded == nil {
		return vm.ToValue(p)
	}
	if err := resolve(ms.importNamespace(loaded)); err != nil {
		panic(err)
	}
	return vm.ToValue(p)
}

// importCode corrects the code of a failed import: node answers import() with
// ERR_MODULE_NOT_FOUND where require() says MODULE_NOT_FOUND; the message stays
// the one the loader wrote.
func importCode(reason goja.Value) {
	if obj, ok := reason.(*goja.Object); ok {
		if c := obj.Get("code"); c != nil && !goja.IsUndefined(c) && c.String() == "MODULE_NOT_FOUND" {
			_ = obj.Set("code", "ERR_MODULE_NOT_FOUND")
		}
	}
}

// importError is moduleNotFound for an import.
func importError(vm *goja.Runtime, spec string, cause error) *goja.Object {
	obj := moduleNotFound(vm, spec, cause)
	importCode(obj)
	return obj
}

// importNamespace is what an import sees of a module that loaded synchronously.
func (ms *moduleSystem) importNamespace(loaded goja.Value) *goja.Object {
	vm := ms.rt
	ns := vm.NewObject()
	obj, _ := loaded.(*goja.Object)
	if seen := ms.importNamespaces[obj]; seen != nil {
		return seen
	}
	if obj != nil && ms.esmNamespaces[obj] {
		ms.importNamespaces[obj] = ns // every import gets the same object
		// An ES module: its namespace is the answer, default export
		// included, and the require(esm) marker stays behind. Accessors
		// keep `export let` live, as in node.
		keys := slices.DeleteFunc(obj.Keys(), func(k string) bool { return k == "__esModule" })
		slices.Sort(keys)
		for _, key := range keys {
			name := key
			getter := vm.ToValue(func(goja.FunctionCall) goja.Value { return obj.Get(name) })
			_ = ns.DefineAccessorProperty(name, getter, nil, goja.FLAG_FALSE, goja.FLAG_TRUE)
		}
	} else {
		// CommonJS: default is module.exports, beside it the named
		// exports, including a Babel/tsc __esModule marker even when it
		// is not enumerable (node 22.20.0: ["__esModule","a","default"]).
		named := map[string]goja.Value{"default": loaded}
		if obj != nil {
			for _, key := range obj.Keys() {
				if key != "default" {
					named[key] = obj.Get(key)
				}
			}
			if slices.Contains(obj.GetOwnPropertyNames(), "__esModule") {
				named["__esModule"] = obj.Get("__esModule")
			}
		}
		for _, key := range slices.Sorted(maps.Keys(named)) {
			_ = ns.Set(key, named[key])
		}
	}
	return ns
}

// rewriteDynamicImport turns import( into __kuhlImport( where it is code.
//
// It is a scanner, not a parser. It knows the three ways to write text, the two
// ways to write a comment, regular expressions (a quote in /["']/ opens no
// string), and one piece of grammar: inside a template literal a ${ ... } holds
// code again, so the scan steps in and out of it.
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
	// prev is the last byte of code that is neither space nor comment; it decides
	// whether a slash divides or opens a regular expression. parens remembers for
	// every open ( whether it belongs to if, while, for or with, and headClosed
	// says it for the ) that closed last.
	prev := -1
	var parens []bool
	headClosed := false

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
				prev = i - 1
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
				prev = i
				i++
				state = code
				continue
			}
			if c == '$' && i+1 < n && src[i+1] == '{' {
				b.WriteString("${")
				i += 2
				state = code
				tplExprs = append(tplExprs, 0)
				prev = i - 1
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
		if c == '/' && regexAllowed(src, prev, headClosed) {
			if end := regexEnd(src, i); end > 0 {
				b.WriteString(src[i:end])
				prev = end - 1
				i = end
				continue
			}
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
					prev = after - 1
					i = after
					continue
				}
			}
		}

		switch c {
		case '(':
			switch wordBefore(src, prev) {
			case "if", "while", "for", "with":
				parens = append(parens, true)
			default:
				parens = append(parens, false)
			}
		case ')':
			if top := len(parens) - 1; top >= 0 {
				headClosed = parens[top]
				parens = parens[:top]
			}
		}
		if c != ' ' && c != '\t' && c != '\r' && c != '\n' {
			prev = i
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

// regexAllowed reports whether a slash after the code byte at prev opens a
// regular expression. After a value it divides. A } is read as the end of a
// block: dividing an object literal is legal, but nobody writes it.
func regexAllowed(src string, prev int, headClosed bool) bool {
	if prev < 0 {
		return true
	}
	switch c := src[prev]; {
	case c == ')':
		return headClosed
	case c == ']' || c == '.' || c == '"' || c == '\'' || c == '`':
		return false
	case c == '+' || c == '-':
		return prev == 0 || src[prev-1] != c // a++ / 2
	case isIdentByte(c):
		switch wordBefore(src, prev) {
		case "return", "typeof", "case", "in", "instanceof", "delete", "void", "throw", "new", "else", "do", "yield", "await":
			return true
		}
		return false
	}
	return true
}

// wordBefore returns the word that ends at prev, or "" when there is none or it
// is a property name (a.return).
func wordBefore(src string, prev int) string {
	start := prev + 1
	for start > 0 && isIdentByte(src[start-1]) {
		start--
	}
	if start > 0 && src[start-1] == '.' {
		return ""
	}
	return src[start : prev+1]
}

// regexEnd returns the index after the closing slash of the regular expression
// at i, or 0 when the line ends first: then the slash was a division after all.
func regexEnd(src string, i int) int {
	inClass := false
	for j := i + 1; j < len(src); j++ {
		switch src[j] {
		case '\\':
			j++
		case '\n':
			return 0
		case '[':
			inClass = true
		case ']':
			inClass = false
		case '/':
			if !inClass {
				return j + 1
			}
		}
	}
	return 0
}

func isIdentByte(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
}
