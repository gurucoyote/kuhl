package nodejs

import (
	"fmt"
	"strings"

	"github.com/dop251/goja"
)

// Error.captureStackTrace, Error.prepareStackTrace and Error.stackTraceLimit.
//
// goja keeps real frames while a script runs (Runtime.CaptureCallStack), so the
// CallSite objects a library expects do not have to be faked: file, line,
// column and function name come from the program. What V8 hides as "native"
// frames (our own goja side) is dropped, the same way Node drops internal
// frames.
func installStackError(rt *goja.Runtime) {
	ctor := rt.Get("Error")
	if ctor == nil {
		return
	}
	errObj := ctor.ToObject(rt)
	// Node's default; depd raises it while it takes its own stack.
	_ = errObj.Set("stackTraceLimit", 10)
	_ = errObj.Set("captureStackTrace", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0)
		if goja.IsUndefined(target) || goja.IsNull(target) {
			panic(rt.NewTypeError("Error.captureStackTrace requires an object"))
		}
		obj := target.ToObject(rt)

		frames := callStackFrames(rt)
		// A ctor argument asks for frames below that constructor, as V8 does
		// (Error.captureStackTrace(err, MyError) starts at MyError's caller).
		// goja has no constructor identity per frame, so it is ignored - saying
		// that in the comment is better than pretending.
		_ = call.Argument(1)

		limit := int64(10)
		if v := errObj.Get("stackTraceLimit"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			limit = v.ToInteger()
		}
		if limit >= 0 && int64(len(frames)) > limit {
			frames = frames[:limit]
		}

		values := make([]goja.Value, 0, len(frames))
		for _, f := range frames {
			values = append(values, frameValue(rt, f))
		}
		if prep, ok := goja.AssertFunction(errObj.Get("prepareStackTrace")); ok {
			subject := target
			if goja.IsUndefined(subject) || goja.IsNull(subject) {
				subject = rt.ToValue(rt.NewObject())
			}
			out, err := prep(goja.Undefined(), subject, rt.ToValue(values))
			if err != nil {
				panic(err)
			}
			_ = obj.Set("stack", out)
			return goja.Undefined()
		}
		_ = obj.Set("stack", formatStack(rt, obj, frames))
		return goja.Undefined()
	})
}

// callStackFrames drops the frames that belong to kuhl itself. CaptureCallStack
// is called from a Go function, so its own frames never appear; native frames
// (a Go built-in calling back into JS) do, and Node does not show them.
func callStackFrames(rt *goja.Runtime) []goja.StackFrame {
	all := rt.CaptureCallStack(0, nil)
	out := make([]goja.StackFrame, 0, len(all))
	for _, f := range all {
		name := f.SrcName()
		if name == "<native>" || name == "" {
			continue
		}
		out = append(out, f)
	}
	return out
}

// formatStack is V8's text form: name: message, then one "at" line per frame.
func formatStack(rt *goja.Runtime, obj *goja.Object, frames []goja.StackFrame) string {
	name := "Error"
	msg := ""
	if v := obj.Get("name"); v != nil && !goja.IsUndefined(v) {
		name = v.String()
	}
	if v := obj.Get("message"); v != nil && !goja.IsUndefined(v) {
		msg = v.String()
	}
	var b strings.Builder
	b.WriteString(name)
	if msg != "" {
		b.WriteString(": ")
		b.WriteString(msg)
	}
	for _, f := range frames {
		b.WriteString("\n    at ")
		b.WriteString(frameText(f))
	}
	return b.String()
}

func frameText(f goja.StackFrame) string {
	pos := f.Position()
	loc := fmt.Sprintf("%s:%d:%d", f.SrcName(), pos.Line, pos.Column)
	fn := f.FuncName()
	if fn == "<anonymous>" || fn == "" {
		return loc
	}
	return fn + " (" + loc + ")"
}

// frameValue is one CallSite: the methods depd, debug and stack filters call.
// Column is goja's column, line is the line of the call in the source.
func frameValue(rt *goja.Runtime, f goja.StackFrame) goja.Value {
	pos := f.Position()
	fn := f.FuncName()
	obj := rt.NewObject()
	_ = obj.Set("getFileName", func(goja.FunctionCall) goja.Value { return rt.ToValue(f.SrcName()) })
	_ = obj.Set("getScriptNameOrSourceURL", func(goja.FunctionCall) goja.Value { return rt.ToValue(f.SrcName()) })
	_ = obj.Set("getLineNumber", func(goja.FunctionCall) goja.Value { return rt.ToValue(pos.Line) })
	_ = obj.Set("getColumnNumber", func(goja.FunctionCall) goja.Value { return rt.ToValue(pos.Column) })
	_ = obj.Set("getFunctionName", func(goja.FunctionCall) goja.Value {
		if fn == "<anonymous>" || fn == "" {
			return goja.Null()
		}
		return rt.ToValue(fn)
	})
	// An anonymous function's useful name is its caller's, which is a V8
	// detail; null is honest and libraries only use it for display.
	_ = obj.Set("getMethodName", func(goja.FunctionCall) goja.Value { return goja.Null() })
	_ = obj.Set("getTypeName", func(goja.FunctionCall) goja.Value { return goja.Null() })
	_ = obj.Set("getThis", func(goja.FunctionCall) goja.Value { return goja.Null() })
	_ = obj.Set("isEval", func(goja.FunctionCall) goja.Value { return rt.ToValue(false) })
	_ = obj.Set("isNative", func(goja.FunctionCall) goja.Value { return rt.ToValue(f.SrcName() == "<native>") })
	_ = obj.Set("isConstructor", func(goja.FunctionCall) goja.Value { return rt.ToValue(false) })
	_ = obj.Set("isToplevel", func(goja.FunctionCall) goja.Value { return rt.ToValue(false) })
	_ = obj.Set("getEvalOrigin", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
	_ = obj.Set("toString", func(goja.FunctionCall) goja.Value { return rt.ToValue(frameText(f)) })
	return obj
}
