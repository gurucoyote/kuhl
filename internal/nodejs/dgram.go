package nodejs

// dgram on Go's UDP sockets. The module stays JavaScript (dgram.js keeps node's
// shape); the socket lives here.
//
// Bridge: globalThis.__kuhlDgram.create(onMessage, onListening, onError)
//   handle.bind(port, host, cb); handle.send(bytes, port, host, cb);
//   handle.close(); handle.address(); handle.setBroadcast(bool)
//
// A bound socket keeps the event loop alive, like a listening TCP server, and
// the read loop stops when the socket closes.

import (
	"errors"
	"net"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
	"github.com/dop251/goja_nodejs/eventloop"
)

func installDgram(rt *goja.Runtime) {
	_ = rt.Set("__kuhlDgram", map[string]any{
		"create": func(call goja.FunctionCall) goja.Value {
			return dgramCreate(rt, call)
		},
	})
}

type dgramSocket struct {
	rt          *goja.Runtime
	host        *liveHost
	conn        *net.UDPConn
	obj         *goja.Object
	onMessage   goja.Callable
	onListening goja.Callable
	onError     goja.Callable
	onClose     goja.Callable
	keep        *eventloop.Interval
	mu          sync.Mutex
	closed      bool
}

// shutdown closes the socket without touching JavaScript, so the host's close
// can call it after the run. It reports whether the socket was still open.
func (s *dgramSocket) shutdown() bool {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return false
	}
	s.closed = true
	conn, keep := s.conn, s.keep
	s.keep = nil
	s.mu.Unlock()
	if keep != nil && s.host != nil {
		s.host.loop.ClearInterval(keep)
	}
	if conn != nil {
		_ = conn.Close()
	}
	return true
}

func dgramCreate(rt *goja.Runtime, call goja.FunctionCall) goja.Value {
	s := &dgramSocket{rt: rt, host: hostOf(rt)}
	s.onMessage, _ = goja.AssertFunction(call.Argument(0))
	s.onListening, _ = goja.AssertFunction(call.Argument(1))
	s.onError, _ = goja.AssertFunction(call.Argument(2))
	s.onClose, _ = goja.AssertFunction(call.Argument(3))

	obj := rt.NewObject()
	s.obj = obj
	// A socket the script left open must not outlive its run.
	s.host.OnClose(func() { s.shutdown() })

	_ = obj.Set("bind", func(call goja.FunctionCall) goja.Value {
		port := int(call.Argument(0).ToInteger())
		host := ""
		if v, ok := call.Argument(1).Export().(string); ok {
			host = v
		}
		addr, err := net.ResolveUDPAddr("udp", net.JoinHostPort(host, itoa(port)))
		if err != nil {
			s.emitError(err)
			return obj
		}
		conn, err := net.ListenUDP("udp", addr)
		if err != nil {
			s.emitError(err)
			return obj
		}
		s.mu.Lock()
		s.conn = conn
		s.closed = false
		s.mu.Unlock()
		if s.host != nil {
			s.keep = s.host.loop.SetInterval(func(*goja.Runtime) {}, 100*time.Millisecond)
		}
		go s.readLoop()
		// The callback must be taken here, not inside host.Go: a goja.Value from
		// a FunctionCall is only valid while the call is running. Holding the
		// call instead made the callback silently vanish as soon as the script
		// did anything else before binding.
		var cb goja.Callable
		if fn, ok := goja.AssertFunction(call.Argument(2)); ok {
			cb = fn
		}
		if s.host != nil {
			s.host.Go(func(rt *goja.Runtime) {
				s.call(s.onListening)
				if cb != nil {
					_, _ = cb(goja.Undefined())
				}
			})
		}
		return obj
	})

	_ = obj.Set("send", func(call goja.FunctionCall) goja.Value {
		b := argBytes(rt, call.Argument(0))
		port := int(call.Argument(1).ToInteger())
		host := ""
		if v, ok := call.Argument(2).Export().(string); ok {
			host = v
		}
		var cb goja.Callable
		for i := 2; i < len(call.Arguments); i++ {
			if fn, ok := goja.AssertFunction(call.Argument(i)); ok {
				cb = fn
			}
		}
		s.mu.Lock()
		conn := s.conn
		s.mu.Unlock()
		// node binds an unbound socket implicitly; a port of 0 shows that.
		if conn == nil {
			addr, _ := net.ResolveUDPAddr("udp", "0.0.0.0:0")
			c, err := net.ListenUDP("udp", addr)
			if err != nil {
				s.emitError(err)
				return obj
			}
			s.mu.Lock()
			s.conn = c
			conn = c
			s.mu.Unlock()
			// An implicitly bound socket is a handle too: the answer to this
			// datagram must not be lost because the loop drained first.
			if s.host != nil && s.keep == nil {
				s.keep = s.host.loop.SetInterval(func(*goja.Runtime) {}, 100*time.Millisecond)
			}
			// The read loop belongs to the socket, not to bind(): a socket that
			// only sends must still see the answer.
			go s.readLoop()
		}
		to, err := net.ResolveUDPAddr("udp", net.JoinHostPort(host, itoa(port)))
		if err != nil {
			s.emitError(err)
			return obj
		}
		sent, err := conn.WriteToUDP(b, to)
		if cb != nil {
			fn := cb
			if s.host != nil {
				s.host.Go(func(rt *goja.Runtime) {
					var e goja.Value = goja.Null()
					if err != nil {
						e = rt.NewGoError(err)
					}
					_, _ = fn(goja.Undefined(), e, rt.ToValue(sent))
				})
			}
		} else if err != nil {
			s.emitError(err)
		}
		return obj
	})

	_ = obj.Set("close", func(goja.FunctionCall) goja.Value {
		if s.shutdown() {
			s.emit("close")
		}
		return obj
	})

	_ = obj.Set("address", func(goja.FunctionCall) goja.Value {
		s.mu.Lock()
		conn := s.conn
		s.mu.Unlock()
		if conn == nil {
			return goja.Null()
		}
		a, ok := conn.LocalAddr().(*net.UDPAddr)
		if !ok {
			return goja.Null()
		}
		o := rt.NewObject()
		_ = o.Set("address", a.IP.String())
		_ = o.Set("family", map[bool]string{true: "IPv6", false: "IPv4"}[a.IP.To4() == nil])
		_ = o.Set("port", a.Port)
		return o
	})
	_ = obj.Set("setBroadcast", func(call goja.FunctionCall) goja.Value {
		s.mu.Lock()
		conn := s.conn
		s.mu.Unlock()
		if conn != nil {
			_ = conn.SetWriteBuffer(1 << 20)
		}
		return obj
	})
	_ = obj.Set("setTTL", func(goja.FunctionCall) goja.Value { return obj })
	_ = obj.Set("setMulticastTTL", func(goja.FunctionCall) goja.Value { return obj })
	_ = obj.Set("ref", func(goja.FunctionCall) goja.Value { return obj })
	_ = obj.Set("unref", func(goja.FunctionCall) goja.Value { return obj })
	return obj
}

func (s *dgramSocket) call(fn goja.Callable) {
	if fn != nil {
		_, _ = fn(goja.Undefined())
	}
}

func (s *dgramSocket) emit(name string, args ...goja.Value) {
	if s.host == nil || s.onClose == nil {
		return
	}
	fn := s.onClose
	s.onClose = nil
	s.host.Go(func(rt *goja.Runtime) {
		if _, err := fn(goja.Undefined(), args...); err != nil {
			panic(err)
		}
	})
}

func (s *dgramSocket) emitError(err error) {
	if s.onError == nil || s.host == nil {
		return
	}
	s.host.Go(func(rt *goja.Runtime) {
		if _, e := s.onError(goja.Undefined(), rt.NewGoError(err)); e != nil {
			panic(e)
		}
	})
}

func (s *dgramSocket) readLoop() {
	buf := make([]byte, 64<<10)
	for {
		s.mu.Lock()
		conn := s.conn
		closed := s.closed
		s.mu.Unlock()
		if conn == nil || closed {
			return
		}
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				s.emitError(err)
			}
			return
		}
		chunk := append([]byte(nil), buf[:n]...)
		rinfo := map[string]any{
			"address": from.IP.String(),
			"family":  map[bool]string{true: "IPv6", false: "IPv4"}[from.IP.To4() == nil],
			"port":    from.Port,
			"size":    n,
		}
		if s.onMessage == nil || s.host == nil {
			continue
		}
		s.host.Go(func(rt *goja.Runtime) {
			if _, e := s.onMessage(goja.Undefined(), buffer.WrapBytes(rt, chunk), rt.ToValue(rinfo)); e != nil {
				panic(e)
			}
		})
	}
}
