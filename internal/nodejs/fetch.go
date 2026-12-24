package nodejs

// The Go half of fetch: one HTTP request per call, answered on the event loop.
// The JS half (js/web-api.js) owns Request, Response and the AbortSignal; this
// file only speaks net/http and hands back plain values, so nothing touches the
// runtime from the worker goroutine.

import (
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/eventloop"

	"github.com/go-browserhttp/browserhttp"
)

// fetchMaxBody caps what one answer may pull into memory. It is a variable
// so tests can lower the cap instead of serving 64 MiB.
var fetchMaxBody int64 = 64 << 20

// fetchTransport is shared across all fetch requests so connections are
// pooled and reused; each request builds only its own http.Client around it
// because timeout and redirect policy differ per call. It takes its proxy from
// HTTP_PROXY/HTTPS_PROXY/NO_PROXY like Go's default transport (the README
// promises that for fetch; http and https take none, as in node). Through a
// proxy, net/http does the TLS after CONNECT itself, so that hop presents Go's
// ClientHello, not browserhttp's Chrome one.
var fetchTransport = func() *http.Transport {
	t := browserhttp.NewTransport()
	t.Proxy = http.ProxyFromEnvironment
	return t
}()

func installFetch(rt *goja.Runtime) {
	_ = rt.Set("__kuhlFetch", map[string]any{
		"request": func(call goja.FunctionCall) goja.Value {
			opts := call.Argument(0).ToObject(rt)
			cb, _ := goja.AssertFunction(call.Argument(1))

			rawURL := opts.Get("url").String()
			method := strings.ToUpper(opts.Get("method").String())
			if method == "" {
				method = "GET"
			}
			redirect := opts.Get("redirect").String()
			var timeoutMs int64
			if v := opts.Get("timeout"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
				timeoutMs = v.ToInteger()
			}

			var headers [][2]string
			if hv := opts.Get("headers"); hv != nil && !goja.IsUndefined(hv) && !goja.IsNull(hv) {
				obj := hv.ToObject(rt)
				keys := obj.Keys()
				for _, k := range keys {
					val := obj.Get(k)
					if val == nil || goja.IsUndefined(val) {
						continue
					}
					headers = append(headers, [2]string{k, val.String()})
				}
			}

			var body []byte
			if bv := opts.Get("body"); bv != nil && !goja.IsUndefined(bv) && !goja.IsNull(bv) {
				switch b := bv.Export().(type) {
				case []byte:
					body = b
				case string:
					body = []byte(b)
				}
			}

			host := hostOf(rt)
			// A request in flight is a handle: without a keep timer the event
			// loop runs dry and kuhl exits before the answer arrives.
			var keep *eventloop.Interval
			if host != nil {
				keep = host.loop.SetInterval(func(*goja.Runtime) {}, 10*time.Millisecond)
			}
			go func() {
				res, err := doFetch(rawURL, method, headers, body, redirect, timeoutMs)
				if host == nil {
					return
				}
				host.Go(func(rt *goja.Runtime) {
					if keep != nil {
						host.loop.ClearInterval(keep)
					}
					if cb == nil {
						return
					}
					if err != nil {
						code, msg := fetchErrorParts(err)
						obj := rt.NewObject()
						_ = obj.Set("code", code)
						_ = obj.Set("message", msg)
						if _, e := cb(goja.Undefined(), obj, goja.Null()); e != nil {
							panic(e)
						}
						return
					}
					// The body crosses as an ArrayBuffer: a Go []byte would
					// arrive as an array of numbers.
					if data, ok := res["body"].([]byte); ok {
						res["body"] = rt.NewArrayBuffer(data)
					}
					if _, e := cb(goja.Undefined(), goja.Null(), rt.ToValue(res)); e != nil {
						panic(e)
					}
				})
			}()
			return goja.Undefined()
		},
	})
}

// doFetch performs the request and returns what the JS side needs: status,
// status text, headers as pairs and the body.
func doFetch(rawURL, method string, headers [][2]string, body []byte, redirect string, timeoutMs int64) (map[string]any, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("unsupported protocol scheme \"" + u.Scheme + "\"")
	}

	client := &http.Client{Transport: fetchTransport}
	if timeoutMs > 0 {
		client.Timeout = time.Duration(timeoutMs) * time.Millisecond
	} else {
		client.Timeout = 120 * time.Second
	}
	switch redirect {
	case "manual":
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}
	case "error":
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) > 0 {
				return errors.New("redirect not allowed")
			}
			return nil
		}
	}

	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, u.String(), reader)
	if err != nil {
		return nil, err
	}
	for _, h := range headers {
		req.Header.Set(h[0], h[1])
	}
	if len(body) > 0 && req.Header.Get("Content-Length") == "" {
		req.ContentLength = int64(len(body))
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	// Read one byte past the cap so an oversized answer is rejected instead
	// of silently handing back a truncated prefix as if it were complete.
	data, err := io.ReadAll(io.LimitReader(resp.Body, fetchMaxBody+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > fetchMaxBody {
		return nil, errors.New("fetch: response body exceeds " + strconv.FormatInt(fetchMaxBody, 10) + " bytes")
	}

	pairs := make([][2]string, 0, len(resp.Header))
	for k, values := range resp.Header {
		for _, v := range values {
			pairs = append(pairs, [2]string{strings.ToLower(k), v})
		}
	}

	return map[string]any{
		"status":     resp.StatusCode,
		"statusText": strings.TrimSpace(strings.TrimPrefix(resp.Status, strconv.Itoa(resp.StatusCode))),
		"headers":    pairs,
		"body":       data,
		"url":        resp.Request.URL.String(),
		"redirected": resp.Request.URL.String() != u.String(),
	}, nil
}

// fetchErrorParts maps a Go network error to the code node's fetch would show
// in the cause.
func fetchErrorParts(err error) (string, string) {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		if dnsErr.IsNotFound {
			return "ENOTFOUND", dnsErr.Error()
		}
		return "EAI_AGAIN", dnsErr.Error()
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		if errors.Is(opErr.Err, syscall.ECONNREFUSED) {
			return "ECONNREFUSED", opErr.Error()
		}
		if errors.Is(opErr.Err, syscall.ECONNRESET) {
			return "ECONNRESET", opErr.Error()
		}
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return "ECONNREFUSED", err.Error()
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return "ECONNREFUSED", urlErr.Error()
	}
	return "EIO", err.Error()
}
