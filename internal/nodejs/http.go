package nodejs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
	"github.com/dop251/goja_nodejs/eventloop"
	"github.com/dop251/goja_nodejs/require"

	"github.com/go-browserhttp/browserhttp"
)

// http and https are the pieces an API test needs: request, headers, body,
// status, redirects left to the caller (Node does the same), TLS verification
// on by default.
//
// The one deliberate difference: the exchange happens inside end(), so the
// 'response', 'data' and 'end' events arrive synchronously. A script that
// awaits the callback or listens on the events sees the same values; a script
// that measures how long the event loop took would notice.
func init() {
	require.RegisterCoreModule("http", func(rt *goja.Runtime, module *goja.Object) {
		installHTTP(rt, module, "http")
	})
	require.RegisterCoreModule("https", func(rt *goja.Runtime, module *goja.Object) {
		installHTTP(rt, module, "https")
	})
}

// httpMethods is Node's list, in its order: a router builds its method table
// from it, and a missing name turns a valid request into a 404.
var httpMethods = []string{
	"ACL", "BIND", "CHECKOUT", "CONNECT", "COPY", "DELETE", "GET", "HEAD",
	"LINK", "LOCK", "M-SEARCH", "MERGE", "MKACTIVITY", "MKCALENDAR", "MKCOL",
	"MOVE", "NOTIFY", "OPTIONS", "PATCH", "POST", "PROPFIND", "PROPPATCH",
	"PURGE", "PUT", "QUERY", "REBIND", "REPORT", "SEARCH", "SOURCE", "SUBSCRIBE",
	"TRACE", "UNBIND", "UNLINK", "UNLOCK", "UNSUBSCRIBE",
}

func installHTTP(rt *goja.Runtime, module *goja.Object, scheme string) {
	exports := module.Get("exports").(*goja.Object)

	// METHODS and STATUS_CODES are read at load time by routers, send,
	// finalhandler and CORS packages; without them a library fails while it is
	// being required, before anything listens. Both lists are Node's, and only
	// http carries them - node's https exports neither (measured 09.12.2026).
	if scheme == "http" {
		exports.Set("METHODS", rt.ToValue(httpMethods))
		codes := rt.NewObject()
		for code := 100; code < 600; code++ {
			if text := http.StatusText(code); text != "" {
				_ = codes.Set(strconv.Itoa(code), rt.ToValue(text))
			}
		}
		exports.Set("STATUS_CODES", codes)
	}

	exports.Set("request", func(call goja.FunctionCall) goja.Value {
		cr := newClientRequest(rt, scheme, call)
		return cr.object(rt)
	})
	exports.Set("get", func(call goja.FunctionCall) goja.Value {
		req := newClientRequest(rt, scheme, call)
		req.end(nil)
		return req.object(rt)
	})
	installServer(rt, exports, scheme)
	// Agent is a real class to inherit from: Playwright's happy-eyeballs agent
	// does `class HappyEyeballsAgent extends http.Agent`. Connecting through it is
	// refused, because kuhl's http does not go through an agent at all.
	// A Go function with the ConstructorCall signature is a real constructor in
	// goja: only that shape can be extended by a class.
	agent := func(call goja.ConstructorCall) *goja.Object {
		self := call.This // has the prototype of a subclass
		_ = self.Set("maxSockets", 8)
		_ = self.Set("maxFreeSockets", 8)
		_ = self.Set("keepAlive", false)
		_ = self.Set("sockets", rt.NewObject())
		_ = self.Set("freeSockets", rt.NewObject())
		_ = self.Set("createConnection", func(goja.FunctionCall) goja.Value {
			panic(rt.NewTypeError("http.Agent.createConnection is not available in kuhl: no socket layer"))
		})
		_ = self.Set("destroy", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
		return nil
	}
	exports.Set("Agent", rt.ToValue(agent))
	globalAgent, err := rt.New(exports.Get("Agent"))
	if err != nil {
		panic(err)
	}
	exports.Set("globalAgent", globalAgent)
}

// requestOptions is what the two Node argument shapes boil down to:
// request(url[, options][, callback]) and request(options[, callback]).
type requestOptions struct {
	scheme     string
	host       string
	port       string
	path       string
	method     string
	auth       string
	timeout    time.Duration
	insecure   bool
	headers    http.Header
	callback   goja.Callable
	headersSet map[string]bool
}

type clientRequest struct {
	rt      *goja.Runtime
	opts    requestOptions
	body    bytes.Buffer
	ended   bool
	bytes   int64
	aborted bool
	// abortErr is what destroy(err) was given; cancel ends a running exchange,
	// the body of its response included.
	abortErr goja.Value
	cancel   context.CancelFunc
	listen   map[string][]goja.Callable
	obj      *goja.Object
	// up is set once the body streams instead of being buffered.
	up        *uploadStream
	drainOnce []goja.Callable
}

// Request bodies stream once they pass requestStreamThreshold or when the
// script set Content-Length: a 512 MiB upload would otherwise sit in memory
// twice. Below that the body is buffered and sent with its length, as before.
// Variables, so a test can lower them.
var (
	requestStreamThreshold = 1 << 20
	requestHighWater       = 16 << 10
)

// uploadStream feeds a streaming request body. The loop appends chunks to
// pending; a writer goroutine copies them into the pipe the transport reads.
type uploadStream struct {
	pw      *io.PipeWriter
	mu      sync.Mutex
	pending [][]byte
	closing bool
	signal  chan struct{}
	// queued and needDrain are loop only: bytes not yet taken by the transport,
	// and whether write() answered false since the queue was last empty.
	queued    int
	needDrain bool
}

func newClientRequest(rt *goja.Runtime, scheme string, call goja.FunctionCall) *clientRequest {
	cr := &clientRequest{rt: rt, listen: map[string][]goja.Callable{}}
	cr.opts = requestOptions{
		scheme:     scheme,
		host:       "localhost",
		method:     "GET",
		path:       "/",
		headers:    http.Header{},
		headersSet: map[string]bool{},
	}
	var optsValue goja.Value
	args := call.Arguments
	if len(args) > 0 {
		if s, ok := requestURL(rt, args[0]); ok {
			cr.applyURL(s)
			if len(args) > 1 {
				optsValue = args[1]
			}
		} else {
			optsValue = args[0]
		}
	}
	if o := argObject(rt, optsValue); o != nil {
		cr.applyOptions(o)
	}
	// The callback is either the last argument or the second after a URL.
	if cb := lastCallable(rt, args); cb != nil {
		cr.opts.callback = cb
	}
	return cr
}

// requestURL answers the URL a request names first: a string, or a WHATWG URL
// object (node takes both; an object without being a URL is options).
func requestURL(rt *goja.Runtime, v goja.Value) (string, bool) {
	if s, ok := v.Export().(string); ok {
		return s, true
	}
	ctor, ok := rt.Get("URL").(*goja.Object)
	if ok && v != nil && rt.InstanceOf(v, ctor) {
		return v.ToObject(rt).Get("href").String(), true
	}
	return "", false
}

func lastCallable(rt *goja.Runtime, args []goja.Value) goja.Callable {
	for _, arg := range slices.Backward(args) {
		if fn, ok := goja.AssertFunction(arg); ok {
			return fn
		}
	}
	return nil
}

func (cr *clientRequest) applyURL(raw string) {
	u, err := url.Parse(raw)
	if err != nil {
		panic(cr.rt.NewTypeError(fmt.Sprintf("Invalid URL: %s", raw)))
	}
	if u.Scheme != "" {
		cr.opts.scheme = u.Scheme
	}
	if u.Hostname() != "" {
		cr.opts.host = u.Hostname()
	}
	if p := u.Port(); p != "" {
		cr.opts.port = p
	} else if u.Scheme == "https" {
		cr.opts.port = "443"
	} else if u.Scheme == "http" {
		cr.opts.port = "80"
	}
	cr.opts.path = u.RequestURI()
	if u.User != nil {
		pw, _ := u.User.Password()
		cr.opts.auth = u.User.Username() + ":" + pw
	}
}

// definedValue reads an option and treats null like an absent one: Node
// ignores { port: null }, while o.Get would hand back the string "null".
func definedValue(o *goja.Object, key string) goja.Value {
	v := o.Get(key)
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	return v
}

func (cr *clientRequest) applyOptions(o *goja.Object) {
	rt := cr.rt
	if v := definedValue(o, "protocol"); v != nil {
		cr.opts.scheme = strings.TrimSuffix(v.String(), ":")
	}
	if v := definedValue(o, "hostname"); v != nil {
		// A WHATWG URL's hostname keeps IPv6 brackets; the dial wants none.
		cr.opts.host = strings.TrimSuffix(strings.TrimPrefix(v.String(), "["), "]")
	} else if v := definedValue(o, "host"); v != nil {
		h := v.String()
		if strings.Contains(h, ":") && !strings.HasPrefix(h, "[") {
			if host, port, err := net.SplitHostPort(h); err == nil {
				cr.opts.host, cr.opts.port = host, port
			} else {
				cr.opts.host = h
			}
		} else {
			cr.opts.host = h
		}
	}
	if v := definedValue(o, "port"); v != nil {
		cr.opts.port = v.String()
	}
	if v := definedValue(o, "path"); v != nil {
		cr.opts.path = v.String()
	}
	if v := definedValue(o, "method"); v != nil {
		cr.opts.method = strings.ToUpper(v.String())
	}
	if v := definedValue(o, "auth"); v != nil {
		cr.opts.auth = v.String()
	}
	if v := definedValue(o, "timeout"); v != nil {
		cr.opts.timeout = time.Duration(v.ToInteger()) * time.Millisecond
	}
	if v := definedValue(o, "rejectUnauthorized"); v != nil {
		cr.opts.insecure = !v.ToBoolean()
	}
	if hv := definedValue(o, "headers"); hv != nil {
		if ho := argObject(rt, hv); ho != nil {
			for _, k := range ho.Keys() {
				cr.setHeader(k, ho.Get(k).String())
			}
		}
	}
}

func (cr *clientRequest) setHeader(name, value string) {
	cr.opts.headers.Set(name, value)
	cr.opts.headersSet[strings.ToLower(name)] = true
}

func (cr *clientRequest) object(rt *goja.Runtime) goja.Value {
	if cr.obj != nil {
		return cr.obj
	}
	obj := rt.NewObject()
	cr.obj = obj
	_ = obj.Set("method", cr.opts.method)
	_ = obj.Set("path", cr.opts.path)
	_ = obj.Set("write", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(cr.write(argBytes(rt, arg(call, 0))))
	})
	_ = obj.Set("end", func(call goja.FunctionCall) goja.Value {
		if b := argBytes(rt, arg(call, 0)); len(b) > 0 {
			cr.write(b)
		}
		cr.end(nil)
		return goja.Undefined()
	})
	_ = obj.Set("setHeader", func(call goja.FunctionCall) goja.Value {
		cr.setHeader(arg(call, 0).String(), arg(call, 1).String())
		return obj
	})
	_ = obj.Set("getHeader", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(cr.opts.headers.Get(arg(call, 0).String()))
	})
	_ = obj.Set("removeHeader", func(call goja.FunctionCall) goja.Value {
		cr.opts.headers.Del(arg(call, 0).String())
		return goja.Undefined()
	})
	_ = obj.Set("abort", func(goja.FunctionCall) goja.Value {
		cr.destroy(nil)
		return goja.Undefined()
	})
	_ = obj.Set("destroy", func(call goja.FunctionCall) goja.Value {
		cr.destroy(call.Argument(0))
		return obj
	})
	on := func(call goja.FunctionCall) goja.Value {
		name := arg(call, 0).String()
		if fn, ok := goja.AssertFunction(arg(call, 1)); ok {
			cr.listen[name] = append(cr.listen[name], fn)
		}
		return obj
	}
	_ = obj.Set("on", on)
	_ = obj.Set("once", func(call goja.FunctionCall) goja.Value {
		// Every event but drain fires once anyway; once('drain') must not
		// stay, or each drain runs all earlier pump callbacks again.
		if fn, ok := goja.AssertFunction(arg(call, 1)); ok && arg(call, 0).String() == "drain" {
			cr.drainOnce = append(cr.drainOnce, fn)
			return obj
		}
		return on(call)
	})
	_ = obj.Set("setTimeout", func(call goja.FunctionCall) goja.Value {
		cr.opts.timeout = time.Duration(arg(call, 0).ToInteger()) * time.Millisecond
		return obj
	})
	return obj
}

// wantsUpgrade reports whether the request asked for a protocol switch.
func (cr *clientRequest) wantsUpgrade() bool {
	if cr.opts.headers.Get("Upgrade") == "" {
		return false
	}
	for _, part := range strings.Split(cr.opts.headers.Get("Connection"), ",") {
		if strings.EqualFold(strings.TrimSpace(part), "upgrade") {
			return true
		}
	}
	return false
}

// bodyConn turns the 101 response body back into a net.Conn, which is what the
// upgrade socket needs. Deadlines do not exist on it; a websocket library does
// not set any on the raw connection.
type bodyConn struct {
	io.ReadWriteCloser
}

func (c bodyConn) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (c bodyConn) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (c bodyConn) SetDeadline(time.Time) error      { return nil }
func (c bodyConn) SetReadDeadline(time.Time) error  { return nil }
func (c bodyConn) SetWriteDeadline(time.Time) error { return nil }

// end starts the exchange. The wait for the response header must not run on the
// loop: a script may also run a server in the same process, and a synchronous
// wait would block the very server that has to answer (which is how the first
// hull self test deadlocked). The wait runs in a goroutine; the answer comes back
// through host.Go, the same way the body chunks already arrive.
func (cr *clientRequest) end(_ goja.Value) {
	if cr.ended {
		return
	}
	cr.ended = true
	if cr.up != nil {
		// The exchange runs already; the writer closes the pipe once the
		// queue is empty.
		cr.up.mu.Lock()
		cr.up.closing = true
		cr.up.mu.Unlock()
		cr.up.wake()
		return
	}
	var body io.Reader
	if cr.body.Len() > 0 {
		body = bytes.NewReader(cr.body.Bytes())
	}
	cr.exchange(body, cr.bytes)
}

// write buffers a body chunk, or queues it for the upload once the body
// streams. It answers false when the queue is above the high-water mark;
// 'drain' follows when the transport has taken everything.
func (cr *clientRequest) write(b []byte) bool {
	if cr.ended || len(b) == 0 {
		return true
	}
	cr.bytes += int64(len(b))
	if cr.up == nil {
		cr.body.Write(b)
		if cr.body.Len() <= requestStreamThreshold && !cr.opts.headersSet["content-length"] {
			return true
		}
		if hostOf(cr.rt) == nil {
			return true
		}
		cr.startUpload()
		b = append([]byte(nil), cr.body.Bytes()...)
		cr.body = bytes.Buffer{}
	} else {
		b = append([]byte(nil), b...)
	}
	u := cr.up
	u.queued += len(b)
	u.mu.Lock()
	u.pending = append(u.pending, b)
	u.mu.Unlock()
	u.wake()
	if u.queued >= requestHighWater {
		u.needDrain = true
		return false
	}
	return true
}

// startUpload starts the exchange with a pipe as the body. Its length is the
// script's Content-Length, or unknown, which Go sends chunked.
func (cr *clientRequest) startUpload() {
	pr, pw := io.Pipe()
	u := &uploadStream{pw: pw, signal: make(chan struct{}, 1)}
	cr.up = u
	length := int64(-1)
	if n, err := strconv.ParseInt(cr.opts.headers.Get("Content-Length"), 10, 64); err == nil {
		length = n
	}
	host := hostOf(cr.rt)
	go func() {
		var failed error
		for {
			u.mu.Lock()
			if len(u.pending) == 0 {
				closing := u.closing
				u.mu.Unlock()
				if closing {
					_ = pw.Close()
					return
				}
				<-u.signal
				continue
			}
			chunk := u.pending[0]
			u.pending = u.pending[1:]
			u.mu.Unlock()
			if failed == nil {
				// A failed write means the exchange is over; its error reaches
				// the script through the response side. The rest is dropped.
				_, failed = pw.Write(chunk)
			}
			n := len(chunk)
			host.Go(func(*goja.Runtime) {
				u.queued -= n
				if u.queued == 0 && u.needDrain {
					u.needDrain = false
					cr.emit("drain")
				}
			})
		}
	}()
	cr.exchange(pr, length)
}

// destroy ends the request as node does: before the response it is an 'error'
// on the request, after it only the body stops.
func (cr *clientRequest) destroy(err goja.Value) {
	if cr.aborted {
		return
	}
	cr.aborted = true
	cr.abortErr = err
	if cr.up != nil {
		cr.up.pw.CloseWithError(errors.New("socket hang up"))
	}
	cr.end(nil)
	if cr.cancel != nil {
		cr.cancel()
	}
}

// emitAborted reports a request that destroy ended before its response.
func (cr *clientRequest) emitAborted() {
	err := cr.abortErr
	if err == nil || goja.IsUndefined(err) || goja.IsNull(err) {
		err = newJSError(cr.rt, "socket hang up", map[string]any{"code": "ECONNRESET"})
	}
	if len(cr.listen["error"]) == 0 {
		panic(err)
	}
	cr.emit("error", err)
}

func (u *uploadStream) wake() {
	select {
	case u.signal <- struct{}{}:
	default:
	}
}

// exchange runs the request with the given body off the loop and delivers the
// answer on it.
func (cr *clientRequest) exchange(body io.Reader, length int64) {
	host := hostOf(cr.rt)
	// The transport lives in the runtime, so it must be looked up on the loop.
	transport := transportFor(cr.rt, cr.opts.insecure)
	var keep *eventloop.Interval
	if host != nil {
		keep = host.loop.SetInterval(func(*goja.Runtime) {}, 100*time.Millisecond)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cr.cancel = cancel
	if cr.aborted {
		cancel() // destroyed before end(): nothing may reach the server
	}
	go func() {
		data, err := cr.do(ctx, cancel, transport, body, length)
		if host == nil {
			if data != nil && data.body != nil {
				_ = data.body.Close()
			}
			return
		}
		host.Go(func(rt *goja.Runtime) {
			if keep != nil {
				host.loop.ClearInterval(keep)
			}
			if cr.aborted {
				if data != nil && data.body != nil {
					_ = data.body.Close()
				}
				cr.emitAborted()
				return
			}
			if err != nil {
				cr.emitError(err)
				return
			}
			cr.deliver(data)
		})
	}()
}

// deliver hands a finished response to the script: an upgrade becomes a socket,
// everything else a response object whose body streams afterwards.
func (cr *clientRequest) deliver(data *responseData) {
	resp := newResponse(cr.rt, data.status, data.statusText, data.headers, data.raw, data.body, data.cancel, data.timeout)
	resp.done = data.done
	// A 101 answer is an upgrade: Go hands the body as the raw connection, and
	// the script (ws does this) wants (res, socket, head) instead of a response
	// stream.
	if resp.status == 101 && cr.wantsUpgrade() {
		obj := resp.object()
		rw, ok := resp.body.(io.ReadWriteCloser)
		if !ok {
			cr.emitError(fmt.Errorf("upgrade: the connection is not readable and writable"))
			return
		}
		conn := newNetConn(cr.rt, hostOf(cr.rt), bodyConn{ReadWriteCloser: rw})
		head := buffer.WrapBytes(cr.rt, nil)
		for _, fn := range cr.listen["upgrade"] {
			if _, err := fn(cr.obj, obj, conn.obj, head); err != nil {
				panic(err)
			}
		}
		cr.listen["upgrade"] = nil
		return
	}
	resp.onRequestError = cr.emitError
	obj := resp.object()
	if cb := cr.opts.callback; cb != nil {
		if _, err := cb(goja.Undefined(), obj); err != nil {
			panic(err)
		}
		resp.stream()
		return
	}
	cr.emit("response", obj)
	resp.stream()
}

// do performs the exchange.
// httpMaxBodyBytes caps what one response may pull into memory. A variable, so
// a test can lower it instead of streaming 64 MiB.
var httpMaxBodyBytes = 64 << 20

// responseData is what do collects before the loop gets to build the JS objects:
// building them uses the runtime, and the runtime belongs to the loop.
type responseData struct {
	status     int
	statusText string
	headers    map[string][]string
	raw        []string
	body       io.ReadCloser
	cancel     context.CancelFunc
	done       <-chan struct{}
	timeout    time.Duration
}

func (cr *clientRequest) do(ctx context.Context, cancel context.CancelFunc, transport *http.Transport, body io.Reader, length int64) (*responseData, error) {
	port := cr.opts.port
	if port == "" {
		switch cr.opts.scheme {
		case "https":
			port = "443"
		default:
			port = "80"
		}
	}
	target := &url.URL{
		Scheme: cr.opts.scheme,
		Host:   net.JoinHostPort(cr.opts.host, port),
		Path:   "/",
	}
	if p := cr.opts.path; p != "" {
		pu, err := url.ParseRequestURI(p)
		if err != nil {
			return nil, err
		}
		target.Path, target.RawQuery = pu.Path, pu.RawQuery
	}
	if cr.opts.auth != "" {
		target.User = url.UserPassword(splitAuth(cr.opts.auth))
	}
	method := cr.opts.method
	var headerTimer *time.Timer
	if cr.opts.timeout > 0 {
		// A timeout in node means "the connection went quiet", not "the whole
		// exchange may not take longer". Here it guards the wait for the response
		// header; the body gets the same rule in stream(), restarted on every
		// chunk. A total limit would cut every large download at the timeout.
		headerTimer = time.AfterFunc(cr.opts.timeout, cancel)
	}
	handedOff := false
	defer func() {
		if !handedOff {
			cancel()
		}
	}()
	req, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return nil, err
	}
	for k, vs := range cr.opts.headers {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if body != nil {
		req.ContentLength = length
	}
	if cr.opts.insecure {
		// A private transport per request: its TLS setting must not leak into
		// the shared one, so its idle connection is closed with the request.
		defer transport.CloseIdleConnections()
	}
	client := &http.Client{Transport: transport}
	// Node does not follow redirects on request(); neither do we.
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	// A response body is untrusted input: a server can stream gigabytes and take
	// the host down with it. The body is streamed, and the cap is counted while
	// it arrives (httpMaxBodyBytes) - a variable so a test can lower it.
	status, statusText := resp.StatusCode, strings.TrimPrefix(resp.Status, strconv.Itoa(resp.StatusCode))
	statusText = strings.TrimSpace(statusText)
	headerValues := map[string][]string(resp.Header)
	raw := make([]string, 0, len(resp.Header)*2)
	for k, vs := range resp.Header {
		for _, v := range vs {
			raw = append(raw, k, v)
		}
	}
	if headerTimer != nil {
		headerTimer.Stop()
	}
	handedOff = true
	return &responseData{status: status, statusText: statusText, headers: headerValues, raw: raw,
		body: resp.Body, cancel: cancel, done: ctx.Done(), timeout: cr.opts.timeout}, nil
}

// transportFor returns the request transport of one runtime. A fresh
// http.Transport per request was never closed, and each one kept its idle
// connection and its goroutine alive for the whole process.
func transportFor(rt *goja.Runtime, insecure bool) *http.Transport {
	if !insecure {
		if v := rt.Get(httpTransportKey); v != nil {
			if t, ok := v.Export().(*http.Transport); ok {
				return t
			}
		}
	}
	t := browserhttp.NewTransportWithOptions(browserhttp.Options{InsecureSkipVerify: insecure})
	t.Proxy = nil
	if !insecure {
		_ = rt.Set(httpTransportKey, rt.ToValue(t))
	}
	return t
}

const httpTransportKey = "__kuhlHttpTransport"

func splitAuth(auth string) (string, string) {
	if before, after, ok := strings.Cut(auth, ":"); ok {
		return before, after
	}
	return auth, ""
}

// clientResponse is the read side: the headers Node exposes plus the events a
// script attaches to.
type clientResponse struct {
	rt      *goja.Runtime
	status  int
	text    string
	headers map[string][]string
	raw     []string
	body    io.ReadCloser
	enc     string
	listen  map[string][]goja.Callable
	emitted bool
	obj     *goja.Object
	host    *liveHost
	closed  bool
	// failed says an error ended the body: then there is no 'end', or a
	// truncated download would look complete.
	failed bool
	// cancel ends the request context; it is called once the body is over, so a
	// timeout covers what it says it covers.
	cancel context.CancelFunc
	// done closes with that context, so a paused reader notices the end too.
	done <-chan struct{}
	// idleTimeout is how long the body may stay silent before the request is
	// abandoned - node's timeout rule, not a limit on the whole download.
	idleTimeout time.Duration
	// onRequestError reports a body that had to be abandoned to the request too:
	// a script that only listens there has to learn about it, and that is where
	// kuhl's body cap has always spoken.
	onRequestError func(error)
	// consumed says the body goes into a file (a pipe). Then the size cap does
	// not apply: the bytes never sit in memory, which is the only thing the cap
	// guards. A data listener does not count - a script that collects chunks is
	// still holding them, and that is what the cap is for.
	consumed atomic.Bool
	// paused stops the reader goroutine until resume() wakes it; inflight caps
	// the chunks queued for the loop, so a slow consumer holds a few chunks
	// instead of the whole download.
	mu       sync.Mutex
	paused   bool
	wake     chan struct{}
	inflight chan struct{}
	// held keeps chunks that reached the loop after pause(), and heldEnd an
	// end that came behind them; resume() delivers both. Loop only.
	held    [][]byte
	heldEnd bool
}

func newResponse(rt *goja.Runtime, status int, text string, headers map[string][]string, raw []string, body io.ReadCloser, cancel context.CancelFunc, timeout time.Duration) *clientResponse {
	state := stateOf(rt)
	r := &clientResponse{rt: rt, status: status, text: text, headers: headers, raw: raw, body: body, listen: map[string][]goja.Callable{}, cancel: cancel, idleTimeout: timeout,
		wake: make(chan struct{}, 1), inflight: make(chan struct{}, 4)}
	if state != nil {
		r.host = state.host
	}
	return r
}

var debugHTTPStream = os.Getenv("KUHL_DEBUG_STREAM") != ""

// stream reads the body and emits it in chunks, the way a response arrives. The
// read happens off the loop goroutine; every chunk is handed back with host.Go,
// so a listener attached right after get() is already there when the first chunk
// comes. A keep interval holds the loop open until the body is done - without it
// goja would end the program between two chunks.
func (r *clientResponse) stream() {
	if r.body == nil {
		if r.host != nil {
			r.host.Go(func(rt *goja.Runtime) { r.finish() })
		}
		return
	}
	var idle *time.Timer
	if r.idleTimeout > 0 && r.cancel != nil {
		idle = time.AfterFunc(r.idleTimeout, r.cancel)
	}
	var keep *eventloop.Interval
	if r.host != nil {
		keep = r.host.loop.SetInterval(func(*goja.Runtime) {}, 200*time.Millisecond)
	}
	go func() {
		defer func() {
			if idle != nil {
				idle.Stop()
			}
			_ = r.body.Close()
			if keep != nil && r.host != nil {
				r.host.loop.ClearInterval(keep)
			}
			if r.host != nil {
				r.host.Go(func(rt *goja.Runtime) { r.finish() })
			}
		}()
		buf := make([]byte, 64<<10)
		var total int64
		for {
			r.mu.Lock()
			paused := r.paused
			r.mu.Unlock()
			if paused {
				if idle != nil {
					idle.Stop()
				}
				select {
				case <-r.wake:
					if idle != nil {
						idle.Reset(r.idleTimeout)
					}
					continue
				case <-r.done:
				}
			}
			n, err := r.body.Read(buf)
			if idle != nil {
				idle.Reset(r.idleTimeout)
			}
			if debugHTTPStream {
				fmt.Fprintf(os.Stderr, "stream: n=%d err=%v\n", n, err)
			}
			if n > 0 {
				total += int64(n)
				if total > int64(httpMaxBodyBytes) && !r.consumed.Load() {
					if r.host != nil {
						r.host.Go(func(rt *goja.Runtime) {
							err := &bodyLimitError{max: httpMaxBodyBytes}
							r.failed = true
							r.emitTo("error", rt.NewGoError(err))
							if r.onRequestError != nil {
								r.onRequestError(err)
							}
						})
					}
					return
				}
				chunk := append([]byte(nil), buf[:n]...)
				if r.host != nil {
					r.inflight <- struct{}{}
					r.host.Go(func(rt *goja.Runtime) {
						<-r.inflight
						if r.isPaused() {
							r.held = append(r.held, chunk)
							return
						}
						r.emitTo("data", r.chunkOf(chunk))
					})
				}
			}
			if err != nil {
				// A broken body is an error, not an end: a truncated download that
				// reports "end" would look like a complete file.
				if err != io.EOF && r.host != nil {
					e := err
					r.host.Go(func(rt *goja.Runtime) {
						r.failed = true
						r.emitTo("error", rt.NewGoError(e))
					})
				}
				return
			}
		}
	}()
}

// finish emits end (and close) once, after the last chunk.
func (r *clientResponse) finish() {
	if r.closed {
		return
	}
	if len(r.held) > 0 {
		r.heldEnd = true
		return
	}
	r.closed = true
	if !r.failed {
		r.emitTo("end")
	}
	r.emitTo("close")
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
}

func (r *clientResponse) emitTo(name string, args ...goja.Value) {
	for _, fn := range r.listen[name] {
		if _, err := fn(goja.Undefined(), args...); err != nil {
			panic(err)
		}
	}
	// data is not a one-time event: every chunk goes to the same listeners, and
	// clearing them after the first one is how a download lost all but 3 KB.
	if name != "data" {
		r.listen[name] = nil
	}
}

func (r *clientResponse) object() goja.Value {
	rt := r.rt
	obj := rt.NewObject()
	_ = obj.Set("statusCode", r.status)
	_ = obj.Set("statusMessage", r.text)
	_ = obj.Set("httpVersion", "1.1")
	hdr := rt.NewObject()
	for k, vs := range r.headers {
		lower := strings.ToLower(k)
		if lower == "set-cookie" {
			_ = hdr.Set(lower, rt.ToValue(vs))
			continue
		}
		_ = hdr.Set(lower, rt.ToValue(strings.Join(vs, ", ")))
	}
	_ = obj.Set("headers", hdr)
	_ = obj.Set("rawHeaders", rt.ToValue(r.raw))
	_ = obj.Set("complete", true)
	r.obj = obj

	on := func(call goja.FunctionCall) goja.Value {
		name := arg(call, 0).String()
		fn, ok := goja.AssertFunction(arg(call, 1))
		if !ok {
			return obj
		}
		if r.emitted {
			// A listener added after the fact still sees its event, which is
			// what a script written against asynchronous Node expects.
			r.serveLate(name, fn)
			return obj
		}
		r.listen[name] = append(r.listen[name], fn)
		return obj
	}
	_ = obj.Set("on", on)
	_ = obj.Set("once", on)
	_ = obj.Set("setEncoding", func(call goja.FunctionCall) goja.Value {
		r.enc = arg(call, 0).String()
		return obj
	})
	// pipe is what a download needs: the body goes into a writable while it
	// arrives, so a 170 MB archive never sits in memory.
	_ = obj.Set("pipe", func(call goja.FunctionCall) goja.Value {
		dest := call.Argument(0)
		destObj, ok := dest.(*goja.Object)
		if !ok {
			return dest
		}
		r.consumed.Store(true)
		write, _ := goja.AssertFunction(destObj.Get("write"))
		end, _ := goja.AssertFunction(destObj.Get("end"))
		resume := r.rt.ToValue(func(goja.FunctionCall) goja.Value {
			r.resume()
			return goja.Undefined()
		})
		once, _ := goja.AssertFunction(destObj.Get("once"))
		if fn, ok := goja.AssertFunction(r.rt.ToValue(func(call goja.FunctionCall) goja.Value {
			if write != nil {
				// write() answering false is backpressure: wait for 'drain'.
				if ok, _ := write(destObj, call.Argument(0)); ok != nil && !ok.ToBoolean() && once != nil {
					r.pause()
					_, _ = once(destObj, r.rt.ToValue("drain"), resume)
				}
			}
			return goja.Undefined()
		})); ok {
			r.listen["data"] = append(r.listen["data"], fn)
		}
		if fn, ok := goja.AssertFunction(r.rt.ToValue(func(call goja.FunctionCall) goja.Value {
			if end != nil {
				_, _ = end(destObj)
			}
			return goja.Undefined()
		})); ok {
			r.listen["end"] = append(r.listen["end"], fn)
		}
		return dest
	})
	_ = obj.Set("pause", func(call goja.FunctionCall) goja.Value {
		r.pause()
		return obj
	})
	_ = obj.Set("resume", func(call goja.FunctionCall) goja.Value {
		r.resume()
		return obj
	})
	_ = obj.Set("isPaused", func(call goja.FunctionCall) goja.Value {
		return r.rt.ToValue(r.isPaused())
	})
	_ = obj.Set("destroy", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	return obj
}

func (r *clientResponse) pause() {
	r.mu.Lock()
	r.paused = true
	r.mu.Unlock()
}

func (r *clientResponse) isPaused() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.paused
}

// resume runs on the loop: it hands over what was held back, then lets the
// reader go on.
func (r *clientResponse) resume() {
	r.mu.Lock()
	r.paused = false
	r.mu.Unlock()
	for len(r.held) > 0 && !r.isPaused() {
		chunk := r.held[0]
		r.held = r.held[1:]
		r.emitTo("data", r.chunkOf(chunk))
	}
	if r.heldEnd && len(r.held) == 0 {
		r.heldEnd = false
		r.finish()
	}
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// serveLate hands the events to a listener that was attached after the body had
// already been read.
func (r *clientResponse) serveLate(name string, fn goja.Callable) {
	// Streaming broke the old "the whole body is already here" shortcut: a
	// listener that comes after the fact sees what is left of the stream, which
	// for data means nothing once end was emitted. Saying that is better than
	// replaying a body that is no longer in memory.
	_ = fn
}

func (r *clientResponse) chunkOf(b []byte) goja.Value {
	if r.enc != "" {
		if s, ok := encodeString(b, r.enc); ok {
			return r.rt.ToValue(s)
		}
	}
	return buffer.WrapBytes(r.rt, b)
}

// flush emits data, end and close in order, once.
// flush is gone: the body is no longer a buffer that gets replayed. stream()
// sends the chunks as they arrive and finish() says when the body is over.

func (cr *clientRequest) emit(name string, args ...goja.Value) {
	listeners := cr.listen[name]
	if name == "drain" {
		listeners = append(listeners[:len(listeners):len(listeners)], cr.drainOnce...)
		cr.drainOnce = nil
	}
	for _, fn := range listeners {
		if _, err := fn(goja.Undefined(), args...); err != nil {
			panic(err)
		}
	}
	// drain comes again with every full queue; the others happen once.
	if name != "drain" {
		cr.listen[name] = nil
	}
}

// bodyLimitError is ours, not the network's: the body was too large. Sending it
// through nodeErr turned it into "UNKNOWN: unknown error, connect" and hid why.
type bodyLimitError struct{ max int }

func (e *bodyLimitError) Error() string {
	return fmt.Sprintf("response body exceeds %d bytes", e.max)
}

// emitError reports a transport failure the way Node does: as an 'error' event
// when someone listens, as a thrown error otherwise.
func (cr *clientRequest) emitError(err error) {
	var limit *bodyLimitError
	if errors.As(err, &limit) {
		obj := newJSError(cr.rt, err.Error(), map[string]any{"code": "ERR_HTTP_BODY_LIMIT"})
		if len(cr.listen["error"]) == 0 {
			panic(obj)
		}
		cr.emit("error", cr.rt.ToValue(obj))
		return
	}
	if len(cr.listen["error"]) == 0 {
		throw(cr.rt, err, "connect", cr.opts.host)
	}
	cr.emit("error", cr.rt.ToValue(nodeErr(cr.rt, err, "connect", cr.opts.host)))
}
