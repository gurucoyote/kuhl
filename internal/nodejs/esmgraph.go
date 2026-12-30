package nodejs

// ES modules with top-level await. A graph without one keeps the synchronous
// path (esm.go rewrites it to CommonJS). A module that awaits at the top level,
// or imports one that does, becomes an async function instead: its imports are
// evaluated in source order, it waits for those still running, then its body
// runs. The order is that of the specification's InnerModuleEvaluation, so a
// static cycle does not deadlock. Design: docs/design/async-esm.md.

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/evanw/esbuild/pkg/api"
)

// esmRecord is one ES module of a graph that was read but did not run yet, or
// that runs asynchronously. A synchronous module leaves the table when
// loadFile takes its code; from then on m.cache answers for it.
type esmRecord struct {
	key   string // in m.cache and m.esmRecords, see moduleKey
	path  string
	src   []byte
	code  []byte // the CommonJS rewrite, for a synchronous module
	err   error  // the source does not transform
	async bool   // top-level await here or in a static import
	deps  []*esmDep

	// For an async module only:
	prog    *goja.Program
	exports []string
	ns      *goja.Object
	getters *goja.Object // exported name -> function that reads the binding
	promise *goja.Promise
	started bool
	// index, low and root find the strongly connected components (Tarjan):
	// who imports a finished cycle waits for its root, not for the member.
	index, low int
	root       *esmRecord
}

// esmDep is one static import or re-export.
type esmDep struct {
	spec  string
	key   string // of the module; empty for a core module
	err   error
	rec   *esmRecord // nil when the file is no ES module or ran already
	names []string   // imported names, checked against the exports
	// alias maps a property of __kuhlNs to an imported name that is no
	// identifier (import { "a b" as c }).
	alias map[string]string
	star  bool // export * from
	ns    *goja.Object
}

const asyncESMText = "require() cannot be used on an ESM graph with top-level await. Use import() instead."

// linkESM returns the CommonJS text of an ES module. When top-level await is
// anywhere in its static graph the answer is ERR_REQUIRE_ASYNC_MODULE, before
// any body ran; the error carries the record for import() and the entry script.
func (m *moduleSystem) linkESM(key string, src []byte) ([]byte, error) {
	rec := m.esmRecords[key]
	if rec == nil {
		rec = m.scanESM(key, src)
		m.markAsync()
	}
	if rec.async {
		return nil, &esmError{text: asyncESMText, code: "ERR_REQUIRE_ASYNC_MODULE", rec: rec}
	}
	delete(m.esmRecords, key)
	return rec.code, rec.err
}

// cjsImport finds the static imports in esbuild's CommonJS output, where each
// is a statement of its own at the start of a line. Text in a template literal
// can look the same; that costs one needless look at a file.
var cjsImport = regexp.MustCompile(`(?m)^(?:var [^ =]+ = (?:__toESM\()?|(__reExport)\([^,]+, )?require\(("(?:[^"\\\n]|\\.)*")\)`)

func (m *moduleSystem) scanESM(key string, src []byte) *esmRecord {
	absPath, _ := splitKey(key)
	rec := &esmRecord{key: key, path: absPath, src: src}
	m.esmRecords[key] = rec
	res := transformESM(absPath, src)
	if e, ok := res.err.(*esmError); ok && e.code == "ERR_REQUIRE_ASYNC_MODULE" {
		rec.async = true
		m.splitESM(rec)
		return rec
	}
	rec.code, rec.err = res.code, res.err
	for _, match := range cjsImport.FindAllSubmatch(res.code, -1) {
		var spec string
		if json.Unmarshal(match[2], &spec) == nil {
			m.addDep(rec, &esmDep{spec: spec, star: match[1] != nil})
		}
	}
	return rec
}

func (m *moduleSystem) addDep(rec *esmRecord, dep *esmDep) {
	rec.deps = append(rec.deps, dep)
	dir := filepath.Dir(rec.path)
	id, err := mapImport(dep.spec, dir, true)
	if err != nil {
		dep.err = err
		return
	}
	if _, ok := builtinName(id); ok {
		return
	}
	id, suffix, err := importTarget(id)
	if err == nil {
		id, err = m.resolveMode(id, dir, true)
	}
	if err != nil {
		dep.err = err
		return
	}
	dep.key = moduleKey(id, suffix)
	dep.rec = m.scanFile(dep.key)
}

// moduleWords is what a file nobody declared as ES module must contain to be
// one; without it the second parser is not asked.
var moduleWords = regexp.MustCompile(`(?m)^\s*(?:import|export)\b|^[^\s/*].*\b(?:import|export|await)\b`)

// scanFile is scanESM for an imported file; nil when it is no ES module or has
// been loaded already.
func (m *moduleSystem) scanFile(key string) *esmRecord {
	if rec := m.esmRecords[key]; rec != nil {
		return rec
	}
	if m.cache[key] != nil {
		return nil
	}
	absPath, _ := splitKey(key)
	esm, known := declaredFormat(absPath)
	if known && !esm {
		return nil
	}
	src, err := os.ReadFile(absPath)
	if err != nil {
		return nil // loading it reports the error
	}
	if !known && (looksCommonJS(src) || !moduleWords.Match(src) || !hasESMSyntax(absPath, src)) {
		return nil
	}
	return m.scanESM(key, src)
}

// looksCommonJS saves parsing a large CommonJS bundle twice.
//
// shortcut: an undeclared ES module that names module.exports in a string, has
// no import or export at the start of a line and awaits at the top level is
// refused with ERR_REQUIRE_ASYNC_MODULE; naming it .mjs helps.
func looksCommonJS(src []byte) bool {
	if !bytes.Contains(src, []byte("module.exports")) && !bytes.Contains(src, []byte("Object.defineProperty(exports")) {
		return false
	}
	for _, word := range []string{"import", "export"} {
		if bytes.HasPrefix(src, []byte(word)) || bytes.Contains(src, []byte("\n"+word)) {
			return false
		}
	}
	return true
}

// markAsync carries "async" from a module to everything that imports it.
func (m *moduleSystem) markAsync() {
	for changed := true; changed; {
		changed = false
		for _, rec := range m.esmRecords {
			if rec.async || !slices.ContainsFunc(rec.deps, func(d *esmDep) bool { return d.rec != nil && d.rec.async }) {
				continue
			}
			rec.async, changed = true, true
			m.splitESM(rec)
		}
	}
}

var (
	esmImportStmt = regexp.MustCompile(`^import (?:(.*) from )?("(?:[^"\\]|\\.)*")(?: with \{.*\})?;$`)
	esmStarStmt   = regexp.MustCompile(`^export \* from ("(?:[^"\\]|\\.)*")(?: with \{.*\})?;$`)
	cjsExportList = regexp.MustCompile(`(?m)^__export\([^,]+, \{\n((?:  .*\n)*)\}\);`)
	cjsExportName = regexp.MustCompile(`(?m)^  ("(?:[^"\\]|\\.)*"|[^\s:"]+): `)
	jsIdentifier  = regexp.MustCompile(`^[\p{L}_$][\p{L}\p{N}_$]*$`)
)

// splitESM compiles a module into an async function. esbuild does the parsing:
// its first pass prints every import and export as a statement of its own at the
// start of a line (template literals are lowered, so no string spans lines),
// and its second replaces each use of an imported name, scopes respected, with
// a property read on the exporter's namespace. That keeps bindings live.
func (m *moduleSystem) splitESM(rec *esmRecord) {
	rec.deps, rec.code = nil, nil
	normalize := func(templates bool) api.TransformResult {
		return api.Transform(stripShebang(string(rec.src)), api.TransformOptions{
			Loader:         loaderFor(rec.path),
			Format:         api.FormatESModule,
			Target:         api.ESNext,
			LegalComments:  api.LegalCommentsNone,
			Supported:      map[string]bool{"template-literal": templates},
			Define:         importMetaDefine,
			Sourcefile:     rec.path,
			Sourcemap:      api.SourceMapInline,
			SourcesContent: api.SourcesContentExclude,
		})
	}
	res := normalize(false)
	if rec.err = transformError(rec.path, res.Errors); rec.err != nil {
		return
	}
	lines, stmts := takeStatements(string(res.Code), nil)
	// A lowered tagged template calls a helper outside its function, which then
	// cannot be sent to a browser. So take the text with its templates; the
	// statements found above tell a real one from a line inside a template.
	if bytes.Contains(res.Code, []byte("__template(")) {
		kept, found := takeStatements(string(normalize(true).Code), stmts)
		if len(found) == len(stmts) {
			lines = kept
		}
	}

	define := map[string]string{}
	var getters strings.Builder
	for _, stmt := range stmts {
		dep := &esmDep{}
		if clause, ok := strings.CutPrefix(stmt, "export {"); ok {
			for _, n := range nameList(strings.TrimSuffix(clause, "};")) {
				rec.exports = append(rec.exports, n[1])
				getters.WriteString(quoteJSON(n[1]) + ": () => " + n[0] + ", ")
			}
			continue
		} else if match := esmStarStmt.FindStringSubmatch(stmt); match != nil {
			_ = json.Unmarshal([]byte(match[1]), &dep.spec)
			dep.star = true
		} else if match := esmImportStmt.FindStringSubmatch(stmt); match != nil {
			_ = json.Unmarshal([]byte(match[2]), &dep.spec)
			ns := "__kuhlNs.m" + strconv.Itoa(len(rec.deps))
			head, names, _ := strings.Cut(match[1], "{")
			for part := range strings.SplitSeq(head, ",") {
				part = strings.TrimSpace(part)
				if local, ok := strings.CutPrefix(part, "* as "); ok {
					define[local] = ns
				} else if part != "" {
					define[part] = ns + ".default"
					dep.names = append(dep.names, "default")
				}
			}
			for _, n := range nameList(strings.TrimSuffix(names, "}")) {
				if jsIdentifier.MatchString(n[0]) {
					define[n[1]] = ns + "." + n[0]
				} else {
					if dep.alias == nil {
						dep.alias = map[string]string{}
					}
					name := strings.TrimPrefix(ns, "__kuhlNs.") + "_" + strconv.Itoa(len(dep.alias))
					dep.alias[name] = n[0]
					define[n[1]] = "__kuhlNs." + name
				}
				dep.names = append(dep.names, n[0])
			}
		} else {
			rec.err = &esmError{text: "unexpected module statement: " + stmt + " (" + rec.path + ")", code: "ERR_ESM_TRANSFORM"}
			return
		}
		m.addDep(rec, dep)
	}

	// The getters come before the imports run, so that a cycle can already
	// call this module's function declarations.
	body := "async function __kuhlRun() { __kuhlExport({ " + getters.String() + "});" +
		" for (const p of __kuhlDeps()) await p; " + strings.Join(lines, "\n") + "\n}"
	res = api.Transform(body, api.TransformOptions{
		Loader:         api.LoaderJS,
		Target:         api.ES2017,
		Supported:      nativeSyntax,
		Define:         define,
		Sourcefile:     rec.path,
		Sourcemap:      api.SourceMapInline,
		SourcesContent: api.SourcesContentExclude,
	})
	if rec.err = transformError(rec.path, res.Errors); rec.err != nil {
		return
	}
	// goja wants the source map comment last, so the return goes before it.
	code := fixAsyncGeneratorProbe(string(res.Code))
	if i := strings.LastIndex(code, "\n//# sourceMappingURL="); i >= 0 {
		code = code[:i] + " return __kuhlRun;" + code[i:]
	}
	rec.prog, rec.err = goja.Compile(rec.path, rewriteDynamicImport(
		// The last five have no value: node does not define them in an ES module.
		`(function (__kuhlExport, __kuhlDeps, __kuhlNs, __kuhlMeta, require, module, exports, __filename, __dirname) { "use strict";`+
			esmPrologue+" "+
			code+"\n})"), false)
	rec.src = nil
	rec.ns = m.rt.NewDynamicObject(esmNamespace{m, rec})
}

// takeStatements cuts the import and export statements out of esbuild's output.
// Their lines stay, empty: the source map counts them. With want, only the
// statements listed there are taken, in that order.
func takeStatements(code string, want []string) (lines, stmts []string) {
	lines = strings.Split(code, "\n")
	for i := 0; i < len(lines); i++ {
		if !strings.HasPrefix(lines[i], "import ") && !strings.HasPrefix(lines[i], "export ") {
			continue
		}
		var parts []string
		end := i
		for ; end < len(lines); end++ {
			parts = append(parts, strings.TrimSpace(lines[end]))
			if strings.HasSuffix(lines[end], ";") {
				break
			}
		}
		stmt := strings.Join(parts, " ")
		if want != nil && (len(stmts) == len(want) || stmt != want[len(stmts)]) {
			continue
		}
		stmts = append(stmts, stmt)
		for ; i < end; i++ {
			lines[i] = ""
		}
		if i < len(lines) {
			lines[i] = ""
		}
	}
	return lines, stmts
}

// nameList reads "a, b as c" into {name, name it is bound to} pairs.
func nameList(s string) (out [][2]string) {
	for part := range strings.SplitSeq(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		from, to, ok := strings.Cut(part, " as ")
		if !ok {
			to = from
		}
		for _, p := range []*string{&from, &to} {
			if strings.HasPrefix(*p, `"`) {
				_ = json.Unmarshal([]byte(*p), p)
			}
		}
		out = append(out, [2]string{from, to})
	}
	return out
}

func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// esmNamespace is the namespace object of an async module: every read goes to
// the binding, so an exported let is never a copy.
type esmNamespace struct {
	m   *moduleSystem
	rec *esmRecord
}

func (n esmNamespace) Get(key string) goja.Value {
	if slices.Contains(n.rec.exports, key) {
		if n.rec.getters != nil {
			if get, ok := goja.AssertFunction(n.rec.getters.Get(key)); ok {
				return must(get(goja.Undefined()))
			}
		}
		n.m.throw("ReferenceError", "Cannot access '"+key+"' before initialization")
	}
	if ns := n.rec.starSource(key, map[*esmRecord]bool{}); ns != nil {
		return ns.Get(key)
	}
	return nil
}

func (n esmNamespace) Has(key string) bool {
	return slices.Contains(n.rec.exports, key) || n.rec.starSource(key, map[*esmRecord]bool{}) != nil
}

func (n esmNamespace) Set(string, goja.Value) bool { return false }
func (n esmNamespace) Delete(key string) bool      { return !n.Has(key) }

func (n esmNamespace) Keys() []string {
	names := map[string]bool{}
	n.rec.exportNames(names, map[*esmRecord]bool{})
	return slices.Sorted(maps.Keys(names))
}

// starSource finds the namespace that answers key through export * from. The
// default export never passes through a star.
func (r *esmRecord) starSource(key string, seen map[*esmRecord]bool) *goja.Object {
	if key == "default" || key == "__esModule" || seen[r] {
		return nil
	}
	seen[r] = true
	for _, d := range r.deps {
		if !d.star {
			continue
		}
		if d.rec != nil && d.rec.async {
			if slices.Contains(d.rec.exports, key) {
				return d.rec.ns
			}
			if ns := d.rec.starSource(key, seen); ns != nil {
				return ns
			}
		} else if d.ns != nil && slices.Contains(d.ns.Keys(), key) {
			return d.ns
		}
	}
	return nil
}

// exportNames collects what r exports. It reports false when a star source is
// CommonJS and not loaded yet, so that names may be missing.
func (r *esmRecord) exportNames(names map[string]bool, seen map[*esmRecord]bool) bool {
	if seen[r] {
		return true
	}
	seen[r] = true
	for _, name := range r.exports {
		names[name] = true
	}
	if list := cjsExportList.FindSubmatch(r.code); list != nil { // synchronous: esbuild lists them
		for _, match := range cjsExportName.FindAllStringSubmatch(string(list[1]), -1) {
			name := match[1]
			if strings.HasPrefix(name, `"`) {
				_ = json.Unmarshal([]byte(name), &name)
			}
			names[name] = true
		}
	}
	complete := true
	for _, d := range r.deps {
		if !d.star {
			continue
		}
		star := map[string]bool{}
		if d.rec != nil && d.rec.async {
			complete = d.rec.exportNames(star, seen) && complete
		} else if d.ns != nil {
			for _, k := range d.ns.Keys() {
				star[k] = true
			}
		} else if d.rec != nil {
			complete = d.rec.exportNames(star, seen) && complete
		} else {
			complete = false
		}
		delete(star, "default")
		delete(star, "__esModule")
		maps.Copy(names, star)
	}
	return complete
}

// checkESM reports what node reports at link time, before any body runs: a
// source that does not parse, a module that is not there, a name that is not
// exported.
func (m *moduleSystem) checkESM(rec *esmRecord, seen map[*esmRecord]bool) {
	if seen[rec] || rec.started {
		return
	}
	seen[rec] = true
	if rec.err != nil {
		panic(moduleNotFound(m.rt, rec.path, rec.err))
	}
	for _, d := range rec.deps {
		if d.err != nil && rec.async { // cjsImport may have misread a synchronous one
			panic(importError(m.rt, d.spec, d.err))
		}
		if d.rec == nil {
			if mod := m.cache[d.key]; mod != nil {
				m.checkLoaded(d, mod.Get("exports"))
			}
			continue
		}
		m.checkESM(d.rec, seen)
		names := map[string]bool{}
		if d.rec.exportNames(names, map[*esmRecord]bool{}) {
			m.checkNames(d, func(name string) bool { return names[name] })
		}
	}
}

// checkLoaded is checkNames for a module that ran synchronously. What CommonJS
// and core modules lack stays undefined.
func (m *moduleSystem) checkLoaded(d *esmDep, exports goja.Value) {
	if obj, ok := exports.(*goja.Object); ok && m.esmNamespaces[obj] {
		keys := obj.Keys()
		m.checkNames(d, func(name string) bool { return slices.Contains(keys, name) })
	}
}

func (m *moduleSystem) checkNames(d *esmDep, has func(string) bool) {
	for _, name := range d.names {
		if !has(name) {
			m.throw("SyntaxError", "The requested module '"+d.spec+"' does not provide an export named '"+name+"'")
		}
	}
}

// throw raises an error of a built-in class in the calling script.
func (m *moduleSystem) throw(class, text string) {
	ctor, _ := goja.AssertConstructor(m.rt.Get(class))
	e, err := ctor(nil, m.rt.ToValue(text))
	if err != nil {
		panic(err)
	}
	panic(e)
}

// dropESM forgets the scanned modules drop names, so that the next attempt
// reads the files again.
func (m *moduleSystem) dropESM(drop func(*esmRecord) bool) {
	maps.DeleteFunc(m.esmRecords, func(_ string, r *esmRecord) bool { return drop(r) })
}

// importESM starts an async module, if it did not start yet, and returns the
// promise of its namespace. The work is a job of its own: import() inside a
// module body must not evaluate in the middle of the graph that is running.
func (m *moduleSystem) importESM(rec *esmRecord) *goja.Promise {
	now, resolve, _ := m.rt.NewPromise()
	_ = resolve(goja.Undefined())
	start := func(goja.FunctionCall) goja.Value {
		if !rec.started {
			linked := false
			defer func() {
				if !linked {
					m.dropESM(func(r *esmRecord) bool { return !r.started })
				}
			}()
			m.checkESM(rec, map[*esmRecord]bool{})
			linked = true
			m.evaluateESM(rec)
		}
		return m.rt.ToValue(rec.root.promise)
	}
	// goja runs the queued jobs whenever a call from Go returns with no script
	// on the stack. Called straight from the queue, start would see jobs run
	// between two modules; a JavaScript frame around it keeps them waiting.
	frame, _ := goja.AssertFunction(must(m.rt.RunString("(start) => () => start()")))
	started := m.then(now, must(frame(nil, m.rt.ToValue(start))), nil)
	return m.then(started, m.rt.ToValue(func(goja.FunctionCall) goja.Value { return rec.ns }), nil)
}

// then is p.then(ok, fail); nil stands for no handler.
func (m *moduleSystem) then(p *goja.Promise, ok, fail goja.Value) *goja.Promise {
	obj := m.rt.ToValue(p).ToObject(m.rt)
	then, _ := goja.AssertFunction(obj.Get("then"))
	return must(then(obj, ok, fail)).Export().(*goja.Promise)
}

// must hands a script error on to the script that called us.
func must(v goja.Value, err error) goja.Value {
	if err != nil {
		panic(err)
	}
	return v
}

// evaluateESM runs one async module and, before it, what it imports.
func (m *moduleSystem) evaluateESM(rec *esmRecord) {
	rec.started = true
	rec.index = len(m.esmStack)
	rec.low = rec.index
	m.esmStack = append(m.esmStack, rec)

	call := func(f goja.Value, args ...goja.Value) goja.Value {
		fn, _ := goja.AssertFunction(f)
		return must(fn(goja.Undefined(), args...))
	}
	wrapper := must(m.rt.RunProgram(rec.prog))
	nsObj := m.rt.NewObject()
	run := call(wrapper,
		m.rt.ToValue(func(c goja.FunctionCall) goja.Value {
			rec.getters = c.Argument(0).ToObject(m.rt)
			return goja.Undefined()
		}),
		m.rt.ToValue(func(goja.FunctionCall) goja.Value { return m.evaluateDeps(rec, nsObj) }),
		nsObj, m.importMeta(rec.key))
	rec.promise = call(run).Export().(*goja.Promise)
	// Whoever waits gets the error through its own promise; a module nobody
	// waits for any more must not count as an unhandled rejection.
	m.then(rec.promise, nil, m.rt.ToValue(func(goja.FunctionCall) goja.Value { return goja.Undefined() }))

	if rec.low == rec.index {
		for _, member := range m.esmStack[rec.index:] {
			member.root = rec
		}
		m.esmStack = m.esmStack[:rec.index]
	}
}

// evaluateDeps runs the static imports of rec in source order and returns what
// rec has to wait for: nothing, or one promise in an array.
func (m *moduleSystem) evaluateDeps(rec *esmRecord, nsObj *goja.Object) goja.Value {
	var wait []any
	for i, d := range rec.deps {
		if d.rec != nil && d.rec.async {
			if !d.rec.started {
				m.evaluateESM(d.rec)
			}
			d.ns = d.rec.ns
			target := d.rec.root
			if target == nil { // the same cycle, still being walked
				rec.low = min(rec.low, d.rec.low)
				target = d.rec
			}
			// No promise yet: d is above rec on the stack and waits for it.
			if p := target.promise; p != nil && p.State() != goja.PromiseStateFulfilled {
				wait = append(wait, p)
			}
		} else {
			var v goja.Value
			var err error
			if d.key == "" {
				v, err = m.loadMode(d.spec, filepath.Dir(rec.path), true)
			} else {
				v, err = m.loadFile(d.key)
			}
			if err != nil {
				panic(importError(m.rt, d.spec, err))
			}
			d.ns = m.importNamespace(v)
			m.checkLoaded(d, v)
		}
		_ = nsObj.Set("m"+strconv.Itoa(i), d.ns)
		for alias, name := range d.alias {
			_ = nsObj.DefineAccessorProperty(alias, m.rt.ToValue(func(goja.FunctionCall) goja.Value {
				return d.ns.Get(name)
			}), nil, goja.FLAG_FALSE, goja.FLAG_FALSE)
		}
	}
	if len(wait) == 0 {
		return m.rt.NewArray()
	}
	promise := m.rt.Get("Promise").ToObject(m.rt)
	all, _ := goja.AssertFunction(promise.Get("all"))
	return m.rt.NewArray(must(all(promise, m.rt.NewArray(wait...))))
}
