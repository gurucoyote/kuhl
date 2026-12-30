package nodejs

// WebAssembly for the goja runtime, adapted from go-webengine/engine's
// js/wasm.go (BSD-3-Clause, same author's ecosystem). Goja has no WebAssembly
// of its own and Node exposes it as a global; without this a script that loads
// a .wasm module fails with a ReferenceError.
//
// Scope, matching the engine's binding minus the browser-only parts:
//   - WebAssembly.compile/instantiate/validate and the synchronous
//     Module(bytes) / Instance(module, imports) constructors.
//   - Module/Instance/Memory prototypes so instanceof holds, and the
//     CompileError/LinkError/RuntimeError classes.
//   - Exported functions, an exported linear memory, exported globals and
//     WebAssembly.Global. Tables and imported globals are not modelled.
//   - WASI is not wired; a module importing wasi_snapshot_preview1 fails with a
//     LinkError naming the missing import.
//   - compileStreaming/instantiateStreaming live in js/web-api.js: they await
//     Response.arrayBuffer() and call the synchronous core here.
//   - No shared memory (the engine gates that behind cross-origin isolation,
//     which kuhl does not have); new WebAssembly.Memory({shared:true}) throws.
//   - A module's size is capped at 32 MiB. The linear memories of all
//     instances of a session share one 256 MiB budget: an instance lives until
//     the session ends (goja cannot tell when its object became unreachable),
//     so instantiating past the budget is a RangeError and memory.grow past it
//     fails (-1 in wasm, RangeError from JS). A memory made with
//     new WebAssembly.Memory is plain Go memory, freed by the garbage collector,
//     and capped at 256 MiB on its own.
//   - A call is stopped by the session's timeout when one is set.

import (
	"context"
	"errors"
	"math"
	"math/big"
	"strconv"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

const (
	defaultMaxWasmModuleBytes = 32 << 20  // 32 MiB
	defaultMaxWasmMemoryBytes = 256 << 20 // 256 MiB
	wasmPageSize              = 64 << 10
	maxWasmMemoryPages        = (1 << 32) / wasmPageSize // 65536 pages = 4 GiB
)

// wasmModuleHandle is the Go value behind a WebAssembly.Module object; the
// object carries it, so nothing outside the object keeps the module alive.
type wasmModuleHandle struct {
	compiled    wazero.CompiledModule
	globalNames []string
}

// wasmBudget is the session's memory allocator for instance memories: every
// byte an instance memory holds is counted, and Free (when the session closes
// the instance) gives it back.
type wasmBudget struct {
	used, limit uint64
	// refused is set when an instance's initial memory did not fit; wazero
	// cannot fail that allocation, so instantiateWasm checks it afterwards.
	refused bool
	// last is the memory most recently allocated, for instantiateWasm to hand
	// to the Memory wrapper (a module has at most one memory).
	last *budgetMemory
}

func (b *wasmBudget) Allocate(_, _ uint64) experimental.LinearMemory {
	b.last = &budgetMemory{budget: b}
	return b.last
}

type budgetMemory struct {
	budget    *wasmBudget
	buf       []byte
	allocated bool
	uncounted bool
	// onGrow detaches the ArrayBuffer JS holds, which still views the old bytes.
	onGrow func()
}

func (m *budgetMemory) Reallocate(size uint64) []byte {
	b := m.budget
	more := size - uint64(len(m.buf))
	if b.used+more > b.limit {
		if m.allocated {
			return nil // memory.grow answers -1
		}
		b.refused = true
		m.uncounted = true
		m.allocated = true
		m.buf = make([]byte, size)
		return m.buf
	}
	b.used += more
	m.allocated = true
	m.buf = append(m.buf, make([]byte, more)...)
	if m.onGrow != nil {
		m.onGrow()
	}
	return m.buf
}

func (m *budgetMemory) Free() {
	if !m.uncounted {
		m.budget.used -= uint64(len(m.buf))
	}
	m.buf = nil
}

type wasmEnv struct {
	rt      *goja.Runtime
	timeout time.Duration

	rtMu    sync.Mutex
	runtime wazero.Runtime

	moduleProto   *goja.Object
	instanceProto *goja.Object
	memoryProto   *goja.Object
	globalProto   *goja.Object
	errorProtos   map[string]*goja.Object
	budget        wasmBudget

	instantiateMu sync.Mutex
}

func installWasm(rt *goja.Runtime, timeout time.Duration) *wasmEnv {
	e := &wasmEnv{
		rt:          rt,
		timeout:     timeout,
		errorProtos: map[string]*goja.Object{},
		budget:      wasmBudget{limit: defaultMaxWasmMemoryBytes},
	}
	e.install()
	return e
}

func (e *wasmEnv) close() {
	e.rtMu.Lock()
	rt := e.runtime
	e.runtime = nil
	e.rtMu.Unlock()
	if rt != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = rt.Close(ctx)
	}
}

func (e *wasmEnv) wasmRT() wazero.Runtime {
	e.rtMu.Lock()
	defer e.rtMu.Unlock()
	if e.runtime == nil {
		cfg := wazero.NewRuntimeConfigInterpreter().
			WithCoreFeatures(api.CoreFeaturesV2).
			WithMemoryLimitPages(uint32(defaultMaxWasmMemoryBytes / wasmPageSize)).
			WithCloseOnContextDone(true)
		e.runtime = wazero.NewRuntimeWithConfig(context.Background(), cfg)
	}
	return e.runtime
}

func (e *wasmEnv) wasmCtx() (context.Context, context.CancelFunc) {
	if e.timeout > 0 {
		return context.WithTimeout(context.Background(), e.timeout)
	}
	return context.WithCancel(context.Background())
}

// wasmError builds a WebAssembly error class or a real TypeError/RangeError,
// so instanceof holds either way.
func (e *wasmEnv) wasmError(name, msg string) goja.Value {
	if name == "TypeError" || name == "RangeError" {
		obj, err := e.rt.New(e.rt.Get(name), e.rt.ToValue(msg))
		if err != nil {
			panic(err)
		}
		return obj
	}
	return e.newWasmErrorObject(name, msg)
}

// wasmU32 converts v like WebIDL's [EnforceRange] unsigned long, with node's
// messages: NaN, a negative number or one above 2^32-1 is a TypeError.
func (e *wasmEnv) wasmU32(v goja.Value, what string) uint32 {
	f := math.Trunc(v.ToFloat())
	switch {
	case math.IsNaN(f) || math.IsInf(f, 0):
		panic(e.rt.NewTypeError(what + " must be convertible to a valid number"))
	case f < 0:
		panic(e.rt.NewTypeError(what + " must be non-negative"))
	case f > math.MaxUint32:
		panic(e.rt.NewTypeError(what + " must be in the unsigned long range"))
	}
	return uint32(f)
}

func (e *wasmEnv) wasmResolved(v goja.Value) goja.Value {
	p, resolve, _ := e.rt.NewPromise()
	_ = resolve(v)
	return e.rt.ToValue(p)
}

func (e *wasmEnv) wasmRejected(v goja.Value) goja.Value {
	p, _, reject := e.rt.NewPromise()
	_ = reject(v)
	return e.rt.ToValue(p)
}

// wasmGlobal is the value behind a WebAssembly.Global: a variable of an
// instance, or one of its own when a script constructed it.
type wasmGlobal struct {
	valueType api.ValueType
	get       func() uint64
	set       func(uint64) // nil when immutable
}

func (e *wasmEnv) wrapWasmGlobal(g api.Global) *goja.Object {
	handle := &wasmGlobal{valueType: g.Type(), get: g.Get}
	if mutable, ok := g.(api.MutableGlobal); ok {
		handle.set = mutable.Set
	}
	return e.newWasmGlobal(handle)
}

func (e *wasmEnv) newWasmGlobal(g *wasmGlobal) *goja.Object {
	o := e.rt.ToValue(g).(*goja.Object)
	_ = o.SetPrototype(e.globalProto)
	return o
}

func (e *wasmEnv) constructWasmGlobal(call goja.ConstructorCall) *goja.Object {
	desc, ok := call.Argument(0).(*goja.Object)
	if !ok {
		panic(e.rt.NewTypeError("WebAssembly.Global(): Argument 0 must be a global descriptor"))
	}
	types := map[string]api.ValueType{"i32": api.ValueTypeI32, "i64": api.ValueTypeI64, "f32": api.ValueTypeF32, "f64": api.ValueTypeF64}
	valueType, ok := types[propString(desc, "value")]
	if !ok {
		panic(e.rt.NewTypeError("WebAssembly.Global(): Descriptor property 'value' must be a WebAssembly type"))
	}
	var raw uint64
	if v := call.Argument(1); !goja.IsUndefined(v) {
		raw = e.toWasmValue(v, valueType)
	}
	g := &wasmGlobal{valueType: valueType, get: func() uint64 { return raw }}
	if truthy(desc.Get("mutable")) {
		g.set = func(v uint64) { raw = v }
	}
	return e.newWasmGlobal(g)
}

// installWasmGlobal puts value and valueOf on the prototype, where a subclass
// and a property listing expect them.
func (e *wasmEnv) installWasmGlobal(o *goja.Object) {
	of := func(this goja.Value) *wasmGlobal {
		if obj, ok := this.(*goja.Object); ok {
			if g, ok := obj.Export().(*wasmGlobal); ok {
				return g
			}
		}
		panic(e.rt.NewTypeError("WebAssembly.Global.value: Receiver is not a WebAssembly.Global"))
	}
	read := func(call goja.FunctionCall) goja.Value {
		g := of(call.This)
		return e.fromWasmValue(g.get(), g.valueType)
	}
	write := func(call goja.FunctionCall) goja.Value {
		g := of(call.This)
		if g.set == nil {
			panic(e.rt.NewTypeError("set WebAssembly.Global.value: Can't set the value of an immutable global."))
		}
		g.set(e.toWasmValue(call.Argument(0), g.valueType))
		return goja.Undefined()
	}
	_ = e.globalProto.DefineAccessorProperty("value", e.rt.ToValue(read), e.rt.ToValue(write), goja.FLAG_TRUE, goja.FLAG_TRUE)
	_ = e.globalProto.Set("valueOf", read)
	_ = e.globalProto.DefineDataPropertySymbol(goja.SymToStringTag, e.rt.ToValue("WebAssembly.Global"), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	o.Set("Global", e.classCtor("Global", e.globalProto, e.constructWasmGlobal))
}

func (e *wasmEnv) accessor(o *goja.Object, name string, get func() goja.Value) {
	getter := e.rt.ToValue(func(goja.FunctionCall) goja.Value { return get() })
	_ = o.DefineAccessorProperty(name, getter, nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (e *wasmEnv) install() {
	o := e.rt.NewObject()
	e.installClassIdentity(o)
	o.Set("validate", func(call goja.FunctionCall) goja.Value {
		data, ok := e.wasmBytes(call.Argument(0))
		if !ok {
			return e.rt.ToValue(false)
		}
		ctx, cancel := e.wasmCtx()
		defer cancel()
		compiled, err := e.wasmRT().CompileModule(ctx, data)
		if err != nil {
			return e.rt.ToValue(false)
		}
		_ = compiled.Close(ctx)
		return e.rt.ToValue(true)
	})
	o.Set("compile", func(call goja.FunctionCall) goja.Value {
		data, ok := e.wasmBytes(call.Argument(0))
		if !ok {
			return e.wasmRejected(e.wasmError("CompileError", "compile: argument is not a BufferSource"))
		}
		ctx, cancel := e.wasmCtx()
		defer cancel()
		compiled, err := e.wasmRT().CompileModule(ctx, data)
		if err != nil {
			return e.wasmRejected(e.wasmError("CompileError", err.Error()))
		}
		return e.wasmResolved(e.wrapWasmModule(compiled, data))
	})
	o.Set("instantiate", func(call goja.FunctionCall) goja.Value {
		importsArg := call.Argument(1)
		if h, ok := e.wasmModuleOf(call.Argument(0)); ok {
			inst, errv := e.instantiateWasm(h, importsArg)
			if errv != nil {
				return e.wasmRejected(errv)
			}
			return e.wasmResolved(inst)
		}
		data, ok := e.wasmBytes(call.Argument(0))
		if !ok {
			return e.wasmRejected(e.wasmError("TypeError", "instantiate: first argument is not a BufferSource or a WebAssembly.Module"))
		}
		ctx, cancel := e.wasmCtx()
		defer cancel()
		compiled, err := e.wasmRT().CompileModule(ctx, data)
		if err != nil {
			return e.wasmRejected(e.wasmError("CompileError", err.Error()))
		}
		h := &wasmModuleHandle{compiled: compiled, globalNames: wasmExportedGlobals(data)}
		inst, errv := e.instantiateWasm(h, importsArg)
		if errv != nil {
			return e.wasmRejected(errv)
		}
		result := e.rt.NewObject()
		_ = result.Set("module", e.wrapWasmModule(compiled, data))
		_ = result.Set("instance", inst)
		return e.wasmResolved(result)
	})
	_ = e.rt.Set("WebAssembly", o)
}

func (e *wasmEnv) installClassIdentity(o *goja.Object) {
	e.moduleProto = e.rt.NewObject()
	e.instanceProto = e.rt.NewObject()
	e.memoryProto = e.rt.NewObject()
	e.globalProto = e.rt.NewObject()

	errorProto := e.rt.Get("Error").(*goja.Object).Get("prototype").(*goja.Object)

	moduleCtor := func(call goja.ConstructorCall) *goja.Object {
		data, ok := e.wasmBytes(call.Argument(0))
		if !ok {
			panic(e.rt.NewTypeError("WebAssembly.Module: argument is not a BufferSource"))
		}
		ctx, cancel := e.wasmCtx()
		defer cancel()
		compiled, err := e.wasmRT().CompileModule(ctx, data)
		if err != nil {
			panic(e.wasmError("CompileError", err.Error()))
		}
		return e.wrapWasmModule(compiled, data)
	}
	instanceCtor := func(call goja.ConstructorCall) *goja.Object {
		h, ok := e.wasmModuleOf(call.Argument(0))
		if !ok {
			panic(e.rt.NewTypeError("WebAssembly.Instance: first argument is not a WebAssembly.Module"))
		}
		inst, errv := e.instantiateWasm(h, call.Argument(1))
		if errv != nil {
			panic(errv)
		}
		return inst
	}
	o.Set("Module", e.classCtor("Module", e.moduleProto, moduleCtor))
	o.Set("Instance", e.classCtor("Instance", e.instanceProto, instanceCtor))

	memoryCtor := func(call goja.ConstructorCall) *goja.Object { return e.newWasmMemory(call) }
	o.Set("Memory", e.classCtor("Memory", e.memoryProto, memoryCtor))

	e.installWasmGlobal(o)

	for _, name := range []string{"CompileError", "LinkError", "RuntimeError"} {
		proto := e.rt.NewObject()
		_ = proto.SetPrototype(errorProto)
		e.errorProtos[name] = proto
		errName := name
		ctor := func(call goja.ConstructorCall) *goja.Object {
			msg := ""
			if v := call.Argument(0); v != nil && !goja.IsUndefined(v) {
				msg = v.String()
			}
			return e.newWasmErrorObject(errName, msg)
		}
		o.Set(name, e.classCtor(name, proto, ctor))
	}
}

func (e *wasmEnv) newWasmErrorObject(name, msg string) *goja.Object {
	obj := e.rt.NewGoError(errors.New(msg))
	if proto := e.errorProtos[name]; proto != nil {
		_ = obj.SetPrototype(proto)
	}
	_ = obj.Set("name", name)
	_ = obj.Set("message", msg)
	return obj
}

func (e *wasmEnv) classCtor(name string, proto *goja.Object, ctor func(goja.ConstructorCall) *goja.Object) goja.Value {
	ctorVal := e.rt.ToValue(ctor)
	if ctorObj, ok := ctorVal.(*goja.Object); ok {
		_ = ctorObj.DefineDataProperty("name", e.rt.ToValue(name), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_FALSE)
		_ = ctorObj.Set("prototype", proto)
		_ = proto.DefineDataProperty("constructor", ctorVal, goja.FLAG_TRUE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	}
	return ctorVal
}

func (e *wasmEnv) wrapWasmModule(compiled wazero.CompiledModule, data []byte) *goja.Object {
	o := e.rt.ToValue(&wasmModuleHandle{compiled: compiled, globalNames: wasmExportedGlobals(data)}).(*goja.Object)
	_ = o.SetPrototype(e.moduleProto)
	return o
}

func (e *wasmEnv) wasmModuleOf(v goja.Value) (*wasmModuleHandle, bool) {
	obj, ok := v.(*goja.Object)
	if !ok {
		return nil, false
	}
	h, found := obj.Export().(*wasmModuleHandle)
	if !found {
		return nil, false
	}
	return h, true
}

// wasmExportedGlobals lists the global export names of a wasm binary. wazero's
// CompiledModule has no listing for them, only api.Module.ExportedGlobal(name),
// so the export section is read once at compile time.
func wasmExportedGlobals(data []byte) []string {
	if len(data) < 8 {
		return nil
	}
	u32 := func(b []byte, i int) (uint32, int, bool) {
		var v uint32
		var shift uint
		for {
			if i >= len(b) || shift >= 35 {
				return 0, i, false
			}
			c := b[i]
			i++
			v |= uint32(c&0x7f) << shift
			if c&0x80 == 0 {
				return v, i, true
			}
			shift += 7
		}
	}
	var names []string
	pos := 8
	for pos < len(data) {
		id := data[pos]
		pos++
		size, next, ok := u32(data, pos)
		if !ok || int(size) < 0 || next+int(size) > len(data) {
			return names
		}
		end := next + int(size)
		if id != 7 { // export section
			pos = end
			continue
		}
		count, i, ok := u32(data, next)
		if !ok {
			return names
		}
		for n := uint32(0); n < count; n++ {
			nameLen, j, ok := u32(data, i)
			if !ok || j+int(nameLen) >= end {
				return names
			}
			name := string(data[j : j+int(nameLen)])
			j += int(nameLen)
			kind := data[j]
			if _, k, ok := u32(data, j+1); !ok || k > end {
				return names
			} else {
				i = k
			}
			if kind == 3 { // global
				names = append(names, name)
			}
		}
		pos = end
	}
	return names
}

func (e *wasmEnv) instantiateWasm(h *wasmModuleHandle, importsArg goja.Value) (*goja.Object, goja.Value) {
	compiled := h.compiled
	ctx, cancel := e.wasmCtx()
	defer cancel()

	e.instantiateMu.Lock()
	defer e.instantiateMu.Unlock()

	hostMods, errv := e.buildHostImports(ctx, compiled, importsArg)
	defer func() {
		for _, hm := range hostMods {
			_ = hm.Close(ctx)
		}
	}()
	if errv != nil {
		return nil, errv
	}
	e.budget.refused, e.budget.last = false, nil
	allocCtx := experimental.WithMemoryAllocator(ctx, &e.budget)
	mod, err := e.wasmRT().InstantiateModule(allocCtx, compiled, wazero.NewModuleConfig().WithName("").WithStartFunctions())
	if err != nil {
		return nil, e.wasmError("LinkError", err.Error())
	}
	if e.budget.refused {
		_ = mod.Close(ctx)
		return nil, e.wasmError("RangeError", "WebAssembly.Instance(): Out of memory: the session's WebAssembly memories may hold 256 MiB together")
	}
	inst := e.rt.NewObject()
	_ = inst.SetPrototype(e.instanceProto)
	_ = inst.Set("exports", e.wasmExports(mod, compiled, e.budget.last, h.globalNames))
	return inst, nil
}

func (e *wasmEnv) buildHostImports(ctx context.Context, compiled wazero.CompiledModule, importsArg goja.Value) ([]api.Module, goja.Value) {
	imports := compiled.ImportedFunctions()
	if len(imports) == 0 {
		return nil, nil
	}
	importsObj, _ := importsArg.(*goja.Object)
	byModule := map[string][]api.FunctionDefinition{}
	var order []string
	for _, def := range imports {
		mn, _, _ := def.Import()
		if _, seen := byModule[mn]; !seen {
			order = append(order, mn)
		}
		byModule[mn] = append(byModule[mn], def)
	}
	var hostMods []api.Module
	for _, moduleName := range order {
		var nsObj *goja.Object
		if importsObj != nil {
			nsObj, _ = importsObj.Get(moduleName).(*goja.Object)
		}
		builder := e.wasmRT().NewHostModuleBuilder(moduleName)
		for _, def := range byModule[moduleName] {
			_, name, _ := def.Import()
			var fn goja.Callable
			if nsObj != nil {
				fn, _ = goja.AssertFunction(nsObj.Get(name))
			}
			if fn == nil {
				return hostMods, e.wasmError("LinkError", "import "+moduleName+"."+name+" is not a function")
			}
			builder.NewFunctionBuilder().
				WithGoModuleFunction(e.hostImportFunc(fn, def), def.ParamTypes(), def.ResultTypes()).
				Export(name)
		}
		hm, err := builder.Instantiate(ctx)
		if err != nil {
			return hostMods, e.wasmError("LinkError", err.Error())
		}
		hostMods = append(hostMods, hm)
	}
	return hostMods, nil
}

func (e *wasmEnv) hostImportFunc(fn goja.Callable, def api.FunctionDefinition) api.GoModuleFunc {
	params := def.ParamTypes()
	results := def.ResultTypes()
	return func(ctx context.Context, mod api.Module, stack []uint64) {
		args := make([]goja.Value, len(params))
		for i, t := range params {
			args[i] = e.fromWasmValue(stack[i], t)
		}
		ret, err := fn(goja.Undefined(), args...)
		if err != nil {
			panic(err)
		}
		e.toWasmResults(stack, ret, results)
	}
}

func (e *wasmEnv) wasmExports(mod api.Module, compiled wazero.CompiledModule, lm *budgetMemory, globalNames []string) *goja.Object {
	exp := e.rt.NewObject()
	for _, name := range globalNames {
		if g := mod.ExportedGlobal(name); g != nil {
			_ = exp.Set(name, e.wrapWasmGlobal(g))
		}
	}
	for name := range compiled.ExportedFunctions() {
		fn := mod.ExportedFunction(name)
		if fn == nil {
			continue
		}
		_ = exp.Set(name, e.wrapWasmFunction(fn))
	}
	for name := range compiled.ExportedMemories() {
		if mem := mod.Memory(); mem != nil {
			_ = exp.Set(name, e.wrapWasmMemory(mem, lm))
		}
	}
	return exp
}

func (e *wasmEnv) wrapWasmFunction(fn api.Function) goja.Value {
	def := fn.Definition()
	params := def.ParamTypes()
	results := def.ResultTypes()
	return e.rt.ToValue(func(call goja.FunctionCall) goja.Value {
		args := make([]uint64, len(params))
		for i, t := range params {
			args[i] = e.toWasmValue(call.Argument(i), t)
		}
		ctx, cancel := e.wasmCtx()
		defer cancel()
		out, err := fn.Call(ctx, args...)
		if err != nil {
			var exc *goja.Exception
			if errors.As(err, &exc) {
				panic(exc.Value())
			}
			panic(e.wasmError("RuntimeError", err.Error()))
		}
		switch len(results) {
		case 0:
			return goja.Undefined()
		case 1:
			return e.fromWasmValue(out[0], results[0])
		default:
			vals := make([]interface{}, len(results))
			for i, t := range results {
				vals[i] = e.fromWasmValue(out[i], t)
			}
			return e.rt.NewArray(vals...)
		}
	})
}

// wrapWasmMemory exposes an instance memory. Its buffer views the instance's
// bytes; every grow (from wasm or JS) detaches it, as the spec says, because
// the bytes may have moved. lm is nil for a memory the budget did not allocate.
func (e *wasmEnv) wrapWasmMemory(mem api.Memory, lm *budgetMemory) *goja.Object {
	o := e.rt.NewObject()
	_ = o.SetPrototype(e.memoryProto)
	_ = o.DefineDataPropertySymbol(goja.SymToStringTag, e.rt.ToValue("WebAssembly.Memory"), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
	var cachedSize uint32
	var cachedBuf *goja.ArrayBuffer
	detach := func() {
		if cachedBuf != nil {
			cachedBuf.Detach()
			cachedBuf = nil
		}
	}
	if lm != nil {
		lm.onGrow = detach
	}
	e.accessor(o, "buffer", func() goja.Value {
		if size := mem.Size(); cachedBuf == nil || size != cachedSize {
			detach()
			raw, _ := mem.Read(0, size)
			ab := e.rt.NewArrayBuffer(raw)
			cachedBuf, cachedSize = &ab, size
		}
		return e.rt.ToValue(*cachedBuf)
	})
	o.Set("grow", func(call goja.FunctionCall) goja.Value {
		delta := e.wasmU32(call.Argument(0), "WebAssembly.Memory.grow(): Argument 0")
		prev, ok := mem.Grow(delta)
		if !ok {
			panic(e.wasmError("RangeError", "WebAssembly.Memory.grow: would exceed the memory's maximum"))
		}
		return e.rt.ToValue(prev)
	})
	return o
}

func (e *wasmEnv) newWasmMemory(call goja.ConstructorCall) *goja.Object {
	desc, _ := call.Argument(0).(*goja.Object)
	if desc == nil {
		panic(e.rt.NewTypeError("WebAssembly.Memory: descriptor must be an object"))
	}
	initialV := desc.Get("initial")
	if initialV == nil || goja.IsUndefined(initialV) {
		panic(e.rt.NewTypeError("WebAssembly.Memory: descriptor.initial is required"))
	}
	initial := int(e.wasmU32(initialV, "WebAssembly.Memory(): Property 'initial'"))
	if initial > maxWasmMemoryPages {
		panic(e.wasmError("RangeError", "WebAssembly.Memory(): Property 'initial' is above the upper bound"))
	}
	maxV := desc.Get("maximum")
	hasMax := maxV != nil && !goja.IsUndefined(maxV)
	maximum := initial
	if hasMax {
		maximum = int(e.wasmU32(maxV, "WebAssembly.Memory(): Property 'maximum'"))
		if maximum < initial || maximum > maxWasmMemoryPages {
			panic(e.wasmError("RangeError", "WebAssembly.Memory(): Property 'maximum' is out of range"))
		}
	}
	sharedV := desc.Get("shared")
	if sharedV != nil && sharedV.ToBoolean() {
		panic(e.rt.NewTypeError("WebAssembly.Memory: shared memory is not supported"))
	}
	if uint64(initial)*wasmPageSize > defaultMaxWasmMemoryBytes {
		panic(e.wasmError("RangeError", "WebAssembly.Memory(): initial exceeds the 256 MiB memory quota"))
	}
	return e.wrapNonSharedWasmMemory(initial*wasmPageSize, hasMax, maximum*wasmPageSize)
}

func (e *wasmEnv) wrapNonSharedWasmMemory(initialLen int, hasMax bool, maxLen int) *goja.Object {
	o := e.rt.NewObject()
	_ = o.SetPrototype(e.memoryProto)
	_ = o.DefineDataPropertySymbol(goja.SymToStringTag, e.rt.ToValue("WebAssembly.Memory"), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
	data := make([]byte, initialLen)
	cachedBuf := e.rt.NewArrayBuffer(data)
	e.accessor(o, "buffer", func() goja.Value { return e.rt.ToValue(cachedBuf) })
	o.Set("grow", func(call goja.FunctionCall) goja.Value {
		delta := e.wasmU32(call.Argument(0), "WebAssembly.Memory.grow(): Argument 0")
		prevPages := len(data) / wasmPageSize
		newLen := (uint64(prevPages) + uint64(delta)) * wasmPageSize // cannot overflow: both below 2^32
		if hasMax && newLen > uint64(maxLen) {
			panic(e.wasmError("RangeError", "WebAssembly.Memory.grow: would exceed the memory's maximum"))
		}
		if newLen > defaultMaxWasmMemoryBytes {
			panic(e.wasmError("RangeError", "WebAssembly.Memory.grow: would exceed the configured memory quota"))
		}
		grown := make([]byte, newLen)
		copy(grown, data)
		data = grown
		cachedBuf.Detach()
		cachedBuf = e.rt.NewArrayBuffer(data)
		return e.rt.ToValue(prevPages)
	})
	return o
}

func (e *wasmEnv) wasmBytes(v goja.Value) ([]byte, bool) {
	data, ok := bufferSourceBytes(v)
	if !ok || len(data) == 0 || int64(len(data)) > defaultMaxWasmModuleBytes {
		return nil, false
	}
	return data, true
}

func bufferSourceBytes(v goja.Value) ([]byte, bool) {
	obj, ok := v.(*goja.Object)
	if !ok {
		return nil, false
	}
	if ab, ok := obj.Export().(goja.ArrayBuffer); ok {
		return append([]byte(nil), ab.Bytes()...), true
	}
	bufV := obj.Get("buffer")
	bufObj, ok := bufV.(*goja.Object)
	if !ok {
		return nil, false
	}
	ab, ok := bufObj.Export().(goja.ArrayBuffer)
	if !ok {
		return nil, false
	}
	raw := ab.Bytes()
	off := int(obj.Get("byteOffset").ToInteger())
	length := int(obj.Get("byteLength").ToInteger())
	if off < 0 || length < 0 || off+length > len(raw) {
		return nil, false
	}
	return append([]byte(nil), raw[off:off+length]...), true
}

func (e *wasmEnv) toWasmValue(v goja.Value, t api.ValueType) uint64 {
	switch t {
	case api.ValueTypeI32:
		return uint64(uint32(v.ToInteger()))
	case api.ValueTypeI64:
		bi, ok := v.Export().(*big.Int)
		if !ok {
			panic(e.rt.NewTypeError("WebAssembly: an i64 parameter requires a BigInt, not a Number"))
		}
		return wrapBigIntTo64(bi)
	case api.ValueTypeF32:
		return api.EncodeF32(float32(v.ToFloat()))
	case api.ValueTypeF64:
		return api.EncodeF64(v.ToFloat())
	default:
		panic(e.rt.NewTypeError("WebAssembly: unsupported value type (only i32/i64/f32/f64 are modelled)"))
	}
}

func (e *wasmEnv) fromWasmValue(raw uint64, t api.ValueType) goja.Value {
	switch t {
	case api.ValueTypeI32:
		return e.rt.ToValue(api.DecodeI32(raw))
	case api.ValueTypeI64:
		return e.rt.ToValue(big.NewInt(int64(raw)))
	case api.ValueTypeF32:
		return e.rt.ToValue(api.DecodeF32(raw))
	case api.ValueTypeF64:
		return e.rt.ToValue(api.DecodeF64(raw))
	default:
		return goja.Undefined()
	}
}

func (e *wasmEnv) toWasmResults(stack []uint64, ret goja.Value, results []api.ValueType) {
	switch len(results) {
	case 0:
		return
	case 1:
		stack[0] = e.toWasmValue(ret, results[0])
	default:
		arr, ok := ret.(*goja.Object)
		if !ok {
			panic(e.rt.NewTypeError("WebAssembly: a multi-result import must return an array"))
		}
		for i, t := range results {
			stack[i] = e.toWasmValue(arr.Get(strconv.Itoa(i)), t)
		}
	}
}

func wrapBigIntTo64(bi *big.Int) uint64 {
	mod := new(big.Int).Mod(bi, wasm64Mask)
	return mod.Uint64()
}

var wasm64Mask = new(big.Int).Lsh(big.NewInt(1), 64)
