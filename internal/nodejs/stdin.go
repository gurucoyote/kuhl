package nodejs

import (
	"os"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/eventloop"
)

// stdinStream answers process.stdin. kuhl had none: readline over a child's
// pipe worked, readline over the process's own stdin did not, and a script that
// asks a question through a pipe needs exactly that.
//
// The shape follows node's readable stream as far as readline needs it: on,
// once, off, pause, resume, setEncoding, and "data"/"end"/"close". Reading starts
// with the first "data" listener (node's flowing mode), so a script that never
// looks at stdin never blocks on it.
type stdinStream struct {
	rt   *goja.Runtime
	file *os.File
	host *liveHost
	obj  *goja.Object

	mu       sync.Mutex
	handlers map[string][]goja.Callable
	started  bool
	paused   bool
	ended    bool
	// keep holds the loop open while stdin is being read, the way an open read
	// holds node's process alive. Without it a script that only listens on
	// stdin ended before the first chunk arrived.
	keep *eventloop.Timer
}

func isCharDevice(f *os.File) bool {
	if f == nil {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// installStdin hangs process.stdin off the process object.
func installStdin(rt *goja.Runtime, process *goja.Object, file *os.File, host *liveHost) {
	st := &stdinStream{
		rt:       rt,
		file:     file,
		host:     host,
		handlers: make(map[string][]goja.Callable),
	}
	so := rt.NewObject()
	st.obj = so

	_ = so.Set("fd", 0)
	_ = so.Set("isTTY", isCharDevice(file))
	_ = so.Set("readable", true)

	add := func(call goja.FunctionCall) goja.Value {
		name := call.Argument(0).String()
		if fn, ok := goja.AssertFunction(call.Argument(1)); ok {
			st.mu.Lock()
			st.handlers[name] = append(st.handlers[name], fn)
			st.mu.Unlock()
			if name == "data" || name == "readable" {
				st.start()
			}
		}
		return so
	}
	_ = so.Set("on", add)
	_ = so.Set("addListener", add)
	_ = so.Set("once", add)
	_ = so.Set("off", func(call goja.FunctionCall) goja.Value {
		name := call.Argument(0).String()
		st.mu.Lock()
		delete(st.handlers, name)
		st.mu.Unlock()
		return so
	})
	_ = so.Set("removeListener", so.Get("off"))
	_ = so.Set("pause", func(goja.FunctionCall) goja.Value {
		st.mu.Lock()
		st.paused = true
		st.mu.Unlock()
		return so
	})
	_ = so.Set("resume", func(goja.FunctionCall) goja.Value {
		st.mu.Lock()
		st.paused = false
		host := st.host
		pending := len(st.handlers["data"])
		st.mu.Unlock()
		if pending > 0 && host == nil {
			st.start()
		}
		return so
	})
	_ = so.Set("setEncoding", func(goja.FunctionCall) goja.Value { return so })
	_ = so.Set("destroy", func(goja.FunctionCall) goja.Value {
		st.mu.Lock()
		st.ended = true
		st.mu.Unlock()
		return so
	})

	_ = process.Set("stdin", so)
}

// start reads the file in the background and hands every chunk to the loop. It
// runs once; the flag lives under the same mutex as the handlers.
func (s *stdinStream) start() {
	s.mu.Lock()
	if s.started || s.ended {
		s.mu.Unlock()
		return
	}
	s.started = true
	file, host := s.file, s.host
	s.mu.Unlock()

	if host != nil && host.loop != nil {
		keep := host.loop.SetTimeout(func(*goja.Runtime) {}, time.Hour)
		s.mu.Lock()
		s.keep = keep
		s.mu.Unlock()
	}

	deliver := func(fn func()) {
		if host == nil {
			fn()
			return
		}
		host.Go(func(*goja.Runtime) { fn() })
	}

	go func() {
		if file == nil {
			deliver(func() { s.emit("end"); s.emit("close") })
			return
		}
		buf := make([]byte, 64<<10)
		for {
			n, err := file.Read(buf)
			if n > 0 {
				chunk := append([]byte(nil), buf[:n]...)
				deliver(func() {
					s.mu.Lock()
					paused := s.paused
					s.mu.Unlock()
					if !paused {
						s.emitBuffer("data", chunk)
					}
				})
			}
			if err != nil {
				deliver(func() {
					s.mu.Lock()
					s.ended = true
					keep := s.keep
					s.keep = nil
					s.mu.Unlock()
					if keep != nil && host != nil && host.loop != nil {
						host.loop.ClearTimeout(keep)
					}
					s.emit("end")
					s.emit("close")
				})
				return
			}
		}
	}()
}

// emitBuffer hands a chunk to the handlers as a Buffer, like node's stream
// does: a script that reads bytes (an encoding, a binary protocol) must not
// get a string cut in the middle of a character.
func (s *stdinStream) emitBuffer(name string, chunk []byte) {
	buffer := s.rt.Get("Buffer")
	if buffer == nil || goja.IsUndefined(buffer) {
		s.emit(name, string(chunk))
		return
	}
	from, ok := goja.AssertFunction(buffer.ToObject(s.rt).Get("from"))
	if !ok {
		s.emit(name, string(chunk))
		return
	}
	value, err := from(goja.Undefined(), s.rt.ToValue(chunk))
	if err != nil {
		s.emit(name, string(chunk))
		return
	}
	s.emitValues(name, value)
}

// emitValues is emit with a ready-made value.
func (s *stdinStream) emitValues(name string, value goja.Value) {
	s.mu.Lock()
	fns := append([]goja.Callable(nil), s.handlers[name]...)
	s.mu.Unlock()
	for _, fn := range fns {
		if _, err := fn(s.obj, value); err != nil {
			// A throwing listener is an uncaught exception in node too; letting
			// it out of the loop keeps the exit code and the stack the same.
			panic(err)
		}
	}
}

// emit runs the handlers for a name on the loop goroutine.
func (s *stdinStream) emit(name string, args ...any) {
	s.mu.Lock()
	fns := append([]goja.Callable(nil), s.handlers[name]...)
	s.mu.Unlock()
	if len(fns) == 0 {
		return
	}
	values := make([]goja.Value, len(args))
	for i, a := range args {
		values[i] = s.rt.ToValue(a)
	}
	for _, fn := range fns {
		if _, err := fn(s.obj, values...); err != nil {
			panic(err)
		}
	}
}
