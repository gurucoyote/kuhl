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
//   - Exported functions and an exported linear memory. Table and Global
//     imports/exports are not modelled.
//   - WASI is not wired; a module importing wasi_snapshot_preview1 fails with a
//     LinkError naming the missing import.
//   - compileStreaming/instantiateStreaming live in js/web-api.js: they await
//     Response.arrayBuffer() and call the synchronous core here.
//   - No shared memory (the engine gates that behind cross-origin isolation,
//     which kuhl does not have); new WebAssembly.Memory({shared:true}) throws.
//   - A module's size and linear-memory growth are capped (32 MiB, 256 MiB),
//     and a call is stopped by the session's timeout when one is set.

import (
	"context"
	"errors"
	"math/big"
	"strconv"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

const (
	defaultMaxWasmModuleBytes = 32 << 20  // 32 MiB
	defaultMaxWasmMemoryBytes = 256 << 20 // 256 MiB
	wasmPageSize              = 64 << 10
	maxWasmMemoryPages        = (1 << 32) / wasmPageSize // 65536 pages = 4 GiB
)

type wasmModuleState struct {
	compiled wazero.CompiledModule
}

type wasmEnv struct {
	rt      *goja.Runtime
	timeout time.Duration

	rtMu    sync.Mutex
	runtime wazero.Runtime

	moduleProto   *goja.Object
	instanceProto *goja.Object
	memoryProto   *goja.Object
	errorProtos   map[string]*goja.Object
	modules       map[*goja.Object]wasmModuleState

	instantiateMu sync.Mutex
}

func installWasm(rt *goja.Runtime, timeout time.Duration) *wasmEnv {
	e := &wasmEnv{
		rt:          rt,
		timeout:     timeout,
		errorProtos: map[string]*goja.Object{},
		modules:     map[*goja.Object]wasmModuleState{},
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

func (e *wasmEnv) wasmError(name, msg string) goja.Value {
	obj := e.rt.NewGoError(errors.New(msg))
	if proto := e.errorProtos[name]; proto != nil {
		_ = obj.SetPrototype(proto)
	}
	_ = obj.Set("name", name)
	_ = obj.Set("message", msg)
	return obj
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
		return e.wasmResolved(e.wrapWasmModule(compiled))
	})
	o.Set("instantiate", func(call goja.FunctionCall) goja.Value {
		importsArg := call.Argument(1)
		if compiled, ok := e.wasmModuleOf(call.Argument(0)); ok {
			inst, errv := e.instantiateWasm(compiled, importsArg)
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
		inst, errv := e.instantiateWasm(compiled, importsArg)
		if errv != nil {
			return e.wasmRejected(errv)
		}
		result := e.rt.NewObject()
		_ = result.Set("module", e.wrapWasmModule(compiled))
		_ = result.Set("instance", inst)
		return e.wasmResolved(result)
	})
	_ = e.rt.Set("WebAssembly", o)
}

func (e *wasmEnv) installClassIdentity(o *goja.Object) {
	e.moduleProto = e.rt.NewObject()
	e.instanceProto = e.rt.NewObject()
	e.memoryProto = e.rt.NewObject()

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
		return e.wrapWasmModule(compiled)
	}
	instanceCtor := func(call goja.ConstructorCall) *goja.Object {
		compiled, ok := e.wasmModuleOf(call.Argument(0))
		if !ok {
			panic(e.rt.NewTypeError("WebAssembly.Instance: first argument is not a WebAssembly.Module"))
		}
		inst, errv := e.instantiateWasm(compiled, call.Argument(1))
		if errv != nil {
			panic(errv)
		}
		return inst
	}
	o.Set("Module", e.classCtor("Module", e.moduleProto, moduleCtor))
	o.Set("Instance", e.classCtor("Instance", e.instanceProto, instanceCtor))

	memoryCtor := func(call goja.ConstructorCall) *goja.Object { return e.newWasmMemory(call) }
	o.Set("Memory", e.classCtor("Memory", e.memoryProto, memoryCtor))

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

func (e *wasmEnv) wrapWasmModule(compiled wazero.CompiledModule) *goja.Object {
	o := e.rt.NewObject()
	_ = o.SetPrototype(e.moduleProto)
	e.modules[o] = wasmModuleState{compiled: compiled}
	return o
}

func (e *wasmEnv) wasmModuleOf(v goja.Value) (wazero.CompiledModule, bool) {
	obj, ok := v.(*goja.Object)
	if !ok {
		return nil, false
	}
	st, found := e.modules[obj]
	return st.compiled, found
}

func (e *wasmEnv) instantiateWasm(compiled wazero.CompiledModule, importsArg goja.Value) (*goja.Object, goja.Value) {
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
	mod, err := e.wasmRT().InstantiateModule(ctx, compiled, wazero.NewModuleConfig().WithName("").WithStartFunctions())
	if err != nil {
		return nil, e.wasmError("LinkError", err.Error())
	}
	inst := e.rt.NewObject()
	_ = inst.SetPrototype(e.instanceProto)
	_ = inst.Set("exports", e.wasmExports(mod, compiled))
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

func (e *wasmEnv) wasmExports(mod api.Module, compiled wazero.CompiledModule) *goja.Object {
	exp := e.rt.NewObject()
	for name := range compiled.ExportedFunctions() {
		fn := mod.ExportedFunction(name)
		if fn == nil {
			continue
		}
		_ = exp.Set(name, e.wrapWasmFunction(fn))
	}
	for name := range compiled.ExportedMemories() {
		if mem := mod.Memory(); mem != nil {
			_ = exp.Set(name, e.wrapWasmMemory(mem))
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

func (e *wasmEnv) wrapWasmMemory(mem api.Memory) *goja.Object {
	o := e.rt.NewObject()
	_ = o.SetPrototype(e.memoryProto)
	_ = o.DefineDataPropertySymbol(goja.SymToStringTag, e.rt.ToValue("WebAssembly.Memory"), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
	var cachedSize uint32 = 0xffffffff
	var cachedBuf goja.Value
	refresh := func() goja.Value {
		size := mem.Size()
		if size != cachedSize {
			raw, _ := mem.Read(0, size)
			cachedBuf = e.rt.ToValue(e.rt.NewArrayBuffer(raw))
			cachedSize = size
		}
		return cachedBuf
	}
	e.accessor(o, "buffer", refresh)
	o.Set("grow", func(call goja.FunctionCall) goja.Value {
		delta := uint32(call.Argument(0).ToInteger())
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
	initial := int(initialV.ToInteger())
	if initial < 0 || uint32(initial) > maxWasmMemoryPages {
		panic(e.wasmError("RangeError", "WebAssembly.Memory: initial is out of range"))
	}
	maxV := desc.Get("maximum")
	hasMax := maxV != nil && !goja.IsUndefined(maxV)
	maximum := initial
	if hasMax {
		maximum = int(maxV.ToInteger())
		if maximum < initial || uint32(maximum) > maxWasmMemoryPages {
			panic(e.wasmError("RangeError", "WebAssembly.Memory: maximum is out of range"))
		}
	}
	sharedV := desc.Get("shared")
	if sharedV != nil && sharedV.ToBoolean() {
		panic(e.rt.NewTypeError("WebAssembly.Memory: shared memory is not supported"))
	}
	capPages := initial
	if hasMax {
		capPages = maximum
	}
	if uint64(capPages)*wasmPageSize > defaultMaxWasmMemoryBytes {
		panic(e.wasmError("RangeError", "WebAssembly.Memory: maximum exceeds the configured memory quota"))
	}
	return e.wrapNonSharedWasmMemory(initial*wasmPageSize, hasMax, maximum*wasmPageSize)
}

func (e *wasmEnv) wrapNonSharedWasmMemory(initialLen int, hasMax bool, maxLen int) *goja.Object {
	o := e.rt.NewObject()
	_ = o.SetPrototype(e.memoryProto)
	_ = o.DefineDataPropertySymbol(goja.SymToStringTag, e.rt.ToValue("WebAssembly.Memory"), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
	data := make([]byte, initialLen)
	cachedLen := -1
	var cachedBuf goja.ArrayBuffer
	refresh := func() goja.ArrayBuffer {
		if len(data) != cachedLen {
			cachedBuf = e.rt.NewArrayBuffer(data)
			cachedLen = len(data)
		}
		return cachedBuf
	}
	e.accessor(o, "buffer", func() goja.Value { return e.rt.ToValue(refresh()) })
	o.Set("grow", func(call goja.FunctionCall) goja.Value {
		delta := int(call.Argument(0).ToInteger())
		if delta < 0 {
			panic(e.wasmError("RangeError", "WebAssembly.Memory.grow: delta must not be negative"))
		}
		prevPages := len(data) / wasmPageSize
		newLen := (prevPages + delta) * wasmPageSize
		if hasMax && newLen > maxLen {
			panic(e.wasmError("RangeError", "WebAssembly.Memory.grow: would exceed the memory's maximum"))
		}
		if newLen > defaultMaxWasmMemoryBytes {
			panic(e.wasmError("RangeError", "WebAssembly.Memory.grow: would exceed the configured memory quota"))
		}
		grown := make([]byte, newLen)
		copy(grown, data)
		data = grown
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
