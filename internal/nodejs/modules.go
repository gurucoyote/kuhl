package nodejs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/require"
)

// nodeOnlyModules are answered only with the node: prefix, as in Node.
var nodeOnlyModules = map[string]bool{"test": true, "test/reporters": true, "sqlite": true, "sea": true}

// kuhlModules are kuhl's own modules, not node's: they answer only to a bare
// require, never with the node: prefix, and are no builtins to
// process.getBuiltinModule or module.isBuiltin.
var kuhlModules = map[string]bool{
	"chai": true, "form-data": true, "goutil": true, "eventloop": true, "browser": true, "websocket": true,
}

// builtinName is the core module name id asks for, if require answers it as a
// core module: node-only names need the prefix, kuhl's own must not have it.
func builtinName(id string) (string, bool) {
	name, prefixed := strings.CutPrefix(id, "node:")
	if !coreModules[name] || prefixed && kuhlModules[name] || !prefixed && nodeOnlyModules[name] {
		return "", false
	}
	return name, true
}

// isNodeBuiltin answers module.isBuiltin: a core name node itself has.
func isNodeBuiltin(id string) bool {
	name, ok := builtinName(id)
	return ok && !kuhlModules[name]
}

// coreModules are the module names answered by Go code instead of by a file.
// The list must name everything our own packages and goja_nodejs register,
// because for these names require() must not look at the filesystem at all.
var coreModules = map[string]bool{
	"fs": true, "fs/promises": true,
	"path": true, "path/posix": true, "path/win32": true,
	"util/types":      true,
	"timers/promises": true, "readline/promises": true, "dns/promises": true,
	"stream/consumers": true, "stream/web": true, "worker_threads": true,
	"os": true, "crypto": true,
	"process": true, "console": true,
	"buffer":    true,
	"eventloop": true, "goutil": true,
	"assert": true, "assert/strict": true, "sys": true, "punycode": true,
	// answered by an embedded module source (jsmodules/*.js)
	"events": true, "timers": true,
	"stream": true, "util": true, "readline": true, "module": true,
	"async_hooks": true, "stream/promises": true, "inspector": true, "vm": true,
	"perf_hooks": true,
	"url":        true,
	"zlib":       true,
	// v8: load-time names only (startupSnapshot), goja is not V8.
	"v8": true,
	// querystring: Node core since ever; express 4 asks for it bare, express 5
	// as node:querystring, and a node: name only resolves for core names.
	"querystring": true,
	// dgram: embedded dgram.js over the Go UDP bridge.
	"dgram": true,
	// sqlite: embedded sqlite.js over internal/sqlite3 (modernc, no CGO);
	// node:sqlite only (nodeOnlyModules).
	"sqlite": true,
	// diagnostics_channel: the seam instrumented libraries publish through
	// (router 2.x, OpenTelemetry). Without a subscriber a publish does nothing.
	"diagnostics_channel": true,
	// The shapes a bundled library loads; the work they would do is refused.
	"net": true, "tls": true, "dns": true, "constants": true, "http2": true,
	// form-data: what a Bruno script uses to build a multipart body
	"form-data": true,
	// chai is pinned (4.3.1) for the Bruno-style runner: a test script asserts
	// with expect(), so the matcher set has to be known and stable.
	"chai": true,
	// answered by Go code in this package
	"string_decoder": true, "tty": true,
	"http": true, "https": true,
	"browser": true,
	// child_process: only starts programs named with --allow-process
	"child_process": true,
	// websocket: the global WebSocket client lives here; node has no module of
	// that name, the boot script installs the getter.
	"websocket": true,
	// test: node:test, the runner packages use for their own tests. Bare
	// require("test") is refused (nodeOnlyModules), as in Node; so is a bare
	// require("sqlite").
	"test": true,
}

// slashedModules maps module names that contain a slash onto the flat file
// name in jsmodules.
var slashedModules = map[string]string{
	"stream/promises":   "stream_promises",
	"assert/strict":     "assert_strict",
	"util/types":        "util_types",
	"timers/promises":   "timers_promises",
	"readline/promises": "readline_promises",
	"dns/promises":      "dns_promises",
	"stream/consumers":  "stream_consumers",
	"stream/web":        "stream_web",
	"worker_threads":    "worker_threads",
}

// moduleSystem is a CommonJS loader that resolves relative to the requiring
// file, not to the process working directory. goja_nodejs's registry derives
// the base from the call stack, which any wrapper in between breaks; keeping
// the base in the loader instead makes it independent of the stack shape.
type moduleSystem struct {
	rt       *goja.Runtime
	core     *require.RequireModule
	cache    map[string]*goja.Object
	coreSeen map[string]goja.Value
	global   []string
	main     goja.Value // the entry module, require.main
	mainFile string
	cacheObj *goja.Object
	// esmNamespaces holds the namespace objects built for ES modules, so
	// import() can tell one from a CommonJS exports object. Per runtime: a
	// process-wide set would keep every Session that loaded ESM alive.
	esmNamespaces map[*goja.Object]bool
	// importNamespaces holds what import() answers for each of them.
	importNamespaces map[*goja.Object]*goja.Object
	// esmRecords and esmStack belong to esmgraph.go: the ES modules read but
	// not run, or running asynchronously, and the evaluation in progress.
	esmRecords map[string]*esmRecord
	esmStack   []*esmRecord
}

func newModuleSystem(rt *goja.Runtime, core *require.RequireModule) *moduleSystem {
	ms := &moduleSystem{
		rt:       rt,
		core:     core,
		cache:    make(map[string]*goja.Object),
		coreSeen: make(map[string]goja.Value),
		main:     goja.Undefined(),

		esmNamespaces:    make(map[*goja.Object]bool),
		importNamespaces: make(map[*goja.Object]*goja.Object),
		esmRecords:       make(map[string]*esmRecord),
	}
	ms.cacheObj = rt.NewDynamicObject(moduleCache{ms})
	installDynamicImportStub(rt, ms)
	hideInternals(rt)
	// The separator is the OS's: ":" breaks a Windows path list at the drive
	// letter, and NODE_PATH is how a script finds an installed package.
	for p := range strings.SplitSeq(os.Getenv("NODE_PATH"), string(os.PathListSeparator)) {
		if p != "" {
			ms.global = append(ms.global, p)
		}
	}
	return ms
}

// requireFor returns the require() function a module in baseDir sees, with
// resolve, cache and main as in Node.
func (m *moduleSystem) requireFor(baseDir string) goja.Value {
	return m.requireForMode(baseDir, false)
}

// requireForMode is requireFor, with importConditions for the require calls
// esbuild puts in an ES module for its static imports: node resolves those
// with the "import" condition, not "require".
func (m *moduleSystem) requireForMode(baseDir string, importConditions bool) goja.Value {
	req := m.rt.ToValue(func(call goja.FunctionCall) goja.Value {
		id := call.Argument(0).String()
		v, err := m.loadMode(id, baseDir, importConditions)
		if err != nil {
			panic(moduleNotFound(m.rt, id, err))
		}
		return v
	}).(*goja.Object)
	// resolve(request[, {paths}]): the file require would load, not executed.
	_ = req.Set("resolve", func(call goja.FunctionCall) goja.Value {
		id := call.Argument(0).String()
		request := id
		id, err := mapImport(id, baseDir, false)
		if err != nil {
			panic(moduleNotFound(m.rt, request, err))
		}
		if _, ok := builtinName(id); ok {
			return m.rt.ToValue(id)
		}
		bases := []string{baseDir}
		if o := argObject(m.rt, call.Argument(1)); o != nil {
			if p := o.Get("paths"); p != nil && !goja.IsUndefined(p) {
				bases = nil
				_ = m.rt.ExportTo(p, &bases)
			}
		}
		err = errModuleNotFound
		for _, base := range bases {
			var resolved string
			if resolved, err = m.resolve(id, absPath(base)); err == nil {
				// node resolves symlinks unless --preserve-symlinks is set.
				if real, rerr := filepath.EvalSymlinks(resolved); rerr == nil {
					resolved = real
				}
				return m.rt.ToValue(resolved)
			}
		}
		panic(moduleNotFound(m.rt, request, err))
	})
	_ = req.Set("cache", m.cacheObj)
	_ = req.DefineAccessorProperty("main", m.rt.ToValue(func(goja.FunctionCall) goja.Value {
		return m.main
	}), nil, goja.FLAG_FALSE, goja.FLAG_TRUE)
	return req
}

// setMain registers the entry script's module object: require.main and the
// cache entry under its file name, so requiring the entry returns it.
func (m *moduleSystem) setMain(mod *goja.Object, filename string) {
	_ = mod.Set("id", ".")
	_ = mod.Set("filename", filename)
	m.main, m.mainFile = mod, filename
	m.cache[filename] = mod
}

// moduleCache is require.cache: the loader's own map, keyed by absolute file
// name. Deleting an entry makes the next require run the file again. Core
// modules (keys starting with "node:") are not listed, as in Node.
type moduleCache struct{ m *moduleSystem }

// hiddenKey reports the cache entries require.cache does not show: core modules
// and the instances import() made for a query.
func hiddenKey(key string) bool {
	return strings.HasPrefix(key, "node:") || strings.Contains(key, keySeparator)
}

func (c moduleCache) Get(key string) goja.Value {
	if mod, ok := c.m.cache[key]; ok && !hiddenKey(key) {
		return mod
	}
	return nil
}

func (c moduleCache) Set(key string, val goja.Value) bool {
	if o, ok := val.(*goja.Object); ok {
		c.m.cache[key] = o
		return true
	}
	return false
}

func (c moduleCache) Has(key string) bool { return c.Get(key) != nil }

func (c moduleCache) Delete(key string) bool {
	delete(c.m.cache, key)
	return true
}

func (c moduleCache) Keys() []string {
	keys := make([]string, 0, len(c.m.cache))
	for k := range c.m.cache {
		if !hiddenKey(k) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// loadMode resolves id the way Node's loader does: core modules first, then a
// path relative to baseDir, then node_modules walking up to the root.
func (m *moduleSystem) loadMode(id, baseDir string, importConditions bool) (goja.Value, error) {
	id, err := mapImport(id, baseDir, importConditions)
	if err != nil {
		return nil, err
	}
	if v, ok := m.coreModule(id); ok {
		return v, nil
	}
	suffix := ""
	if importConditions {
		if id, suffix, err = importTarget(id); err != nil {
			return nil, err
		}
	}
	resolved, err := m.resolveMode(id, baseDir, importConditions)
	if err != nil {
		return nil, err
	}
	return m.loadFile(moduleKey(resolved, suffix))
}

// resolve finds the file a non-core id names, without running it.
func (m *moduleSystem) resolve(id, baseDir string) (string, error) {
	return m.resolveMode(id, baseDir, false)
}

func (m *moduleSystem) resolveMode(id, baseDir string, importConditions bool) (string, error) {
	if isPathSpecifier(id) {
		p := id
		if !filepath.IsAbs(p) {
			p = filepath.Join(baseDir, p)
		}
		resolved, ok := resolveAsFileOrDirectory(p)
		if !ok {
			return "", errModuleNotFound
		}
		return resolved, nil
	}

	pkgName, sub := splitSpecifier(id)
	// A package may name itself, through its own "exports".
	if root, pkg, ok := packageScope(baseDir); ok && pkg.Name == pkgName && pkg.hasExports() {
		return resolveInPackage(root, pkgName, sub, importConditions)
	}
	dirs := []string{}
	for d := baseDir; ; {
		dirs = append(dirs, filepath.Join(d, "node_modules"))
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	for _, dir := range append(dirs, m.global...) {
		// A closed "exports" map is an answer, not a plain "not found": the
		// nearest package directory wins even then, as in node.
		resolved, err := resolveInPackage(filepath.Join(dir, pkgName), pkgName, sub, importConditions)
		if err != errModuleNotFound {
			return resolved, err
		}
	}
	return "", errModuleNotFound
}

// notExportedError marks a subpath a package did not list in "exports".
type notExportedError struct{ pkg, sub string }

func (e *notExportedError) Error() string {
	return "package subpath '" + e.sub + "' is not defined by \"exports\" in " + e.pkg
}

// invalidTargetError marks an "exports" target that points out of the package.
type invalidTargetError struct{ pkg, sub, target string }

func (e *invalidTargetError) Error() string {
	return "invalid exports target '" + e.target + "' for '" + e.sub + "' in " + e.pkg
}

// esmOnlyError marks a package that has no CommonJS entry at all.
type esmOnlyError struct{ pkg string }

func (e *esmOnlyError) Error() string { return e.pkg + " only offers ES modules" }

// coreModule asks the goja_nodejs registry for a name from the fixed list. A
// bare specifier must never reach that registry, because it would resolve the
// name against its own idea of the current directory.
func (m *moduleSystem) coreModule(id string) (goja.Value, bool) {
	// A few names exist only under the node: prefix in Node; a bare require
	// must not find them, or a package that probes require("test") believes
	// something Node would refuse. kuhl's own modules are the other way round.
	name, ok := builtinName(id)
	if !ok {
		return goja.Undefined(), false
	}
	if v, ok := m.coreSeen[name]; ok {
		return v, true
	}
	// An embedded module that is still running answers with the exports it has
	// so far, like Node's partial exports; starting it again would recurse
	// until the stack gives out.
	if mod, ok := m.cache["node:internal/"+name]; ok {
		return mod.Get("exports"), true
	}
	// goja_nodejs builds its buffer module around a second Buffer class, so
	// require("buffer").Buffer !== the global Buffer and a patch on one is
	// invisible to the other. Node has one class; this hands out the global
	// one so fixes like the latin1 aliases reach every caller.
	if name == "buffer" {
		obj := m.rt.NewObject()
		_ = obj.Set("Buffer", m.rt.Get("Buffer"))
		_ = obj.Set("SlowBuffer", m.rt.Get("Buffer"))
		_ = obj.Set("INSPECT_MAX_BYTES", 50)
		_ = obj.Set("kMaxLength", int64(4294967296))
		m.coreSeen[name] = obj
		return obj, true
	}
	// module: createRequire has to know the caller's directory, and only the
	// module system knows it. A JS stand-in would resolve against the start
	// directory and find the wrong package.
	if name == "module" {
		obj := m.rt.NewObject()
		_ = obj.Set("createRequire", func(call goja.FunctionCall) goja.Value {
			from := call.Argument(0).String()
			if strings.HasPrefix(from, "file:") {
				var err error
				if from, err = filePath(from); err != nil {
					panic(moduleNotFound(m.rt, from, err))
				}
			}
			dir := filepath.Dir(from)
			if from == "" {
				dir = cwd()
			}
			return m.requireFor(dir)
		})
		_ = obj.Set("builtinModules", builtinModuleNames())
		_ = obj.Set("isBuiltin", func(call goja.FunctionCall) goja.Value {
			return m.rt.ToValue(isNodeBuiltin(call.Argument(0).String()))
		})
		m.coreSeen[name] = obj
		return obj, true
	}
	// A few module names carry a slash while jsmodules is flat; the file name
	// spells the slash as an underscore and the module name keeps Node's form.
	if file, ok := slashedModules[name]; ok {
		if src, ok := embeddedModule(file); ok {
			if v, err := m.runModule("node:internal/"+name, "internal/"+name+".js", "internal", []byte(src), false); err == nil {
				m.coreSeen[name] = v
				return v, true
			}
		}
	}
	if src, ok := embeddedModule(name); ok {
		if v, err := m.runModule("node:internal/"+name, "internal/"+name+".js", "internal", []byte(src), false); err == nil {
			m.coreSeen[name] = v
			return v, true
		}
	}
	v, err := m.core.Require(name)
	if err != nil {
		return goja.Undefined(), false
	}
	m.coreSeen[name] = v
	return v, true
}

// loadFile runs the module with that key (see moduleKey), or answers from the
// cache.
func (m *moduleSystem) loadFile(key string) (v goja.Value, err error) {
	absPath, suffix := splitKey(key)
	if mod, ok := m.cache[key]; ok {
		return mod.Get("exports"), nil
	}
	defer func() {
		if err != nil {
			m.dropESM(func(r *esmRecord) bool { return !r.async })
		}
	}()
	if strings.HasSuffix(absPath, ".node") {
		return nil, &esmError{text: absPath + ": kuhl cannot load native addons (no N-API). Use the package's WebAssembly or JavaScript build, " +
			"for rollup @rollup/wasm-node.", code: "ERR_DLOPEN_FAILED"}
	}
	src, err := os.ReadFile(absPath)
	if err != nil {
		return nil, err
	}
	// An ES module is rewritten to CommonJS before it runs; require() of a
	// modern package then behaves like Node's require(esm).
	code, esm, err := m.toCommonJS(key, src)
	if err != nil {
		return nil, err
	}
	if suffix != "" && !esm && !hasESMSyntax(absPath, src) {
		// CommonJS knows no query: every import shares the one module.
		return m.loadFile(absPath)
	}
	v, err = m.runModule(key, absPath, filepath.Dir(absPath), code, esm)
	if err != nil && !esm && undeclaredESM(absPath, src, err) {
		if code, err = m.linkESM(key, src); err != nil {
			return nil, err
		}
		esm = true
		v, err = m.runModule(key, absPath, filepath.Dir(absPath), code, true)
	}
	if err != nil {
		return nil, err
	}
	if esm {
		// Node hands out a namespace: __esModule first (only with a default
		// export), then the exports, all enumerable. esbuild's __esModule is
		// not configurable, so the object is rebuilt with accessors that still
		// read through to the module - a copied value would freeze `export let`
		// counter at its first number.
		if obj, ok := v.(*goja.Object); ok {
			ns := m.rt.NewObject()
			keys := obj.Keys()
			if slices.Contains(keys, "default") {
				_ = ns.Set("__esModule", true)
			}
			for _, key := range keys {
				name := key
				getter := m.rt.ToValue(func(goja.FunctionCall) goja.Value { return obj.Get(name) })
				// Signature: name, getter, setter, configurable, enumerable.
				_ = ns.DefineAccessorProperty(name, getter, nil, goja.FLAG_FALSE, goja.FLAG_TRUE)
			}
			// Remembered so import() can tell a module namespace from a CJS
			// exports object: node's import() hands the namespace out as it is
			// (default is the module's default export, no __esModule marker),
			// while for CJS it wraps exports in { default: ... }.
			m.esmNamespaces[ns] = true
			if mod, ok := m.cache[key]; ok {
				_ = mod.Set("exports", ns)
			}
			return ns, nil
		}
	}
	return v, nil
}

// embeddedPrograms caches the compiled embedded modules (key "node:internal/...")
// for the whole process: their source never changes, and a *goja.Program can
// run in any number of runtimes. Compiling chai alone costs about 50ms per
// session.
var embeddedPrograms sync.Map

// cjsFallbackTransform is replaced in tests to count fallback calls.
var cjsFallbackTransform = transformCJSFallback

// compileModule wraps a module body in its function and compiles it.
func compileModule(key, filename string, src []byte) (*goja.Program, error) {
	return compileModuleAs(key, filename, src, false)
}

// compileModuleAs is compileModule with the module format known. An ES module
// does not get CommonJS's __filename and __dirname parameters: node does not
// define them there, and code that declares its own (SvelteKit's chunks do,
// from import.meta.url) would clash with a parameter of the same name.
func compileModuleAs(key, filename string, src []byte, esm bool) (*goja.Program, error) {
	embedded := strings.HasPrefix(key, "node:internal/")
	if p, ok := embeddedPrograms.Load(key); ok && embedded {
		return p.(*goja.Program), nil
	}
	wrap := func(body string) string {
		if esm {
			return rewriteDynamicImport("(function (exports, require, module, __kuhlMeta) {" + esmPrologue + body + "\n})")
		}
		return rewriteDynamicImport("(function (exports, require, module, __filename, __dirname) {" +
			" var __kuhlImport = __kuhlImportFor(__dirname);" + body + "\n})")
	}
	body := stripShebang(string(src))
	prog, err := goja.Compile(filename, wrap(body), false)
	if err != nil && !embedded {
		// Lazy fallback: only a file goja cannot parse pays for an esbuild
		// downlevel (async function*), and the result lives in memory only.
		// The raw body is transformed and wrapped afterwards, so esbuild's
		// helpers are locals of the module function, not globals; its inline
		// source map lets goja report the original line numbers.
		if down, terr := cjsFallbackTransform(filename, []byte(body)); terr == nil {
			if p2, err2 := goja.Compile(filename, wrap(string(down)), false); err2 == nil {
				return p2, nil
			}
		}
	}
	if err == nil && embedded {
		embeddedPrograms.Store(key, prog)
	}
	return prog, err
}

// runModule executes one module body. Both a file and an embedded module go
// through here, so the __filename/__dirname and the require they see are the
// same no matter where the source came from.
func (m *moduleSystem) runModule(key, filename, dir string, src []byte, esm bool) (goja.Value, error) {
	mod := m.rt.NewObject()
	exports := m.rt.NewObject()
	_ = mod.Set("exports", exports)
	_ = mod.Set("id", key)
	_ = mod.Set("filename", filename)
	_ = mod.Set("loaded", false)
	// Cache before running so that a require cycle sees the partial exports,
	// like Node does.
	m.cache[key] = mod

	if strings.HasSuffix(filename, ".json") {
		v, jerr := parseJSON(m.rt, string(src))
		if jerr != nil {
			delete(m.cache, key)
			return nil, &jsonError{file: filename, cause: jerr}
		}
		_ = mod.Set("exports", v)
		_ = mod.Set("loaded", true)
		return v, nil
	}

	prog, perr := compileModuleAs(key, filename, src, esm)
	if perr != nil {
		delete(m.cache, key)
		return nil, perr
	}
	fnVal, rerr := m.rt.RunProgram(prog)
	if rerr != nil {
		delete(m.cache, key)
		return nil, rerr
	}
	fn, ok := goja.AssertFunction(fnVal)
	if !ok {
		delete(m.cache, key)
		return nil, errModuleNotFound
	}
	var cerr error
	if esm {
		_, cerr = fn(exports, exports, m.requireForMode(dir, true), mod, m.importMeta(key))
	} else {
		_, cerr = fn(exports, exports, m.requireFor(dir), mod,
			m.rt.ToValue(filename), m.rt.ToValue(dir))
	}
	if cerr != nil {
		delete(m.cache, key)
		return nil, cerr
	}
	_ = mod.Set("loaded", true)
	return mod.Get("exports"), nil
}

func parseJSON(rt *goja.Runtime, src string) (goja.Value, error) {
	var probe any
	if err := json.Unmarshal([]byte(src), &probe); err != nil {
		return nil, err
	}
	const key = "__nodeJSONInput"
	_ = rt.Set(key, src)
	defer func() { _ = rt.Set(key, goja.Undefined()) }()
	return rt.RunString("JSON.parse(" + key + ")")
}

// resolveAsFileOrDirectory implements the file/directory order of Node:
// <p>, <p>.js, <p>.json, then package.json "main", then index.js/index.json.
func resolveAsFileOrDirectory(p string) (string, bool) {
	if isFile(p) {
		return p, true
	}
	for _, ext := range []string{".js", ".cjs", ".json"} {
		if isFile(p + ext) {
			return p + ext, true
		}
	}
	fi, err := os.Stat(p)
	if err != nil || !fi.IsDir() {
		return "", false
	}
	if b, err := os.ReadFile(filepath.Join(p, "package.json")); err == nil {
		// A manifest with "main": false must still be read; only the path part
		// matters here.
		var pkg struct {
			Main any `json:"main"`
		}
		mainField := ""
		if json.Unmarshal(b, &pkg) == nil {
			if s, ok := pkg.Main.(string); ok {
				mainField = s
			}
		}
		if mainField != "" {
			main := filepath.Join(p, mainField)
			if isFile(main) {
				return main, true
			}
			for _, ext := range []string{".js", ".json"} {
				if isFile(main + ext) {
					return main + ext, true
				}
			}
			if idx, ok := resolveAsFileOrDirectory(main); ok {
				return idx, true
			}
		}
	}
	for _, name := range []string{"index.js", "index.json"} {
		if f := filepath.Join(p, name); isFile(f) {
			return f, true
		}
	}
	return "", false
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

func isPathSpecifier(id string) bool {
	return id == "." || id == ".." ||
		strings.HasPrefix(id, "./") || strings.HasPrefix(id, "../") ||
		filepath.IsAbs(id)
}

// jsonError is a .json module that does not parse: Node's SyntaxError, not
// "not found".
type jsonError struct {
	file  string
	cause error
}

func (e *jsonError) Error() string { return e.file + ": " + e.cause.Error() }

type loaderError struct{ cause error }

func (e *loaderError) Error() string {
	if e.cause != nil {
		return e.cause.Error()
	}
	return "module not found"
}

var errModuleNotFound = &loaderError{}

// moduleNotFound builds Node's error: message, code, requireStack. The Detail
// of a syntax or runtime error inside the module is kept as the cause, so the
// stack that reaches the user still points at the broken file.
func moduleNotFound(rt *goja.Runtime, id string, cause error) *goja.Object {
	if cause != nil && cause != errModuleNotFound {
		if ex, ok := cause.(*goja.Exception); ok {
			return ex.Value().ToObject(rt)
		}
		if _, ok := cause.(*goja.CompilerSyntaxError); ok {
			return newSyntaxError(rt, cause.Error(), "ERR_MODULE_SYNTAX")
		}
	}
	if e, ok := cause.(*jsonError); ok {
		return newSyntaxError(rt, e.Error(), "")
	}
	if e, ok := cause.(*esmError); ok {
		if e.code == "ERR_ESM_TRANSFORM" {
			return newSyntaxError(rt, e.text, e.code)
		}
		return newJSError(rt, e.text, map[string]any{"code": e.code})
	}
	if e, ok := cause.(*codedTypeError); ok {
		return newTypeErrorCode(rt, e.text, e.code)
	}
	if e, ok := cause.(*invalidTargetError); ok {
		text := "Cannot require '" + id + "': package '" + e.pkg + "' has an invalid \"exports\" target '" +
			e.target + "' (it points outside the package)."
		return newJSError(rt, text, map[string]any{
			"code":         "ERR_INVALID_PACKAGE_TARGET",
			"requireStack": []string{},
		})
	}
	if e, ok := cause.(*notExportedError); ok {
		text := "Cannot require '" + id + "': package '" + e.pkg + "' does not export '" + e.sub +
			"' (the subpath is not listed in \"exports\")."
		return newJSError(rt, text, map[string]any{
			"code":         "ERR_PACKAGE_PATH_NOT_EXPORTED",
			"requireStack": []string{},
		})
	}
	if e, ok := cause.(*esmOnlyError); ok {
		// The package exists and is reachable, it just has no CommonJS entry.
		// Node answers this with ERR_PACKAGE_PATH_NOT_EXPORTED; the code is
		// the same here so a script can branch on it, but the message says
		// what to do: build it to CommonJS (kpm build) or use a CJS version.
		text := "Cannot require '" + id + "': package '" + e.pkg + "' only offers ES modules " +
			"(no \"require\" in exports). Node refuses this too; compile it with kpm build " +
			"or use a CommonJS version."
		return newJSError(rt, text, map[string]any{
			"code":         "ERR_PACKAGE_PATH_NOT_EXPORTED",
			"requireStack": []string{},
		})
	}
	if strings.HasPrefix(id, "node:") {
		return newJSError(rt, "No such built-in module: "+id, map[string]any{"code": "ERR_UNKNOWN_BUILTIN_MODULE"})
	}
	text := "Cannot find module '" + id + "'"
	return newJSError(rt, text, map[string]any{
		"code":         "MODULE_NOT_FOUND",
		"requireStack": []string{},
	})
}

// newSyntaxError is what node throws for a file that does not parse. Node sets
// no code; where kuhl always gave one it stays.
func newSyntaxError(rt *goja.Runtime, text, code string) *goja.Object {
	ctor, _ := goja.AssertConstructor(rt.Get("SyntaxError"))
	o, err := ctor(nil, rt.ToValue(text))
	if err != nil {
		panic(err)
	}
	if code != "" {
		_ = o.Set("code", code)
	}
	return o
}

// builtinModuleNames lists the node core modules kuhl answers bare, sorted,
// the way require("module").builtinModules does (node 22 leaves the
// prefix-only names out).
func builtinModuleNames() []string {
	names := make([]string, 0, len(coreModules))
	for name := range coreModules {
		if isNodeBuiltin(name) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}
