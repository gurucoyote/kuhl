package nodejs

// http2 on golang.org/x/net/http2.
//
// Server: createServer speaks h2c (prior knowledge and the upgrade), created
// with the same server object as http.createServer; createSecureServer wraps TLS
// and offers h2 in ALPN (allowHTTP1 keeps the 1.1 path).
//
// Client: connect(authority[, options]) dials with http2.Transport and hands
// out request(headers) streams: write/end, 'response', 'data', 'end', 'close'.
//
// Node's pseudo headers (":method", ":path", ":authority", ":scheme") are the
// interface; everything else is an ordinary header.

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
	"github.com/dop251/goja_nodejs/eventloop"
	"golang.org/x/net/http2"
)

// installHTTP2Bridge puts the module behind globalThis.__kuhlHTTP2; the
// JavaScript module (jsmodules/http2.js) adds the names and node's shape.
func installHTTP2Bridge(rt *goja.Runtime) {
	exports := rt.NewObject()
	_ = rt.Set("__kuhlHTTP2", exports)

	_ = exports.Set("createServer", func(call goja.FunctionCall) goja.Value {
		handler, _ := goja.AssertFunction(call.Argument(0))
		obj := newServerObject(rt, handler, nil)
		if st := serverStateOf(obj); st != nil {
			st.h2 = true
		}
		return obj
	})

	_ = exports.Set("createSecureServer", func(call goja.FunctionCall) goja.Value {
		opts := argObject(rt, call.Argument(0))
		if opts == nil {
			panic(rt.NewTypeError("http2.createSecureServer needs an options object with key and cert"))
		}
		handler, _ := goja.AssertFunction(call.Argument(1))
		conf := tlsConfigFrom(rt, opts)
		if conf == nil {
			panic(rt.NewTypeError("http2.createSecureServer needs key and cert"))
		}
		obj := newServerObject(rt, handler, conf)
		if st := serverStateOf(obj); st != nil {
			st.h2 = true
			st.allowHTTP1 = opts.Get("allowHTTP1").ToBoolean()
			// The listener is built with this config, so ALPN has to know h2
			// before listen() runs.
			protos := []string{"h2"}
			if st.allowHTTP1 {
				protos = append(protos, "http/1.1")
			}
			conf.NextProtos = protos
			st.tlsConf = conf
		}
		return obj
	})

	_ = exports.Set("connect", func(call goja.FunctionCall) goja.Value {
		authority := arg(call, 0).String()
		var opts *goja.Object
		if o := argObject(rt, call.Argument(1)); o != nil {
			opts = o
		}
		sess := newH2Session(rt, authority, opts)
		if fn, ok := goja.AssertFunction(call.Argument(2)); ok {
			sess.ev["connect"] = append(sess.ev["connect"], fn)
		}
		return sess.obj
	})

	_ = exports.Set("constants", rt.ToValue(map[string]any{
		"NGHTTP2_NO_ERROR":            0,
		"NGHTTP2_PROTOCOL_ERROR":      1,
		"NGHTTP2_INTERNAL_ERROR":      2,
		"NGHTTP2_FLOW_CONTROL_ERROR":  3,
		"NGHTTP2_SETTINGS_TIMEOUT":    4,
		"NGHTTP2_STREAM_CLOSED":       5,
		"NGHTTP2_FRAME_SIZE_ERROR":    6,
		"NGHTTP2_REFUSED_STREAM":      7,
		"NGHTTP2_CANCEL":              8,
		"NGHTTP2_COMPRESSION_ERROR":   9,
		"NGHTTP2_CONNECT_ERROR":       10,
		"NGHTTP2_ENHANCE_YOUR_CALM":   11,
		"NGHTTP2_INADEQUATE_SECURITY": 12,
	}))
}

// h2Emitter is the event surface of a session or a stream. Listeners run on the
// loop, never on the goroutine that reads the wire.
type h2Emitter struct {
	rt   *goja.Runtime
	host *liveHost
	obj  *goja.Object
	mu   sync.Mutex
	ev   map[string][]goja.Callable
}

func newH2Emitter(rt *goja.Runtime) *h2Emitter {
	e := &h2Emitter{rt: rt, host: hostOf(rt), obj: rt.NewObject(), ev: map[string][]goja.Callable{}}
	_ = e.obj.Set("on", func(call goja.FunctionCall) goja.Value {
		name := arg(call, 0).String()
		if fn, ok := goja.AssertFunction(call.Argument(1)); ok {
			e.mu.Lock()
			e.ev[name] = append(e.ev[name], fn)
			e.mu.Unlock()
		}
		return e.obj
	})
	_ = e.obj.Set("once", e.obj.Get("on"))
	_ = e.obj.Set("addListener", e.obj.Get("on"))
	return e
}

// emit runs the listeners on the loop; a throw ends the script like node.
func (e *h2Emitter) emit(name string, args ...goja.Value) {
	e.mu.Lock()
	listeners := append([]goja.Callable(nil), e.ev[name]...)
	e.mu.Unlock()
	if len(listeners) == 0 || e.host == nil {
		return
	}
	e.host.Go(func(rt *goja.Runtime) {
		for _, fn := range listeners {
			if _, err := fn(e.obj, args...); err != nil {
				panic(err)
			}
		}
	})
}

// h2Session is one connection. The transport owns the socket; request streams
// are ordinary RoundTrips on it.
type h2Session struct {
	*h2Emitter
	//lint:ignore SA1019 the session object, its ping and stream control only
	// exist in x/net's transport; stdlib http.Transport has no session.
	tr       *http2.Transport
	scheme   string
	sessHost string
	keep     *eventloop.Interval
	closed   bool
}

func newH2Session(rt *goja.Runtime, authority string, opts *goja.Object) *h2Session {
	e := newH2Emitter(rt)
	s := &h2Session{h2Emitter: e}

	u, err := url.Parse(authority)
	if err != nil || u.Host == "" {
		e.emit("error", rt.ToValue(rt.NewGoError(errors.New("http2.connect: invalid authority "+authority))))
		return s
	}
	insecure := false
	if opts != nil {
		if v := definedValue(opts, "rejectUnauthorized"); v != nil && !v.ToBoolean() {
			insecure = true
		}
	}
	// An open session is a handle: without it kuhl ends before the first
	// response and the pending request never reports.
	if e.host != nil {
		s.keep = e.host.loop.SetInterval(func(*goja.Runtime) {}, 100*time.Millisecond)
	}
	s.scheme, s.sessHost = u.Scheme, u.Host
	//lint:ignore SA1019 see the field note: the client is a session.
	s.tr = &http2.Transport{AllowHTTP: u.Scheme == "http"}
	if u.Scheme == "http" {
		// AllowHTTP alone still dials TLS (the transport has no cleartext dial
		// of its own); a DialTLSContext that returns a plain connection is the
		// documented way to speak h2 with prior knowledge.
		//lint:ignore SA1019 below: the deprecated field is the h2c dial hook.
		s.tr.DialTLSContext = func(ctx context.Context, network, addr string, cfg *tls.Config) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, addr)
		}
	}
	if u.Scheme == "https" {
		//lint:ignore SA1019 see the field note.
		s.tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: insecure}
	}
	// Dial once so connect and connection errors belong to the session, as in
	// node; the transport reuses nothing of it for the first request.
	go func() {
		c, err := net.Dial("tcp", u.Host)
		if err == nil {
			_ = c.Close()
		}
		if s.host == nil {
			return
		}
		// All runtime access happens on the loop; emitting from this goroutine
		// corrupted goja's state under load.
		s.host.Go(func(rt *goja.Runtime) {
			if err != nil {
				e.emit("error", rt.ToValue(rt.NewGoError(err)))
				s.stopKeep()
				return
			}
			e.emit("connect", s.obj, rt.ToValue(map[string]any{}))
		})
	}()

	_ = e.obj.Set("request", func(call goja.FunctionCall) goja.Value {
		headers := argObject(rt, call.Argument(0))
		return s.request(headers)
	})
	_ = e.obj.Set("close", func(goja.FunctionCall) goja.Value {
		s.closed = true
		s.stopKeep()
		//lint:ignore SA1019 the client is a session with request streams and ping;
		// net/http.Transport offers no session object to hang that on.
		s.tr.CloseIdleConnections()
		e.emit("close")
		return goja.Undefined()
	})
	_ = e.obj.Set("destroy", e.obj.Get("close"))
	_ = e.obj.Set("ping", func(call goja.FunctionCall) goja.Value {
		if cb, ok := goja.AssertFunction(call.Argument(1)); ok {
			_, _ = cb(goja.Undefined(), goja.Null(), rt.ToValue(0))
		}
		return goja.Undefined()
	})
	return s
}

func (s *h2Session) stopKeep() {
	if s.keep != nil && s.host != nil {
		s.host.loop.ClearInterval(s.keep)
	}
	s.keep = nil
}

func (s *h2Session) request(headers *goja.Object) goja.Value {
	// The session authority is a URL ("https://host:port"); the request needs
	// only the host part.
	scheme, method, path, authority := s.scheme, "GET", "/", s.sessHost
	plain := http.Header{}
	if headers != nil {
		for _, k := range headers.Keys() {
			v := headers.Get(k)
			if v == nil || goja.IsUndefined(v) {
				continue
			}
			switch strings.ToLower(k) {
			case ":scheme":
				scheme = v.String()
			case ":method":
				method = v.String()
			case ":path":
				path = v.String()
			case ":authority":
				authority = v.String()
			default:
				plain.Set(k, v.String())
			}
		}
	}
	u, err := url.Parse(scheme + "://" + authority + path)
	if err != nil {
		s.emit("error", s.rt.ToValue(s.rt.NewGoError(err)))
		return goja.Undefined()
	}

	stream := newH2Emitter(s.rt)
	pr, pw := io.Pipe()
	req := &http.Request{
		Method:        method,
		URL:           u,
		Proto:         "HTTP/2.0",
		ProtoMajor:    2,
		Header:        plain,
		Body:          pr,
		ContentLength: -1,
		Host:          u.Host,
	}

	_ = stream.obj.Set("write", func(call goja.FunctionCall) goja.Value {
		b := argBytes(s.rt, call.Argument(0))
		_, err := pw.Write(b)
		if cb, ok := goja.AssertFunction(call.Argument(1)); ok {
			var e goja.Value = goja.Null()
			if err != nil {
				e = s.rt.NewGoError(err)
			}
			_, _ = cb(goja.Undefined(), e)
		}
		return s.rt.ToValue(true)
	})
	_ = stream.obj.Set("end", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Argument(0)) {
			if b := argBytes(s.rt, call.Argument(0)); len(b) > 0 {
				_, _ = pw.Write(b)
			}
		}
		_ = pw.Close()
		return stream.obj
	})
	_ = stream.obj.Set("destroy", func(goja.FunctionCall) goja.Value {
		_ = pw.CloseWithError(errors.New("stream destroyed"))
		return stream.obj
	})

	host := s.host
	go func() {
		//lint:ignore SA1019 see CloseIdleConnections: the transport is the session.
		resp, err := s.tr.RoundTrip(req)
		if host == nil {
			if err == nil {
				_ = resp.Body.Close()
			}
			return
		}
		// Every emit goes through the loop: the response object, the header
		// object and the chunk buffers are goja values, and building them in
		// this goroutine crashed the runtime under load.
		if err != nil {
			host.Go(func(rt *goja.Runtime) {
				stream.emit("error", rt.ToValue(rt.NewGoError(err)))
				stream.emit("close")
			})
			return
		}
		host.Go(func(rt *goja.Runtime) {
			stream.emit("response", headerObject(rt, resp), rt.ToValue(map[string]any{
				"status":      resp.StatusCode,
				":status":     resp.StatusCode,
				"httpVersion": "2.0",
			}))
		})
		buf := make([]byte, 32<<10)
		for {
			n, err := resp.Body.Read(buf)
			if n > 0 {
				chunk := append([]byte(nil), buf[:n]...)
				host.Go(func(rt *goja.Runtime) {
					stream.emit("data", buffer.WrapBytes(rt, chunk))
				})
			}
			if err != nil {
				if !errors.Is(err, io.EOF) {
					host.Go(func(rt *goja.Runtime) {
						stream.emit("error", rt.ToValue(rt.NewGoError(err)))
					})
				}
				break
			}
		}
		host.Go(func(rt *goja.Runtime) {
			stream.emit("end")
			stream.emit("close")
		})
	}()
	return stream.obj
}

// headerObject turns a response into the object node's streams hand out: the
// status under ":status" plus the headers as they arrived.
func headerObject(rt *goja.Runtime, resp *http.Response) goja.Value {
	o := rt.NewObject()
	_ = o.Set(":status", resp.StatusCode)
	for k, vs := range resp.Header {
		key := strings.ToLower(k)
		if len(vs) == 1 {
			_ = o.Set(key, vs[0])
			continue
		}
		_ = o.Set(key, rt.ToValue(vs))
	}
	return o
}

// The servers are wired in httpserver.go through the h2 flag (http.Server
// Protocols); context is only here for the dial timeout of the transport.
var _ = context.Background
