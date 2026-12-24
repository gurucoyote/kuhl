package nodejs

// http server, on top of Go's net/http.
//
// kuhl has no socket layer of its own, and writing an HTTP parser here would be
// work without a reason: Go's http.Server already parses requests, keeps
// connections alive and handles chunking. What is missing is the JS side, so a
// Go handler translates each request into the objects express expects -
// IncomingMessage and ServerResponse - and runs the listener on the event loop.
//
// Threading: the handler runs in a goroutine of the http server, the JS runs on
// the loop goroutine. Every touch of the runtime goes through host.Go, and the
// handler blocks until the response is finished, so a ResponseWriter is only
// ever written from the loop goroutine.

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
	"github.com/dop251/goja_nodejs/eventloop"
)

// serverState is one listening (or created) http.Server in JS. The JS object
// holds no fields of its own; every property a script reads is answered here.
type serverState struct {
	rt     *goja.Runtime
	host   *liveHost
	obj    *goja.Object
	srv    *http.Server
	ln     net.Listener
	keep   *eventloop.Interval
	mu     sync.Mutex
	closed bool
	// handler is the request listener from createServer; nil means no listener.
	handler goja.Callable
	listen  map[string][]goja.Callable
	tlsConf *tls.Config
	// h2 marks an http2 server: createServer wraps the handler for h2c,
	// createSecureServer configures TLS for h2 (allowHTTP1 keeps 1.1).
	h2         bool
	allowHTTP1 bool
}

func installServer(rt *goja.Runtime, exports *goja.Object, scheme string) {
	incoming := func(call goja.ConstructorCall) *goja.Object {
		// Only a prototype for express to inherit from; instances are built by
		// the handler below.
		return call.This
	}
	_ = exports.Set("IncomingMessage", rt.ToValue(incoming))

	response := func(call goja.ConstructorCall) *goja.Object {
		return call.This
	}
	_ = exports.Set("ServerResponse", rt.ToValue(response))

	serverCtor := func(call goja.ConstructorCall) *goja.Object {
		var handler goja.Callable
		if fn, ok := goja.AssertFunction(call.Argument(0)); ok {
			handler = fn
		}
		buildServer(call.This, rt, handler, nil)
		return call.This
	}
	_ = exports.Set("Server", rt.ToValue(serverCtor))

	_ = exports.Set("createServer", func(call goja.FunctionCall) goja.Value {
		var handler goja.Callable
		var opts *goja.Object
		if fn, ok := goja.AssertFunction(call.Argument(0)); ok {
			handler = fn
		} else if o := argObject(rt, call.Argument(0)); o != nil {
			opts = o
		}
		if fn, ok := goja.AssertFunction(call.Argument(1)); ok {
			handler = fn
		}
		var conf *tls.Config
		if opts != nil {
			conf = tlsConfigFrom(rt, opts)
		}
		if scheme == "https" && conf == nil {
			panic(rt.NewTypeError("https.createServer needs key and cert"))
		}
		return newServerObject(rt, handler, conf)
	})
}

// newServerObject builds a server independent of the constructor call, so
// createServer returns exactly what `new http.Server(listener)` would.
func newServerObject(rt *goja.Runtime, handler goja.Callable, conf *tls.Config) *goja.Object {
	obj := rt.NewObject()
	buildServer(obj, rt, handler, conf)
	return obj
}

func buildServer(obj *goja.Object, rt *goja.Runtime, handler goja.Callable, conf *tls.Config) *serverState {
	st := &serverState{rt: rt, host: hostOf(rt), obj: obj, handler: handler, tlsConf: conf, listen: map[string][]goja.Callable{}}
	installServerMethods(st)
	// A server the script left open must not outlive its run: the port stays
	// bound, and serverStates keeps it and its runtime.
	st.host.OnClose(func() { st.shutdown() })
	return st
}

func hostOf(rt *goja.Runtime) *liveHost {
	if s := stateOf(rt); s != nil {
		return s.host
	}
	return nil
}

// serverStateOf finds the state behind a server object. The object itself
// keeps nothing, so the state is looked up in the map that createServer filled.
var serverStates = struct {
	sync.Mutex
	m map[*goja.Object]*serverState
}{m: map[*goja.Object]*serverState{}}

func rememberServer(obj *goja.Object, st *serverState) {
	serverStates.Lock()
	serverStates.m[obj] = st
	serverStates.Unlock()
}

func forgetServer(obj *goja.Object) {
	serverStates.Lock()
	delete(serverStates.m, obj)
	serverStates.Unlock()
}

func serverStateOf(obj *goja.Object) *serverState {
	if obj == nil {
		return nil
	}
	serverStates.Lock()
	defer serverStates.Unlock()
	return serverStates.m[obj]
}

func installServerMethods(st *serverState) {
	obj := st.obj
	rememberServer(obj, st)

	// EventEmitter surface. A real emitter would need the events module; the
	// methods and the two names express and node's own libraries use are enough.
	_ = obj.Set("on", func(call goja.FunctionCall) goja.Value {
		name := arg(call, 0).String()
		if fn, ok := goja.AssertFunction(call.Argument(1)); ok {
			st.listen[name] = append(st.listen[name], fn)
		}
		return obj
	})
	_ = obj.Set("once", obj.Get("on"))
	_ = obj.Set("addListener", obj.Get("on"))
	_ = obj.Set("removeListener", func(call goja.FunctionCall) goja.Value {
		name := arg(call, 0).String()
		fn, ok := goja.AssertFunction(call.Argument(1))
		if !ok {
			return obj
		}
		var keep []goja.Callable
		want := st.rt.ToValue(fn)
		for _, l := range st.listen[name] {
			if st.rt.ToValue(l).SameAs(want) {
				continue
			}
			keep = append(keep, l)
		}
		st.listen[name] = keep
		return obj
	})
	_ = obj.Set("emit", func(call goja.FunctionCall) goja.Value {
		name := arg(call, 0).String()
		args := call.Arguments[1:]
		return st.rt.ToValue(st.emit(name, args...))
	})

	_ = obj.Set("listen", func(call goja.FunctionCall) goja.Value {
		st.listenOn(call)
		return obj
	})
	_ = obj.Set("close", func(call goja.FunctionCall) goja.Value {
		st.closeServer(call)
		return obj
	})
	_ = obj.Set("address", func(goja.FunctionCall) goja.Value {
		st.mu.Lock()
		ln := st.ln
		st.mu.Unlock()
		if ln == nil {
			return goja.Null()
		}
		a, ok := ln.Addr().(*net.TCPAddr)
		if !ok {
			return goja.Null()
		}
		o := st.rt.NewObject()
		_ = o.Set("address", a.IP.String())
		_ = o.Set("family", map[bool]string{true: "IPv6", false: "IPv4"}[a.IP.To4() == nil])
		_ = o.Set("port", a.Port)
		return o
	})
	_ = obj.Set("ref", func(goja.FunctionCall) goja.Value { return obj })
	_ = obj.Set("unref", func(goja.FunctionCall) goja.Value { return obj })
	_ = obj.Set("setTimeout", func(goja.FunctionCall) goja.Value { return obj })
	_ = obj.Set("getConnections", func(call goja.FunctionCall) goja.Value {
		if cb, ok := goja.AssertFunction(call.Argument(0)); ok {
			_, _ = cb(goja.Undefined(), rtNull(st.rt), st.rt.ToValue(0))
		}
		return obj
	})
}

func rtNull(rt *goja.Runtime) goja.Value { return goja.Null() }

// emit calls the listeners of one event. A listener that throws ends the script,
// which is what node does for an uncaught throw inside a listener.
// emit calls every listener registered for the event. Listeners stay: node
// keeps them for the server's whole life, and dropping them here made the
// upgrade handler disappear after the first WebSocket connection, so the
// second one hung without an answer.
func (st *serverState) emit(name string, args ...goja.Value) bool {
	listeners := st.listen[name]
	for _, fn := range listeners {
		if _, err := fn(st.obj, args...); err != nil {
			panic(err)
		}
	}
	return len(listeners) > 0
}

// listenOn parses node's listen shapes: listen(port[, host][, backlog][, cb]),
// listen({port, host}, cb) and listen(path, cb).
func (st *serverState) listenOn(call goja.FunctionCall) {
	var port int
	var host string
	var cb goja.Callable
	args := call.Arguments
	for _, a := range args {
		if fn, ok := goja.AssertFunction(a); ok {
			cb = fn
		}
	}
	first := args[0]
	// Only a real object is an options object; a number is a port and a string
	// is a path. argObject would wrap both and lose the host.
	if o, isObj := first.(*goja.Object); isObj {
		if v := o.Get("port"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			port = int(v.ToInteger())
		}
		if v := o.Get("host"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			host = v.String()
		}
	} else if s, ok := first.Export().(string); ok {
		// A path is not supported; a server on a unix socket is not what an
		// express app asks for.
		panic(st.rt.NewTypeError("net.listen: only tcp ports are supported, not " + s))
	} else if !goja.IsUndefined(first) && !goja.IsNull(first) {
		port = int(first.ToInteger())
		if len(args) > 1 {
			if s, ok := args[1].Export().(string); ok {
				host = s
			}
		}
	}

	// JoinHostPort brackets an IPv6 host ("::1" -> "[::1]:0").
	addr := net.JoinHostPort(host, itoa(port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		// Node reports a busy port as an 'error' event; without a listener it
		// throws, and that is the shape every script expects.
		if len(st.listen["error"]) == 0 {
			panic(st.rt.NewTypeError(err.Error()))
		}
		st.emit("error", st.rt.ToValue(st.rt.NewGoError(err)))
		return
	}
	if st.tlsConf != nil {
		ln = tls.NewListener(ln, st.tlsConf)
	}

	st.mu.Lock()
	st.ln = ln
	st.mu.Unlock()

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st.serve(w, r)
	})
	srv := &http.Server{Handler: handler}
	if st.h2 {
		// net/http speaks HTTP/2 itself since Go 1.24: Protocols covers both
		// the TLS case (ALPN already offered by st.tlsConf.NextProtos) and h2c
		// with prior knowledge, which x/net's h2c handler used to provide.
		protos := new(http.Protocols)
		protos.SetHTTP1(true)
		if st.tlsConf != nil {
			protos.SetHTTP2(true)
		} else {
			protos.SetUnencryptedHTTP2(true)
		}
		srv.Protocols = protos
	}
	st.srv = srv

	// The loop must not end while the server runs; the same keep handle pattern
	// the client response uses (http.go), cleared on close.
	if st.host != nil {
		st.keep = st.host.loop.SetInterval(func(*goja.Runtime) {}, 200*time.Millisecond)
	}
	go func() {
		err := srv.Serve(ln)
		// shutdown closes the listener before the server, so a deliberate
		// close can surface as net.ErrClosed instead of ErrServerClosed.
		st.mu.Lock()
		closed := st.closed
		st.mu.Unlock()
		if err != nil && !closed && !errors.Is(err, http.ErrServerClosed) {
			if st.host != nil {
				st.host.Go(func(rt *goja.Runtime) {
					st.emit("error", rt.ToValue(rt.NewGoError(err)))
				})
			}
		}
	}()

	// Node fires the callback and the 'listening' event after listen returned,
	// so a script may name the server inside the callback (const s = app.listen(..., () => s.address())).
	ready := func(rt *goja.Runtime) {
		if cb != nil {
			if _, err := cb(goja.Undefined()); err != nil {
				panic(err)
			}
		}
		st.emit("listening")
	}
	if st.host != nil {
		st.host.Go(ready)
	} else {
		ready(st.rt)
	}
}

// shutdown stops listening and drops the server from serverStates. It touches
// no JavaScript, so the host's close can call it after the run. It reports
// whether the server was still open.
func (st *serverState) shutdown() bool {
	st.mu.Lock()
	if st.closed {
		st.mu.Unlock()
		return false
	}
	st.closed = true
	ln, srv, keep := st.ln, st.srv, st.keep
	st.ln, st.keep = nil, nil
	st.mu.Unlock()

	forgetServer(st.obj)
	if keep != nil && st.host != nil {
		st.host.loop.ClearInterval(keep)
	}
	if ln != nil {
		_ = ln.Close()
	}
	if srv != nil {
		_ = srv.Close()
	}
	return true
}

func (st *serverState) closeServer(call goja.FunctionCall) {
	if !st.shutdown() {
		return
	}
	// Like node: the callback and 'close' come on a later turn, so a listener
	// added right after close() still hears it, and the callback gets no error.
	// cb is read now: goja reuses the argument slice after this call returns.
	cb, hasCB := goja.AssertFunction(call.Argument(0))
	finish := func(*goja.Runtime) {
		if hasCB {
			if _, err := cb(goja.Undefined()); err != nil {
				panic(err)
			}
		}
		st.emit("close")
	}
	if st.host == nil || !st.host.Go(finish) {
		finish(st.rt)
	}
}

// serve is the bridge for one request. It runs on a goroutine of the http
// server and blocks until the JS side finished the response.
func (st *serverState) serve(w http.ResponseWriter, r *http.Request) {
	if st.host == nil {
		http.Error(w, "kuhl: no runtime", http.StatusInternalServerError)
		return
	}
	if wantsUpgrade(r) {
		st.serveUpgrade(w, r)
		return
	}
	// This goroutine is the response's writer: the loop queues the writes,
	// and they happen here, so a client that does not read blocks only its
	// own response. finish queues the end of the handler behind them.
	q := newWriteQueue(st.host)
	var once sync.Once
	finish := func() { once.Do(func() { q.push(0, func() error { return errQueueDone }) }) }

	// After the run ended nobody answers: say so instead of waiting forever.
	if !st.host.Go(func(rt *goja.Runtime) {
		req := newIncomingMessage(st, rt, r)
		res := newServerResponse(st, rt, w, req)
		res.out = q
		q.onDrain = func(*goja.Runtime) { res.emit("drain") }
		req.res = res
		_ = res
		defer func() {
			if rec := recover(); rec != nil {
				// A throwing handler leaves the connection closed, like node.
				finish()
				panic(rec)
			}
		}()
		if st.handler == nil {
			q.push(0, func() error {
				w.WriteHeader(http.StatusNotFound)
				return nil
			})
			finish()
			return
		}
		reqVal := req.obj
		resVal := res.obj
		_, err := st.handler(goja.Undefined(), reqVal, resVal)
		if err != nil {
			panic(err)
		}
		req.startBody()
		res.setFinish(finish)
		if res.ended {
			finish()
		}
	}) {
		http.Error(w, "kuhl: the script has ended", http.StatusServiceUnavailable)
		return
	}
	q.run(r.Context().Done())
}

// wantsUpgrade is the check node makes before it emits 'upgrade': an Upgrade
// header and the upgrade token in Connection.
func wantsUpgrade(r *http.Request) bool {
	if r.Header.Get("Upgrade") == "" {
		return false
	}
	for _, part := range strings.Split(r.Header.Get("Connection"), ",") {
		if strings.EqualFold(strings.TrimSpace(part), "upgrade") {
			return true
		}
	}
	return false
}

// serveUpgrade hands the raw connection to the script: a WebSocket server sends
// its 101 itself and then speaks its own protocol on the socket. After Hijack
// Go must not touch the connection again, so the handler returns at once.
func (st *serverState) serveUpgrade(w http.ResponseWriter, r *http.Request) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "kuhl: this connection cannot be hijacked", http.StatusInternalServerError)
		return
	}
	raw, brw, err := hj.Hijack()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	head := make([]byte, brw.Reader.Buffered())
	if len(head) > 0 {
		_, _ = brw.Reader.Read(head)
	}
	st.host.Go(func(rt *goja.Runtime) {
		req := newIncomingMessage(st, rt, r)
		conn := newNetConn(rt, st.host, raw)
		// node hands an empty Buffer, never null: ws reads head.length.
		headVal := buffer.WrapBytes(rt, head)
		st.emit("upgrade", req.obj, conn.obj, headVal)
	})
}

// tlsConfigFrom reads the https.createServer options express users pass.
func tlsConfigFrom(rt *goja.Runtime, o *goja.Object) *tls.Config {
	key := propString(o, "key")
	cert := propString(o, "cert")
	if key == "" || cert == "" {
		return nil
	}
	pair, err := tls.X509KeyPair([]byte(cert), []byte(key))
	if err != nil {
		panic(rt.NewTypeError("https.createServer: " + err.Error()))
	}
	return &tls.Config{Certificates: []tls.Certificate{pair}}
}

// ---------------------------------------------------------------- messages

type incomingMessage struct {
	st     *serverState
	rt     *goja.Runtime
	req    *http.Request
	obj    *goja.Object
	res    *serverResponse
	listen map[string][]goja.Callable

	mu      sync.Mutex
	paused  bool
	flowing bool
	reading bool
	ended   bool
	pipe    *goja.Object
	wake    chan struct{}
}

func newIncomingMessage(st *serverState, rt *goja.Runtime, r *http.Request) *incomingMessage {
	m := &incomingMessage{st: st, rt: rt, req: r, listen: map[string][]goja.Callable{}, paused: true, wake: make(chan struct{}, 1)}
	obj := rt.NewObject()
	m.obj = obj

	_ = obj.Set("method", r.Method)
	_ = obj.Set("url", r.RequestURI)
	_ = obj.Set("httpVersion", fmt.Sprintf("%d.%d", r.ProtoMajor, r.ProtoMinor))
	_ = obj.Set("complete", false)
	_ = obj.Set("aborted", false)
	// Stream flags a library reads before it listens: raw-body's on-finished
	// check treats a request without `readable` as already consumed.
	_ = obj.Set("readable", true)
	_ = obj.Set("readableEnded", false)
	_ = obj.Set("destroyed", false)
	hdr := r.Header
	if len(r.TransferEncoding) > 0 {
		// Go moves the header into r.TransferEncoding; body parsers look for
		// it to decide whether a request without content-length has a body.
		hdr = r.Header.Clone()
		hdr["Transfer-Encoding"] = r.TransferEncoding
	}
	_ = obj.Set("headers", headersObject(rt, hdr))
	raw := make([]string, 0, len(hdr)*2)
	for k, vs := range hdr {
		for _, v := range vs {
			raw = append(raw, k, v)
		}
	}
	_ = obj.Set("rawHeaders", rt.ToValue(raw))
	_ = obj.Set("socket", m.socketObject())

	_ = obj.Set("on", func(call goja.FunctionCall) goja.Value {
		name := arg(call, 0).String()
		if fn, ok := goja.AssertFunction(call.Argument(1)); ok {
			m.listen[name] = append(m.listen[name], fn)
			if name == "data" {
				m.resumeFlow()
			}
		}
		return obj
	})
	_ = obj.Set("once", obj.Get("on"))
	_ = obj.Set("addListener", obj.Get("on"))
	_ = obj.Set("removeListener", func(call goja.FunctionCall) goja.Value {
		name := arg(call, 0).String()
		if fn, ok := goja.AssertFunction(call.Argument(1)); ok {
			var keep []goja.Callable
			want := m.rt.ToValue(fn)
			for _, l := range m.listen[name] {
				if !m.rt.ToValue(l).SameAs(want) {
					keep = append(keep, l)
				}
			}
			m.listen[name] = keep
		}
		return obj
	})
	_ = obj.Set("pause", func(goja.FunctionCall) goja.Value {
		m.mu.Lock()
		m.paused = true
		m.mu.Unlock()
		return obj
	})
	_ = obj.Set("resume", func(goja.FunctionCall) goja.Value {
		m.resumeFlow()
		return obj
	})
	_ = obj.Set("setEncoding", func(goja.FunctionCall) goja.Value { return obj })
	_ = obj.Set("setTimeout", func(goja.FunctionCall) goja.Value { return obj })
	_ = obj.Set("destroy", func(goja.FunctionCall) goja.Value {
		m.mu.Lock()
		m.ended = true
		m.mu.Unlock()
		_ = r.Body.Close()
		return obj
	})
	_ = obj.Set("isPaused", func(goja.FunctionCall) goja.Value {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.rt.ToValue(m.paused)
	})
	_ = obj.Set("read", func(goja.FunctionCall) goja.Value { return goja.Null() })
	_ = obj.Set("pipe", func(call goja.FunctionCall) goja.Value {
		dest := call.Argument(0)
		if o, ok := dest.(*goja.Object); ok {
			m.pipe = o
			m.resumeFlow()
		}
		return dest
	})
	_ = obj.Set("unpipe", func(goja.FunctionCall) goja.Value {
		m.pipe = nil
		return obj
	})
	return m
}

// socketObject is the small socket shape express, forwarded and finalhandler
// read: address and port, plus destroy.
func (m *incomingMessage) socketObject() *goja.Object {
	o := m.rt.NewObject()
	addr := m.req.RemoteAddr
	host, port, err := net.SplitHostPort(addr)
	if err == nil {
		_ = o.Set("remoteAddress", host)
		p := 0
		fmt.Sscanf(port, "%d", &p)
		_ = o.Set("remotePort", p)
	}
	_ = o.Set("readable", true)
	_ = o.Set("writable", true)
	_ = o.Set("destroyed", false)
	_ = o.Set("destroy", func(goja.FunctionCall) goja.Value {
		m.mu.Lock()
		m.ended = true
		m.mu.Unlock()
		_ = m.req.Body.Close()
		return goja.Undefined()
	})
	_ = o.Set("setTimeout", func(goja.FunctionCall) goja.Value { return o })
	_ = o.Set("setNoDelay", func(goja.FunctionCall) goja.Value { return o })
	_ = o.Set("setKeepAlive", func(goja.FunctionCall) goja.Value { return o })
	_ = o.Set("address", func(goja.FunctionCall) goja.Value { return o })
	return o
}

func (m *incomingMessage) resumeFlow() {
	m.mu.Lock()
	already := m.flowing
	m.paused = false
	m.flowing = true
	m.mu.Unlock()
	if !already {
		select {
		case m.wake <- struct{}{}:
		default:
		}
	}
}

// startBody runs the reader once the handler had its chance to attach listeners,
// which is how node's paused stream begins: nothing is read until someone wants
// it. The reader waits on the wake channel while paused.
func (m *incomingMessage) startBody() {
	m.mu.Lock()
	if m.reading {
		m.mu.Unlock()
		return
	}
	m.reading = true
	m.mu.Unlock()

	go func() {
		buf := make([]byte, 32<<10)
		for {
			m.mu.Lock()
			paused := m.paused
			m.mu.Unlock()
			if paused && m.pipe == nil {
				<-m.wake
				continue
			}
			n, err := m.req.Body.Read(buf)
			if n > 0 {
				chunk := append([]byte(nil), buf[:n]...)
				m.emitLoop("data", chunk)
			}
			if err != nil {
				m.mu.Lock()
				m.ended = true
				m.mu.Unlock()
				// The runtime belongs to the loop; this is the body goroutine.
				m.st.host.Go(func(*goja.Runtime) {
					m.obj.Set("complete", true)
					m.obj.Set("readableEnded", true)
					m.obj.Set("readable", false)
				})
				if m.pipe != nil {
					m.emitLoopPipeEnd()
				}
				m.emitLoop("end", nil)
				m.emitLoop("close", nil)
				return
			}
		}
	}()
}

func (m *incomingMessage) emitLoop(name string, chunk []byte) {
	if m.st.host == nil {
		return
	}
	m.st.host.Go(func(rt *goja.Runtime) {
		var v goja.Value = goja.Null()
		if chunk != nil {
			v = bufferFromBytes(rt, chunk)
		}
		m.emit(name, v)
	})
}

func (m *incomingMessage) emitLoopPipeEnd() {
	dest := m.pipe
	if dest == nil || m.st.host == nil {
		return
	}
	m.st.host.Go(func(rt *goja.Runtime) {
		if end, ok := goja.AssertFunction(dest.Get("end")); ok {
			_, _ = end(dest)
		}
	})
}

func (m *incomingMessage) emit(name string, args ...goja.Value) {
	listeners := m.listen[name]
	if name != "data" {
		m.listen[name] = nil
	}
	for _, fn := range listeners {
		if _, err := fn(m.obj, args...); err != nil {
			panic(err)
		}
	}
	// pipe is a data listener written in Go: bytes go straight to dest.write.
	if name == "data" && m.pipe != nil && len(args) > 0 {
		if write, ok := goja.AssertFunction(m.pipe.Get("write")); ok {
			_, _ = write(m.pipe, args[0])
		}
	}
}

// ---------------------------------------------------------------- response

type serverResponse struct {
	st     *serverState
	rt     *goja.Runtime
	w      http.ResponseWriter
	req    *incomingMessage
	obj    *goja.Object
	listen map[string][]goja.Callable

	status      int
	statusMsg   string
	header      http.Header
	headersSent bool
	ended       bool
	finish      func()
	out         *writeQueue
	drainOnce   []goja.Callable
}

func newServerResponse(st *serverState, rt *goja.Runtime, w http.ResponseWriter, req *incomingMessage) *serverResponse {
	r := &serverResponse{st: st, rt: rt, w: w, req: req, header: http.Header{}, listen: map[string][]goja.Callable{}, status: 200}
	obj := rt.NewObject()
	r.obj = obj
	_ = obj.Set("statusCode", 200)
	_ = obj.Set("statusMessage", "")
	_ = obj.Set("headersSent", false)

	_ = obj.Set("writeHead", func(call goja.FunctionCall) goja.Value {
		r.status = int(call.Argument(0).ToInteger())
		_ = obj.Set("statusCode", r.status)
		if len(call.Arguments) > 1 {
			if s, ok := call.Argument(1).Export().(string); ok {
				r.statusMsg = s
				_ = obj.Set("statusMessage", s)
			} else if h := argObject(rt, call.Argument(1)); h != nil {
				r.applyHeaders(h)
			}
		}
		if len(call.Arguments) > 2 {
			if h := argObject(rt, call.Argument(2)); h != nil {
				r.applyHeaders(h)
			}
		}
		return obj
	})
	_ = obj.Set("setHeader", func(call goja.FunctionCall) goja.Value {
		name, value := arg(call, 0).String(), arg(call, 1)
		if arr, ok := value.Export().([]any); ok {
			vs := make([]string, 0, len(arr))
			for _, v := range arr {
				vs = append(vs, fmt.Sprint(v))
			}
			r.header[http.CanonicalHeaderKey(name)] = vs
		} else {
			r.header.Set(name, value.String())
		}
		return obj
	})
	_ = obj.Set("getHeader", func(call goja.FunctionCall) goja.Value {
		vs := r.header.Values(arg(call, 0).String())
		if len(vs) == 0 {
			return goja.Undefined()
		}
		if len(vs) == 1 {
			return rt.ToValue(vs[0])
		}
		return rt.ToValue(vs)
	})
	_ = obj.Set("getHeaders", func(goja.FunctionCall) goja.Value {
		// node returns what was set: an array header stays an array.
		o := rt.NewObject()
		for k, vs := range r.header {
			if len(vs) == 1 && k != "Set-Cookie" {
				_ = o.Set(strings.ToLower(k), vs[0])
			} else {
				_ = o.Set(strings.ToLower(k), vs)
			}
		}
		return o
	})
	_ = obj.Set("getHeaderNames", func(goja.FunctionCall) goja.Value {
		names := make([]string, 0, len(r.header))
		for k := range r.header {
			names = append(names, strings.ToLower(k))
		}
		return rt.ToValue(names)
	})
	_ = obj.Set("hasHeader", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(len(r.header.Values(arg(call, 0).String())) > 0)
	})
	_ = obj.Set("removeHeader", func(call goja.FunctionCall) goja.Value {
		r.header.Del(arg(call, 0).String())
		return goja.Undefined()
	})
	_ = obj.Set("appendHeader", func(call goja.FunctionCall) goja.Value {
		r.header.Add(arg(call, 0).String(), arg(call, 1).String())
		return obj
	})
	_ = obj.Set("flushHeaders", func(goja.FunctionCall) goja.Value {
		r.writeHeadIfNeeded()
		r.out.push(0, func() error {
			if f, ok := r.w.(http.Flusher); ok {
				f.Flush()
			}
			return nil
		})
		return goja.Undefined()
	})
	_ = obj.Set("write", func(call goja.FunctionCall) goja.Value {
		b := argBytes(rt, call.Argument(0))
		r.writeHeadIfNeeded()
		ok := true
		if len(b) > 0 {
			ok = r.writeBody(b)
		}
		if cb, ok := goja.AssertFunction(call.Argument(len(call.Arguments) - 1)); ok {
			_, _ = cb(goja.Undefined())
		}
		return rt.ToValue(ok)
	})
	_ = obj.Set("end", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) > 0 {
			if b := argBytes(rt, call.Argument(0)); len(b) > 0 {
				r.writeHeadIfNeeded()
				r.writeBody(b)
			}
		}
		r.writeHeadIfNeeded()
		r.finishResponse()
		if cb, ok := goja.AssertFunction(call.Argument(len(call.Arguments) - 1)); ok {
			_, _ = cb(goja.Undefined())
		}
		return obj
	})
	on := func(call goja.FunctionCall) goja.Value {
		name := arg(call, 0).String()
		if fn, ok := goja.AssertFunction(call.Argument(1)); ok {
			r.listen[name] = append(r.listen[name], fn)
		}
		return obj
	}
	_ = obj.Set("on", on)
	_ = obj.Set("once", func(call goja.FunctionCall) goja.Value {
		// drain comes again with every full queue; a once listener must not.
		if fn, ok := goja.AssertFunction(call.Argument(1)); ok && arg(call, 0).String() == "drain" {
			r.drainOnce = append(r.drainOnce, fn)
			return obj
		}
		return on(call)
	})
	_ = obj.Set("setTimeout", func(goja.FunctionCall) goja.Value { return obj })
	_ = obj.Set("socket", req.obj.Get("socket"))
	_ = obj.Set("req", req.obj)
	return r
}

// applyHeaders copies a JS headers object or array into the Go header set.
func (r *serverResponse) applyHeaders(o *goja.Object) {
	if arr, ok := o.Export().([]any); ok {
		for i := 0; i+1 < len(arr); i += 2 {
			r.header.Add(fmt.Sprint(arr[i]), fmt.Sprint(arr[i+1]))
		}
		return
	}
	for _, k := range o.Keys() {
		v := o.Get(k)
		if vs, ok := v.Export().([]any); ok {
			for _, one := range vs {
				r.header.Add(k, fmt.Sprint(one))
			}
			continue
		}
		r.header.Set(k, v.String())
	}
}

func (r *serverResponse) writeHeadIfNeeded() {
	if r.headersSent {
		return
	}
	r.headersSent = true
	_ = r.obj.Set("headersSent", true)
	header := r.header.Clone()
	// The status may be assigned as a property (res.statusCode = 201), so it is
	// read from the object at the moment the head is written, not from the field.
	code := r.status
	if v := r.obj.Get("statusCode"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		code = int(v.ToInteger())
	}
	if code < 100 || code > 999 {
		code = 200
	}
	r.out.push(0, func() error {
		for k, vs := range header {
			for _, v := range vs {
				r.w.Header().Add(k, v)
			}
		}
		r.w.WriteHeader(code)
		return nil
	})
}

// writeBody queues b behind what is already queued; false means the queue is
// above the high-water mark and 'drain' follows.
func (r *serverResponse) writeBody(b []byte) bool {
	b = append([]byte(nil), b...)
	return r.out.push(len(b), func() error {
		_, err := r.w.Write(b)
		return err
	})
}

// emit runs the listeners of an event that may come again (drain).
func (r *serverResponse) emit(name string) {
	listeners := r.listen[name]
	if name == "drain" {
		listeners = append(listeners[:len(listeners):len(listeners)], r.drainOnce...)
		r.drainOnce = nil
	}
	for _, fn := range listeners {
		if _, err := fn(r.obj); err != nil {
			panic(err)
		}
	}
}

func (r *serverResponse) finishResponse() {
	if r.ended {
		return
	}
	r.ended = true
	for _, fn := range r.listen["finish"] {
		if _, err := fn(r.obj); err != nil {
			panic(err)
		}
	}
	r.listen["finish"] = nil
	if r.finish != nil {
		r.finish()
	}
}

func (r *serverResponse) setFinish(fn func()) {
	r.finish = fn
	if r.ended {
		fn()
	}
}

// headersObject renders headers the way node does: lower-case names, joined
// values, and set-cookie as an array.
func headersObject(rt *goja.Runtime, h http.Header) *goja.Object {
	o := rt.NewObject()
	for k, vs := range h {
		lower := strings.ToLower(k)
		if lower == "set-cookie" {
			_ = o.Set(lower, rt.ToValue(vs))
			continue
		}
		_ = o.Set(lower, rt.ToValue(strings.Join(vs, ", ")))
	}
	return o
}

// bufferFromBytes is a real Buffer, not an array of numbers (see the data rule
// for streams in references/stream-modul.md).
func bufferFromBytes(rt *goja.Runtime, b []byte) goja.Value {
	return buffer.WrapBytes(rt, b)
}

var _ = io.EOF
