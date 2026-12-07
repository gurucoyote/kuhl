package nodejs

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
	"github.com/dop251/goja_nodejs/require"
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

func installHTTP(rt *goja.Runtime, module *goja.Object, scheme string) {
	exports := module.Get("exports").(*goja.Object)

	exports.Set("request", func(call goja.FunctionCall) goja.Value {
		cr := newClientRequest(rt, scheme, call)
		return cr.object(rt)
	})
	exports.Set("get", func(call goja.FunctionCall) goja.Value {
		req := newClientRequest(rt, scheme, call)
		req.end(nil)
		return req.object(rt)
	})
	exports.Set("createServer", func(call goja.FunctionCall) goja.Value {
		panic(rt.NewTypeError("http.createServer is not implemented: kuhl has no listening sockets"))
	})
	// Agent is a real class to inherit from: Playwright's happy-eyeballs agent
	// does `class HappyEyeballsAgent extends http.Agent`. Connecting through it is
	// refused, because kuhl's http does not go through an agent at all.
	// A Go function with the ConstructorCall signature is a real constructor in
	// goja: only that shape can be extended by a class.
	agent := func(call goja.ConstructorCall) *goja.Object {
		self := rt.NewObject()
		_ = self.Set("maxSockets", 8)
		_ = self.Set("maxFreeSockets", 8)
		_ = self.Set("keepAlive", false)
		_ = self.Set("sockets", rt.NewObject())
		_ = self.Set("freeSockets", rt.NewObject())
		_ = self.Set("createConnection", func(goja.FunctionCall) goja.Value {
			panic(rt.NewTypeError("http.Agent.createConnection is not available in kuhl: no socket layer"))
		})
		_ = self.Set("destroy", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
		return self
	}
	exports.Set("Agent", rt.ToValue(agent))
	exports.Set("globalAgent", rt.ToValue(agent(goja.ConstructorCall{})))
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
	listen  map[string][]goja.Callable
	obj     *goja.Object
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
		if s, ok := args[0].Export().(string); ok {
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
		cr.opts.host = v.String()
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
		b := argBytes(rt, arg(call, 0))
		cr.body.Write(b)
		cr.bytes += int64(len(b))
		return rt.ToValue(true)
	})
	_ = obj.Set("end", func(call goja.FunctionCall) goja.Value {
		if b := argBytes(rt, arg(call, 0)); len(b) > 0 {
			cr.body.Write(b)
			cr.bytes += int64(len(b))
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
	_ = obj.Set("abort", func(call goja.FunctionCall) goja.Value {
		cr.aborted = true
		return goja.Undefined()
	})
	_ = obj.Set("on", func(call goja.FunctionCall) goja.Value {
		name := arg(call, 0).String()
		if fn, ok := goja.AssertFunction(arg(call, 1)); ok {
			cr.listen[name] = append(cr.listen[name], fn)
		}
		return obj
	})
	_ = obj.Set("once", obj.Get("on"))
	_ = obj.Set("setTimeout", func(call goja.FunctionCall) goja.Value {
		cr.opts.timeout = time.Duration(arg(call, 0).ToInteger()) * time.Millisecond
		return obj
	})
	return obj
}

func (cr *clientRequest) end(_ goja.Value) {
	if cr.ended {
		return
	}
	cr.ended = true
	if cr.aborted {
		cr.emitError(fmt.Errorf("socket hang up"))
		return
	}
	resp, err := cr.do()
	if err != nil {
		cr.emitError(err)
		return
	}
	obj := resp.object()
	if cb := cr.opts.callback; cb != nil {
		if _, err := cb(goja.Undefined(), obj); err != nil {
			panic(err)
		}
		resp.flush()
		return
	}
	cr.emit("response", obj)
	resp.flush()
}

// do performs the exchange.
// httpMaxBodyBytes caps what one response may pull into memory. A variable, so
// a test can lower it instead of streaming 64 MiB.
var httpMaxBodyBytes = 64 << 20

func (cr *clientRequest) do() (*clientResponse, error) {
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
	var body io.Reader
	if cr.body.Len() > 0 {
		body = bytes.NewReader(cr.body.Bytes())
	}
	ctx := context.Background()
	var cancel context.CancelFunc
	if cr.opts.timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, cr.opts.timeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return nil, err
	}
	for k, vs := range cr.opts.headers {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if cr.bytes > 0 && req.Header.Get("Content-Length") == "" {
		req.ContentLength = cr.bytes
	}
	transport := transportFor(cr.rt, cr.opts.insecure)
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
	defer resp.Body.Close()
	// A response body is untrusted input: a server can stream gigabytes and
	// take the host down with it. The cap is a variable so a test can lower it.
	maxBodyBytes := httpMaxBodyBytes
	var buf bytes.Buffer
	n, err := io.Copy(&buf, io.LimitReader(resp.Body, int64(maxBodyBytes)+1))
	if err != nil {
		return nil, err
	}
	if n > int64(maxBodyBytes) {
		return nil, &bodyLimitError{max: maxBodyBytes}
	}
	status, statusText := resp.StatusCode, strings.TrimPrefix(resp.Status, strconv.Itoa(resp.StatusCode))
	statusText = strings.TrimSpace(statusText)
	headerValues := map[string][]string(resp.Header)
	raw := make([]string, 0, len(resp.Header)*2)
	for k, vs := range resp.Header {
		for _, v := range vs {
			raw = append(raw, k, v)
		}
	}
	bodyBytes := append([]byte(nil), buf.Bytes()...)
	return newResponse(cr.rt, status, statusText, headerValues, raw, bodyBytes), nil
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
	t := &http.Transport{
		Proxy:           nil,
		TLSClientConfig: &tls.Config{InsecureSkipVerify: insecure},
	}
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
	body    []byte
	enc     string
	listen  map[string][]goja.Callable
	emitted bool
}

func newResponse(rt *goja.Runtime, status int, text string, headers map[string][]string, raw []string, body []byte) *clientResponse {
	return &clientResponse{rt: rt, status: status, text: text, headers: headers, raw: raw, body: body, listen: map[string][]goja.Callable{}}
}

func (r *clientResponse) emitTo(name string, args ...goja.Value) {
	for _, fn := range r.listen[name] {
		if _, err := fn(goja.Undefined(), args...); err != nil {
			panic(err)
		}
	}
	r.listen[name] = nil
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
	_ = obj.Set("pause", func(call goja.FunctionCall) goja.Value { return obj })
	_ = obj.Set("resume", func(call goja.FunctionCall) goja.Value { return obj })
	_ = obj.Set("destroy", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	return obj
}

// serveLate hands the events to a listener that was attached after the body had
// already been read.
func (r *clientResponse) serveLate(name string, fn goja.Callable) {
	switch name {
	case "data":
		if len(r.body) > 0 {
			if _, err := fn(goja.Undefined(), r.chunk()); err != nil {
				panic(err)
			}
		}
	case "end":
		if _, err := fn(goja.Undefined()); err != nil {
			panic(err)
		}
	case "close":
		if _, err := fn(goja.Undefined()); err != nil {
			panic(err)
		}
	}
}

func (r *clientResponse) chunk() goja.Value {
	if r.enc != "" {
		if s, ok := encodeString(r.body, r.enc); ok {
			return r.rt.ToValue(s)
		}
	}
	return buffer.WrapBytes(r.rt, r.body)
}

// flush emits data, end and close in order, once.
func (r *clientResponse) flush() {
	if r.emitted {
		return
	}
	r.emitted = true
	if len(r.body) > 0 {
		r.emitTo("data", r.chunk())
	}
	r.emitTo("end")
	r.emitTo("close")
}

func (cr *clientRequest) emit(name string, args ...goja.Value) {
	for _, fn := range cr.listen[name] {
		if _, err := fn(goja.Undefined(), args...); err != nil {
			panic(err)
		}
	}
	cr.listen[name] = nil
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
