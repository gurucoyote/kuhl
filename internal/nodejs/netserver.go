package nodejs

// The raw TCP layer behind net.createServer and tls.createServer.
//
// Go owns the socket (net.Listen, net.Conn); JS owns the events. The bridge is
// globalThis.__kuhlNet, a small object the embedded net.js and tls.js wrap in
// their classes:
//
//	listen(port, host, tlsOptions|null, onConnection, onListening) -> handle
//	handle.close(); handle.address() -> {port, family, address}
//	connection.bind(socket); connection.write(bytes); connection.end();
//	connection.destroy(); connection.pause(); connection.resume()
//
// The accepted connection calls socket.emit("data"|"end"|"close"|"error") on
// the loop, so a script uses the same events as under node. Reading runs in its
// own goroutine and stops while the JS side is paused.

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
	"github.com/dop251/goja_nodejs/eventloop"
)

func installNet(rt *goja.Runtime) {
	_ = rt.Set("__kuhlNet", map[string]any{
		"listen": func(call goja.FunctionCall) goja.Value {
			return netListen(rt, call)
		},
		"connect": func(call goja.FunctionCall) goja.Value {
			return netConnect(rt, call)
		},
	})
}

// netConnect dials out. The callback runs on the loop with (null, connection)
// or (error, null); the connection object is the same one a listening socket
// gets, so write/end/destroy and the events behave identically.
func netConnect(rt *goja.Runtime, call goja.FunctionCall) goja.Value {
	port := int(call.Argument(0).ToInteger())
	host := "127.0.0.1"
	if s, ok := call.Argument(1).Export().(string); ok && s != "" {
		host = s
	}
	var conf *tls.Config
	if o := argObject(rt, call.Argument(2)); o != nil && !goja.IsNull(call.Argument(2)) {
		ra := true
		if v := o.Get("rejectUnauthorized"); v != nil && !goja.IsUndefined(v) {
			ra = v.ToBoolean()
		}
		servername := host
		if v := o.Get("servername"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			servername = v.String()
		}
		conf = &tls.Config{InsecureSkipVerify: !ra, ServerName: servername}
	}
	cb, _ := goja.AssertFunction(call.Argument(3))
	host0 := hostOf(rt)
	addr := net.JoinHostPort(host, itoa(port))

	go func() {
		var c net.Conn
		var err error
		if conf != nil {
			c, err = tls.Dial("tcp", addr, conf)
		} else {
			c, err = net.Dial("tcp", addr)
		}
		if err != nil {
			if host0 == nil || cb == nil {
				return
			}
			host0.Go(func(rt *goja.Runtime) {
				if _, e := cb(goja.Undefined(), rt.NewGoError(err), goja.Null()); e != nil {
					panic(e)
				}
			})
			return
		}
		if host0 == nil {
			return
		}
		// The socket object is built on the loop: creating goja objects (and
		// setting their fields) from this goroutine corrupts the runtime - it
		// showed up as a fatal "slice bounds out of range" in goja's try stack.
		host0.Go(func(rt *goja.Runtime) {
			conn := newNetConn(rt, host0, c)
			_ = conn.obj.Set("connecting", false)
			if cb != nil {
				if _, e := cb(goja.Undefined(), goja.Null(), conn.obj); e != nil {
					panic(e)
				}
			}
		})
	}()
	return goja.Undefined()
}

type netListener struct {
	rt     *goja.Runtime
	host   *liveHost
	ln     net.Listener
	conf   *tls.Config
	onConn goja.Callable
	obj    *goja.Object
	keep   *eventloop.Interval
	mu     sync.Mutex
	closed bool
}

func netListen(rt *goja.Runtime, call goja.FunctionCall) goja.Value {
	port := int(call.Argument(0).ToInteger())
	host := ""
	if s, ok := call.Argument(1).Export().(string); ok {
		host = s
	}
	var conf *tls.Config
	if o := argObject(rt, call.Argument(2)); o != nil && !goja.IsNull(call.Argument(2)) {
		conf = tlsConfigFrom(rt, o)
		if conf == nil {
			panic(rt.NewTypeError("tls.createServer needs key and cert"))
		}
	}
	onConn, _ := goja.AssertFunction(call.Argument(3))
	onListening, _ := goja.AssertFunction(call.Argument(4))

	addr := net.JoinHostPort(host, itoa(port))
	if host == "" {
		addr = ":" + itoa(port)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		panic(rt.NewTypeError(err.Error()))
	}

	l := &netListener{rt: rt, host: hostOf(rt), ln: ln, conf: conf, onConn: onConn}
	obj := rt.NewObject()
	l.obj = obj
	shutdown := func() {
		l.mu.Lock()
		if l.closed {
			l.mu.Unlock()
			return
		}
		l.closed = true
		keep := l.keep
		l.mu.Unlock()
		if keep != nil && l.host != nil {
			l.host.loop.ClearInterval(keep)
		}
		_ = ln.Close()
	}
	// A listener the script left open must not outlive its run.
	l.host.OnClose(shutdown)
	_ = obj.Set("close", func(goja.FunctionCall) goja.Value {
		shutdown()
		return goja.Undefined()
	})
	_ = obj.Set("address", func(goja.FunctionCall) goja.Value {
		a, ok := ln.Addr().(*net.TCPAddr)
		if !ok {
			return goja.Null()
		}
		o := rt.NewObject()
		_ = o.Set("address", a.IP.String())
		_ = o.Set("family", map[bool]string{true: "IPv6", false: "IPv4"}[a.IP.To4() == nil])
		_ = o.Set("port", a.Port)
		return o
	})
	_ = obj.Set("ref", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
	_ = obj.Set("unref", func(goja.FunctionCall) goja.Value { return goja.Undefined() })

	if l.host != nil {
		l.keep = l.host.loop.SetInterval(func(*goja.Runtime) {}, 200*time.Millisecond)
	}

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			if conf != nil {
				c = tls.Server(c, conf)
			}
			if l.host != nil {
				// newNetConn builds goja objects and must stay on the loop.
				l.host.Go(func(rt *goja.Runtime) {
					conn := newNetConn(rt, l.host, c)
					if l.onConn != nil {
						if _, err := l.onConn(goja.Undefined(), conn.obj); err != nil {
							panic(err)
						}
					}
				})
			} else if l.onConn != nil {
				conn := newNetConn(rt, l.host, c)
				_, _ = l.onConn(goja.Undefined(), conn.obj)
			}
		}
	}()

	ready := func(rt *goja.Runtime) {
		if onListening != nil {
			if _, err := onListening(goja.Undefined(), obj); err != nil {
				panic(err)
			}
		}
	}
	if l.host != nil {
		l.host.Go(ready)
	} else {
		ready(rt)
	}
	return obj
}

type netConn struct {
	rt      *goja.Runtime
	host    *liveHost
	conn    net.Conn
	obj     *goja.Object
	sock    goja.Value
	pipeTo  goja.Value
	listen  map[string][]goja.Callable
	mu      sync.Mutex
	paused  bool
	closed  bool
	start   bool
	pending []byte
	wake    chan struct{}
	// bytesRead and bytesWritten are running totals, touched on the loop only.
	bytesRead    int64
	bytesWritten int64
	out          *writeQueue
}

// newNetConn wraps a socket that Go accepted (or hijacked) in the object a
// script sees. Nothing is read until someone asks for data: a data listener or
// resume() starts the reader, which is how node's paused stream behaves.
func newNetConn(rt *goja.Runtime, host *liveHost, c net.Conn) *netConn {
	n := &netConn{rt: rt, host: host, conn: c, listen: map[string][]goja.Callable{}, wake: make(chan struct{}, 1), out: newWriteQueue(host)}
	n.out.onDrain = func(rt *goja.Runtime) { n.fire(rt, "drain") }
	n.out.onError = func(rt *goja.Runtime, err error) { n.fire(rt, "error", rt.NewGoError(err)) }
	obj := rt.NewObject()
	n.obj = obj
	_ = obj.Set("readable", true)
	_ = obj.Set("writable", true)
	_ = obj.Set("destroyed", false)
	_ = obj.Set("connecting", false)
	// Two state objects that libraries read on close (ws asks
	// socket._readableState.endEmitted). They are thin, but a missing one is a
	// TypeError inside the library's own close handler.
	rstate := rt.NewObject()
	_ = rstate.Set("endEmitted", false)
	_ = rstate.Set("readable", true)
	_ = rstate.Set("destroyed", false)
	_ = obj.Set("_readableState", rstate)
	wstate := rt.NewObject()
	_ = wstate.Set("finished", false)
	_ = wstate.Set("destroyed", false)
	_ = obj.Set("_writableState", wstate)
	if a, ok := c.RemoteAddr().(*net.TCPAddr); ok {
		_ = obj.Set("remoteAddress", a.IP.String())
		_ = obj.Set("remotePort", a.Port)
		_ = obj.Set("remoteFamily", map[bool]string{true: "IPv6", false: "IPv4"}[a.IP.To4() == nil])
	}
	if a, ok := c.LocalAddr().(*net.TCPAddr); ok {
		_ = obj.Set("localAddress", a.IP.String())
		_ = obj.Set("localPort", a.Port)
	}
	_ = obj.Set("bytesRead", 0)
	_ = obj.Set("bytesWritten", 0)

	_ = obj.Set("bind", func(call goja.FunctionCall) goja.Value {
		n.sock = call.Argument(0)
		n.startRead()
		return goja.Undefined()
	})
	_ = obj.Set("on", func(call goja.FunctionCall) goja.Value {
		name := arg(call, 0).String()
		if fn, ok := goja.AssertFunction(call.Argument(1)); ok {
			n.listen[name] = append(n.listen[name], fn)
			if name == "data" {
				n.startRead()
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
			want := rt.ToValue(fn)
			for _, l := range n.listen[name] {
				if !rt.ToValue(l).SameAs(want) {
					keep = append(keep, l)
				}
			}
			n.listen[name] = keep
		}
		return obj
	})
	_ = obj.Set("emit", func(call goja.FunctionCall) goja.Value {
		n.emit(arg(call, 0).String(), call.Arguments[1:]...)
		return rt.ToValue(true)
	})
	_ = obj.Set("write", func(call goja.FunctionCall) goja.Value {
		b := argBytes(rt, call.Argument(0))
		if len(b) == 0 {
			return rt.ToValue(true)
		}
		n.bytesWritten += int64(len(b))
		_ = obj.Set("bytesWritten", n.bytesWritten)
		return rt.ToValue(n.write(b))
	})
	_ = obj.Set("end", func(call goja.FunctionCall) goja.Value {
		if b := argBytes(rt, call.Argument(0)); len(b) > 0 {
			n.write(b)
		}
		n.closeWrite()
		return goja.Undefined()
	})
	_ = obj.Set("destroy", func(goja.FunctionCall) goja.Value {
		n.mu.Lock()
		n.closed = true
		n.mu.Unlock()
		n.out.stop()
		_ = c.Close()
		return goja.Undefined()
	})
	_ = obj.Set("pause", func(goja.FunctionCall) goja.Value {
		n.mu.Lock()
		n.paused = true
		n.mu.Unlock()
		return goja.Undefined()
	})
	_ = obj.Set("resume", func(goja.FunctionCall) goja.Value {
		n.mu.Lock()
		n.paused = false
		n.mu.Unlock()
		select {
		case n.wake <- struct{}{}:
		default:
		}
		n.startRead()
		return goja.Undefined()
	})
	_ = obj.Set("setTimeout", func(goja.FunctionCall) goja.Value { return obj })
	_ = obj.Set("setNoDelay", func(goja.FunctionCall) goja.Value { return obj })
	_ = obj.Set("setKeepAlive", func(goja.FunctionCall) goja.Value { return obj })
	_ = obj.Set("setEncoding", func(goja.FunctionCall) goja.Value { return obj })
	_ = obj.Set("address", func(goja.FunctionCall) goja.Value {
		a, ok := c.LocalAddr().(*net.TCPAddr)
		if !ok {
			return goja.Null()
		}
		o := rt.NewObject()
		_ = o.Set("address", a.IP.String())
		_ = o.Set("family", map[bool]string{true: "IPv6", false: "IPv4"}[a.IP.To4() == nil])
		_ = o.Set("port", a.Port)
		return o
	})
	_ = obj.Set("ref", func(goja.FunctionCall) goja.Value { return obj })
	_ = obj.Set("unref", func(goja.FunctionCall) goja.Value { return obj })
	// cork/uncork are the write-batching pair ws calls around a frame; without
	// them a frame never leaves. Go's Write already flushes per call, so they
	// are a no-op pair.
	_ = obj.Set("cork", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
	_ = obj.Set("uncork", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
	_ = obj.Set("destroySoon", func(call goja.FunctionCall) goja.Value {
		n.closeWrite()
		return goja.Undefined()
	})
	_ = obj.Set("unshift", func(call goja.FunctionCall) goja.Value {
		// A library that got bytes together with the handshake puts them back
		// before the stream continues (ws does this for pipelined frames).
		n.mu.Lock()
		n.pending = append(append([]byte(nil), argBytes(rt, call.Argument(0))...), n.pending...)
		n.mu.Unlock()
		return goja.Undefined()
	})
	_ = obj.Set("pipe", func(call goja.FunctionCall) goja.Value {
		n.pipeTo = call.Argument(0)
		n.startRead()
		return n.pipeTo
	})
	_ = obj.Set("unpipe", func(goja.FunctionCall) goja.Value {
		n.pipeTo = nil
		return obj
	})
	return n
}

// write queues b for the writer goroutine; false means above the high-water
// mark, and 'drain' follows.
func (n *netConn) write(b []byte) bool {
	n.startWriter()
	b = append([]byte(nil), b...)
	return n.out.push(len(b), func() error {
		_, err := n.conn.Write(b)
		return err
	})
}

// closeWrite ends the write side after everything queued has gone out.
func (n *netConn) closeWrite() {
	n.startWriter()
	n.out.push(0, func() error {
		if cw, ok := n.conn.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		} else {
			_ = n.conn.Close()
		}
		return errQueueDone
	})
}

func (n *netConn) startWriter() {
	if !n.out.started {
		n.out.started = true
		go n.out.run(nil)
	}
}

func (n *netConn) startRead() {
	n.mu.Lock()
	if n.start {
		n.mu.Unlock()
		return
	}
	n.start = true
	n.mu.Unlock()
	select {
	case n.wake <- struct{}{}:
	default:
	}
	go n.readLoop()
}

// emitData and emitErr take the raw pieces, not goja values: the read loop runs
// in its own goroutine, and a Buffer or error object made there would be built
// outside the runtime.
func (n *netConn) emitData(chunk []byte) {
	if n.host == nil {
		return
	}
	n.host.Go(func(rt *goja.Runtime) {
		// Counted before the listeners run: net.js copies bytesRead in emit.
		n.bytesRead += int64(len(chunk))
		_ = n.obj.Set("bytesRead", n.bytesRead)
		n.fire(rt, "data", buffer.WrapBytes(rt, chunk))
	})
}

func (n *netConn) emitErr(err error) {
	if n.host == nil {
		return
	}
	n.host.Go(func(rt *goja.Runtime) {
		n.fire(rt, "error", rt.NewGoError(err))
	})
}

// emit queues the event for the loop. Every event takes exactly one hop, so
// data, end and close keep the order in which the reader saw them.
func (n *netConn) emit(name string, args ...goja.Value) {
	if n.host == nil {
		return
	}
	n.host.Go(func(rt *goja.Runtime) { n.fire(rt, name, args...) })
}

// fire runs the listeners now; it must be called on the loop.
func (n *netConn) fire(rt *goja.Runtime, name string, args ...goja.Value) {
	if n.sock == nil {
		listeners := n.listen[name]
		if name != "data" {
			n.listen[name] = nil
		}
		for _, fn := range listeners {
			// EventEmitter calls its listener with the emitter as this; ws
			// reads this[kWebSocket] inside its data listener.
			if _, err := fn(n.obj, args...); err != nil {
				panic(err)
			}
		}
		return
	}
	if emit, ok := goja.AssertFunction(n.sock.ToObject(rt).Get("emit")); ok {
		if _, err := emit(n.sock, append([]goja.Value{rt.ToValue(name)}, args...)...); err != nil {
			panic(err)
		}
	}
}

func (n *netConn) readLoop() {
	buf := make([]byte, 32<<10)
	for {
		n.mu.Lock()
		paused, closed := n.paused, n.closed
		n.mu.Unlock()
		if closed {
			return
		}
		if paused {
			<-n.wake
			continue
		}
		n.mu.Lock()
		var first []byte
		if len(n.pending) > 0 {
			first = n.pending
			n.pending = nil
		}
		n.mu.Unlock()
		if len(first) > 0 {
			if n.pipeTo != nil {
				n.pipeBytes(first)
			} else {
				n.emitData(first)
			}
			continue
		}
		k, err := n.conn.Read(buf)
		if k > 0 {
			chunk := append([]byte(nil), buf[:k]...)
			if n.pipeTo != nil {
				n.pipeBytes(chunk)
			} else {
				n.emitData(chunk)
			}
		}
		if err != nil {
			if err != io.EOF {
				n.emitErr(err)
			}
			n.emit("end")
			n.emit("close")
			return
		}
	}
}

func (n *netConn) pipeBytes(chunk []byte) {
	dest := n.pipeTo
	if dest == nil || n.host == nil {
		return
	}
	n.host.Go(func(rt *goja.Runtime) {
		o := dest.ToObject(rt)
		if write, ok := goja.AssertFunction(o.Get("write")); ok {
			_, _ = write(dest, buffer.WrapBytes(rt, chunk))
		}
	})
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	neg := v < 0
	if neg {
		v = -v
	}
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// writeQueue moves socket and response writes off the loop: a peer that does
// not read would otherwise block the Write, and with it every other
// connection, timer and script. push runs on the loop; run executes the ops in
// order on one goroutine and reports back through the host.
type writeQueue struct {
	host    *liveHost
	mu      sync.Mutex
	ops     []queuedOp
	stopped bool
	signal  chan struct{}
	// Loop only: bytes not yet written, whether push answered false since the
	// queue was last empty, whether an error was reported, and the callbacks.
	queued    int
	needDrain bool
	errored   bool
	started   bool
	onDrain   func(*goja.Runtime)
	onError   func(*goja.Runtime, error)
}

type queuedOp struct {
	n  int
	fn func() error
}

// errQueueDone is what the last op returns: run ends after it.
var errQueueDone = errors.New("write queue done")

// writeHighWater is node's default highWaterMark for sockets.
const writeHighWater = 16 << 10

func newWriteQueue(host *liveHost) *writeQueue {
	return &writeQueue{host: host, signal: make(chan struct{}, 1)}
}

// push queues fn, which writes n bytes. It answers false at or above the
// high-water mark; onDrain follows once everything is written.
func (q *writeQueue) push(n int, fn func() error) bool {
	q.mu.Lock()
	if q.stopped {
		q.mu.Unlock()
		return false
	}
	q.ops = append(q.ops, queuedOp{n: n, fn: fn})
	q.mu.Unlock()
	q.queued += n
	select {
	case q.signal <- struct{}{}:
	default:
	}
	if q.queued >= writeHighWater {
		q.needDrain = true
		return false
	}
	return true
}

// stop drops what is queued and ends run; an op in progress finishes.
func (q *writeQueue) stop() {
	q.mu.Lock()
	q.stopped = true
	q.ops = nil
	q.mu.Unlock()
	select {
	case q.signal <- struct{}{}:
	default:
	}
}

// run executes the ops until one returns errQueueDone, stop is called or
// cancel closes. After a failed op the rest are dropped.
func (q *writeQueue) run(cancel <-chan struct{}) {
	defer q.stop()
	var failed error
	for {
		q.mu.Lock()
		if q.stopped {
			q.mu.Unlock()
			return
		}
		if len(q.ops) == 0 {
			q.mu.Unlock()
			select {
			case <-q.signal:
			case <-cancel:
				return
			}
			continue
		}
		op := q.ops[0]
		q.ops = q.ops[1:]
		q.mu.Unlock()
		var err error
		if failed == nil {
			err = op.fn()
		}
		if err == errQueueDone {
			return
		}
		if err != nil {
			failed = err
		}
		if q.host == nil {
			continue
		}
		q.host.Go(func(rt *goja.Runtime) {
			q.queued -= op.n
			if err != nil && !q.errored {
				q.errored = true
				if q.onError != nil {
					q.onError(rt, err)
				}
			}
			if q.queued == 0 && q.needDrain {
				q.needDrain = false
				if q.onDrain != nil {
					q.onDrain(rt)
				}
			}
		})
	}
}
