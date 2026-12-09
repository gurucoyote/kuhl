// Package brunort gives a .bru script the objects it expects: req, res, bru,
// expect and test. The runtime and the "several blocks in one state" come from
// nodejs.Session; this package only adds what Bruno puts on top.
package brunort

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/gurucoyote/kuhl/internal/nodejs"
)

// Multipart is a form a script built with require("form-data"). The script names
// the fields; the host turns them into bytes, so no stream is needed.
type Multipart struct {
	Fields []MultipartField
}

// MultipartField is one part. File is true for a value that was a file path or a
// stream object, whose path is then in Value.
type MultipartField struct {
	Name  string
	Value string
	File  bool
}

// Request is the request a script sees and may change.
type Request struct {
	Method  string
	URL     string
	Headers map[string]string
	Body    string
	// Multipart is set when a pre-request script passed a form-data object to
	// req.setBody; the host builds the bytes, so Body stays empty.
	Multipart *Multipart
}

// Response is the answer the tests look at.
type Response struct {
	Status     int
	StatusText string
	Headers    map[string]string
	Body       []byte
	URL        string
	TimeMS     int64
}

// Result is one test() from a tests block.
type Result struct {
	Name    string
	Passed  bool
	Message string
}

// Context is one request's scripting state: the session, the variables a script
// sets, and the current request and response.
type Context struct {
	s     *nodejs.Session
	vars  map[string]any
	env   string
	req   *Request
	res   *Response
	n     int
	extra map[string]string
	// stopped is set by bru.runner.stopExecution() in a pre-request script.
	stopped bool
	// skipped is set by bru.runner.skipRequest(): the request is not sent.
	skipped bool
	// next names the request to jump to after this one (bru.runner.setNextRequest).
	next string
}

// New prepares a session: chai is loaded, expect and assert are global, and
// test(name, fn) collects instead of throwing, like Bruno's tests block.
func New(s *nodejs.Session) (*Context, error) {
	c := &Context{s: s, vars: map[string]any{}, extra: map[string]string{}}
	if _, err := s.RunBlock("[brunort-setup]", setupScript); err != nil {
		return nil, fmt.Errorf("brunort: setup: %w", err)
	}
	// bru is available in every block, including a pre-request script that runs
	// before any request object exists.
	c.publishBru()
	return c, nil
}

// The context a Bruno script relies on. test() records a failure and keeps
// going, because one failing assertion must not hide the rest of the block.
const setupScript = `
(function () {
  var chai = require("chai");
  globalThis.expect = chai.expect;
  globalThis.assert = chai.assert;
  globalThis.__kuhlTests = [];
  globalThis.test = function (name, fn) {
    try {
      fn();
      __kuhlTests.push({ name: String(name), passed: true, message: "" });
    } catch (e) {
      __kuhlTests.push({ name: String(name), passed: false, message: String((e && e.message) || e) });
    }
  };
})();
`

// SetVars seeds the variables a script sees (environment, collection, request).
// A script's own bru.setVar adds to the same map and wins.
func (c *Context) SetVars(vars map[string]string) {
	for k, v := range vars {
		if _, ok := c.vars[k]; !ok {
			c.vars[k] = v
		}
	}
}

// SetEnvName names the active environment, as bru.getEnvName() reports it.
func (c *Context) SetEnvName(name string) { c.env = name }

// Variables returns what scripts set, for the next request in a run.
func (c *Context) Variables() map[string]any {
	out := make(map[string]any, len(c.vars))
	for k, v := range c.vars {
		out[k] = v
	}
	return out
}

// SetRequest publishes a request as the global req. It returns the re-read
// request afterwards, so a change made by a pre-request script is visible.
func (c *Context) SetRequest(r Request) {
	c.req = &r
	c.publishRequest()
}

// Request returns the request as it stands now, after pre-request scripts.
func (c *Context) Request() Request {
	if c.req == nil {
		return Request{}
	}
	return *c.req
}

// SetResponse publishes a response as the global res.
func (c *Context) SetResponse(r Response) {
	c.res = &r
	c.publishResponse()
}

// RunPreRequest runs a pre-request script.
func (c *Context) RunPreRequest(src, where string) error {
	if strings.TrimSpace(src) == "" {
		return nil
	}
	_, err := c.s.RunBlock(where, src)
	return err
}

// RunTests runs a tests block and returns what test() recorded. The results
// belong to this block only.
func (c *Context) RunTests(src, where string) ([]Result, error) {
	if strings.TrimSpace(src) == "" {
		return nil, nil
	}
	if err := c.SetGlobalTests(nil); err != nil {
		return nil, err
	}
	if _, err := c.s.RunBlock(where, src); err != nil {
		// A throw outside test() is a broken block, not a failed assertion; the
		// caller reports it as such.
		return c.collectTests(), err
	}
	return c.collectTests(), nil
}

// RunPostResponse runs a post-response script, where variables are usually set.
func (c *Context) RunPostResponse(src, where string) error {
	if strings.TrimSpace(src) == "" {
		return nil
	}
	if _, err := c.s.RunBlock(where, src); err != nil {
		return err
	}
	return nil
}

func (c *Context) SetGlobalTests(v any) error {
	if v == nil {
		_, err := c.s.RunBlock("[brunort-reset]", "globalThis.__kuhlTests = [];")
		return err
	}
	return c.s.SetGlobal("__kuhlTests", v)
}

// collectTests reads __kuhlTests out of the runtime.
func (c *Context) collectTests() []Result {
	v, err := c.s.RunBlock("[brunort-collect]",
		"return JSON.stringify(globalThis.__kuhlTests || [])")
	if err != nil {
		return []Result{{Name: "collect", Passed: false, Message: err.Error()}}
	}
	raw := ""
	if v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		raw = v.String()
	}
	if raw == "" || raw == "[]" {
		return nil
	}
	var out []Result
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return []Result{{Name: "collect", Passed: false, Message: "cannot read test results: " + err.Error()}}
	}
	return out
}

// publishRequest builds the req object a script uses. Every method goes through
// a closure over the current request, so req.setHeader and the host see the same
// header map. Bruno's names are kept with get/set prefixes; plain properties
// exist as well, because hand-written scripts use both.
func (c *Context) publishRequest() {
	rt := c.s.Runtime()
	obj := rt.NewObject()
	set := func(name string, fn func(call goja.FunctionCall) goja.Value) {
		_ = obj.Set(name, fn)
	}
	get := func(name string) string {
		if c.req == nil {
			return ""
		}
		switch name {
		case "method":
			return c.req.Method
		case "url":
			return c.req.URL
		case "body":
			return c.req.Body
		}
		return ""
	}
	set2 := func(name, value string) {
		if c.req == nil {
			return
		}
		switch name {
		case "method":
			c.req.Method = value
		case "url":
			c.req.URL = value
		case "body":
			c.req.Body = value
		}
	}
	set("getUrl", func(goja.FunctionCall) goja.Value { return rt.ToValue(get("url")) })
	set("getMethod", func(goja.FunctionCall) goja.Value { return rt.ToValue(get("method")) })
	set("getBody", func(goja.FunctionCall) goja.Value { return rt.ToValue(get("body")) })
	set("setUrl", func(call goja.FunctionCall) goja.Value {
		set2("url", call.Argument(0).String())
		return goja.Undefined()
	})
	set("setMethod", func(call goja.FunctionCall) goja.Value {
		set2("method", call.Argument(0).String())
		return goja.Undefined()
	})
	set("setBody", func(call goja.FunctionCall) goja.Value {
		v := call.Argument(0)
		if form, ok := formDataOf(v); ok {
			c.req.Multipart = form
			c.req.Body = ""
			set2("body", "")
			return goja.Undefined()
		}
		c.req.Multipart = nil
		set2("body", v.String())
		return goja.Undefined()
	})
	set("getHost", func(goja.FunctionCall) goja.Value {
		host := get("url")
		if i := strings.Index(host, "://"); i >= 0 {
			rest := host[i+3:]
			if j := strings.IndexAny(rest, "/?#"); j >= 0 {
				rest = rest[:j]
			}
			return rt.ToValue(rest)
		}
		return rt.ToValue("")
	})
	set("getName", func(goja.FunctionCall) goja.Value { return rt.ToValue("") })

	set("getHeader", func(call goja.FunctionCall) goja.Value {
		if c.req == nil {
			return goja.Undefined()
		}
		if v, ok := header(c.req.Headers, call.Argument(0).String()); ok {
			return rt.ToValue(v)
		}
		return goja.Undefined()
	})
	set("getHeaders", func(goja.FunctionCall) goja.Value {
		if c.req == nil {
			return rt.NewObject()
		}
		return rt.ToValue(c.req.Headers)
	})
	set("setHeader", func(call goja.FunctionCall) goja.Value {
		if c.req != nil {
			if c.req.Headers == nil {
				c.req.Headers = map[string]string{}
			}
			c.req.Headers[call.Argument(0).String()] = call.Argument(1).String()
		}
		return goja.Undefined()
	})
	set("deleteHeader", func(call goja.FunctionCall) goja.Value {
		if c.req != nil {
			delHeader(c.req.Headers, call.Argument(0).String())
		}
		return goja.Undefined()
	})
	_ = rt.Set("req", obj)
}

// publishResponse builds res: properties as plain fields, Bruno's methods beside
// them. As in Bruno, res.body is the parsed JSON when the body is JSON and the
// text otherwise; res.getBody() returns the same.
func (c *Context) publishResponse() {
	rt := c.s.Runtime()
	obj := rt.NewObject()
	if c.res == nil {
		_ = rt.Set("res", obj)
		return
	}
	r := c.res
	_ = obj.Set("status", r.Status)
	_ = obj.Set("statusText", r.StatusText)
	_ = obj.Set("headers", rt.ToValue(r.Headers))
	_ = obj.Set("body", bodyValue(rt, r.Body))
	_ = obj.Set("url", r.URL)
	_ = obj.Set("responseTime", r.TimeMS)
	_ = obj.Set("getStatus", func(goja.FunctionCall) goja.Value { return rt.ToValue(r.Status) })
	_ = obj.Set("getStatusText", func(goja.FunctionCall) goja.Value { return rt.ToValue(r.StatusText) })
	_ = obj.Set("getUrl", func(goja.FunctionCall) goja.Value { return rt.ToValue(r.URL) })
	_ = obj.Set("getResponseTime", func(goja.FunctionCall) goja.Value { return rt.ToValue(r.TimeMS) })
	_ = obj.Set("getHeader", func(call goja.FunctionCall) goja.Value {
		if v, ok := header(r.Headers, call.Argument(0).String()); ok {
			return rt.ToValue(v)
		}
		return goja.Undefined()
	})
	_ = obj.Set("getHeaders", func(goja.FunctionCall) goja.Value { return rt.ToValue(r.Headers) })
	_ = obj.Set("getBody", func(goja.FunctionCall) goja.Value { return bodyValue(rt, r.Body) })
	_ = obj.Set("getSize", func(goja.FunctionCall) goja.Value {
		size := len(r.Body)
		for k, v := range r.Headers {
			size += len(k) + len(v)
		}
		return rt.ToValue(map[string]int{"body": len(r.Body), "headers": size - len(r.Body), "total": size})
	})
	_ = obj.Set("json", func(goja.FunctionCall) goja.Value {
		var parsed any
		if err := json.Unmarshal(r.Body, &parsed); err == nil {
			return rt.ToValue(parsed)
		}
		return goja.Undefined()
	})
	_ = rt.Set("res", obj)
}

// publishBru installs the bru object: variables a run carries from one request
// to the next, the environment name, and the process environment.
func (c *Context) publishBru() {
	rt := c.s.Runtime()
	obj := rt.NewObject()
	_ = obj.Set("setVar", func(call goja.FunctionCall) goja.Value {
		c.vars[call.Argument(0).String()] = call.Argument(1).Export()
		return goja.Undefined()
	})
	_ = obj.Set("getVar", func(call goja.FunctionCall) goja.Value {
		if v, ok := c.vars[call.Argument(0).String()]; ok {
			return rt.ToValue(v)
		}
		return goja.Undefined()
	})
	_ = obj.Set("hasVar", func(call goja.FunctionCall) goja.Value {
		_, ok := c.vars[call.Argument(0).String()]
		return rt.ToValue(ok)
	})
	_ = obj.Set("deleteVar", func(call goja.FunctionCall) goja.Value {
		delete(c.vars, call.Argument(0).String())
		return goja.Undefined()
	})
	_ = obj.Set("getAllVars", func(goja.FunctionCall) goja.Value { return rt.ToValue(c.vars) })
	_ = obj.Set("getEnvName", func(goja.FunctionCall) goja.Value { return rt.ToValue(c.env) })
	_ = obj.Set("getProcessEnv", func(call goja.FunctionCall) goja.Value {
		if v, ok := os.LookupEnv(call.Argument(0).String()); ok {
			return rt.ToValue(v)
		}
		return goja.Undefined()
	})
	_ = obj.Set("interpolate", func(call goja.FunctionCall) goja.Value {
		s := call.Argument(0).String()
		for k, v := range c.vars {
			s = strings.ReplaceAll(s, "{{"+k+"}}", fmt.Sprint(v))
		}
		for k := range c.extra {
			s = strings.ReplaceAll(s, "{{"+k+"}}", c.extra[k])
		}
		return rt.ToValue(s)
	})
	// The runner object: enough for a collection that stops or skips itself,
	// which real Bruno files do (ping.bru in Bruno's own test collection calls
	// stopExecution in a pre-request script).
	runner := rt.NewObject()
	_ = runner.Set("stopExecution", func(goja.FunctionCall) goja.Value { c.stopped = true; return goja.Undefined() })
	_ = runner.Set("skipRequest", func(goja.FunctionCall) goja.Value { c.skipped = true; return goja.Undefined() })
	_ = runner.Set("setNextRequest", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) > 0 {
			c.next = call.Arguments[0].String()
		}
		return goja.Undefined()
	})
	_ = rt.Set("bru", obj)
	_ = obj.Set("runner", runner)
}

// Publish installs req, res and bru together. The runner calls it after a
// response arrives and before tests run.
func (c *Context) Publish() {
	c.n++
	c.publishRequest()
	c.publishResponse()
	c.publishBru()
}

// header looks a header up case-insensitively, as HTTP does.
func header(h map[string]string, name string) (string, bool) {
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v, true
		}
	}
	return "", false
}

func delHeader(h map[string]string, name string) {
	for k := range h {
		if strings.EqualFold(k, name) {
			delete(h, k)
		}
	}
}

// StopRequested reports whether a script asked the run to stop. The runner reads
// it after pre-request and after post-response.
func (c *Context) StopRequested() bool { return c.stopped }

// SkipRequested reports whether a pre-request script asked for this request not
// to be sent.
func (c *Context) SkipRequested() bool { return c.skipped }

// NextRequest is the name a script handed to setNextRequest, if any.
func (c *Context) NextRequest() (string, bool) { return c.next, c.next != "" }

// ClearControl resets what a script asked of the runner. It is cleared between
// requests so one request's setNextRequest does not repeat forever.
func (c *Context) ClearControl() {
	c.skipped = false
	c.next = ""
}

// SortedVars is a helper for reports: variable names in a stable order.
func (c *Context) SortedVars() []string {
	names := make([]string, 0, len(c.vars))
	for k := range c.vars {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// formDataOf reads what require("form-data") builds. The module marks its
// object and keeps the parts in __fields, so the host can turn it into bytes
// without a stream in the script.
func formDataOf(v goja.Value) (*Multipart, bool) {
	obj, ok := v.(*goja.Object)
	if !ok {
		return nil, false
	}
	marker := obj.Get("__kuhlForm")
	if marker == nil || !marker.ToBoolean() {
		return nil, false
	}
	list, ok := obj.Get("__fields").(*goja.Object)
	if !ok {
		return nil, false
	}
	n := int(list.Get("length").ToInteger())
	if n == 0 {
		return nil, false
	}
	form := &Multipart{}
	for i := 0; i < n; i++ {
		item, ok := list.Get(strconv.Itoa(i)).(*goja.Object)
		if !ok {
			continue
		}
		form.Fields = append(form.Fields, MultipartField{
			Name:  item.Get("name").String(),
			Value: item.Get("value").String(),
			File:  item.Get("file").ToBoolean(),
		})
	}
	return form, len(form.Fields) > 0
}

// bodyValue is the response body as a script sees it: parsed JSON, else the text.
func bodyValue(rt *goja.Runtime, body []byte) goja.Value {
	var parsed any
	if err := json.Unmarshal(body, &parsed); err == nil {
		return rt.ToValue(parsed)
	}
	return rt.ToValue(string(body))
}
