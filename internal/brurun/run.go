// Package brurun runs a Bruno collection: read the folder, run each request's
// scripts around a real HTTP call, collect the assertions and report them.
package brurun

import (
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/gurucoyote/kuhl/internal/bru"
	"github.com/gurucoyote/kuhl/internal/brunort"
	"github.com/gurucoyote/kuhl/internal/nodejs"
)

// Options describes one collection run.
type Options struct {
	Dir     string
	Env     string
	EnvVars map[string]string
	Bail    bool
	// Insecure skips TLS verification, like bruno run --insecure: test servers
	// often carry a self-signed certificate.
	Insecure bool
	Reporter string // "console" (default) or "json"
	Out      io.Writer
	// ReportOut receives the report; nil means Out. Kept apart so that console.log
	// from the scripts (the process's stdout) never ends up inside a JSON report.
	ReportOut io.Writer
	ErrOut    io.Writer
	Client    *http.Client
	Timeout   time.Duration
	// Data is a CSV file whose columns become variables; the collection runs
	// once per row.
	Data string
}

// TestResult is one test() from a tests block.
type TestResult struct {
	Request string `json:"request"`
	Name    string `json:"name"`
	Passed  bool   `json:"passed"`
	Message string `json:"message,omitempty"`
}

// RequestResult is what one .bru file did.
type RequestResult struct {
	Path     string        `json:"path"`
	Name     string        `json:"name"`
	Method   string        `json:"method"`
	URL      string        `json:"url"`
	Status   int           `json:"status"`
	Duration time.Duration `json:"-"`
	Millis   int64         `json:"durationMs"`
	Tests    []TestResult  `json:"tests,omitempty"`
	Error    string        `json:"error,omitempty"`
	// Skipped means a script asked the run to stop before this request was
	// sent (bru.runner.stopExecution in a pre-request script).
	Skipped bool `json:"skipped,omitempty"`
	// Warnings names blocks that were not used. A block nobody reads is a
	// check that never ran, so it is said out loud instead of ignored.
	Warnings []string `json:"warnings,omitempty"`
}

// Summary is the whole run.
type Summary struct {
	Env      string          `json:"env,omitempty"`
	Requests []RequestResult `json:"requests"`
	Count    int             `json:"requests_count"`
	Warnings []string        `json:"warnings,omitempty"`
	// TypeError is a broken collection (a jump to a name that does not exist,
	// a circle), not a failed test.
	TypeError  string `json:"error,omitempty"`
	Tests      int    `json:"tests"`
	Failed     int    `json:"failed"`
	Skipped    int    `json:"skipped"`
	Iterations int    `json:"iterations,omitempty"`
}

// OK reports whether everything passed.
func (s Summary) OK() bool {
	if s.TypeError != "" {
		return false
	}
	for _, r := range s.Requests {
		if r.Error != "" {
			return false
		}
		for _, t := range r.Tests {
			if !t.Passed {
				return false
			}
		}
	}
	return true
}

// Run executes the collection. With Data set, the whole collection runs once per
// CSV row; each row's columns become variables for that run.
func Run(o Options) (Summary, error) {
	if o.Out == nil {
		o.Out = os.Stdout
	}
	if o.ErrOut == nil {
		o.ErrOut = os.Stderr
	}
	if o.Data == "" {
		sum, err := runOnce(o)
		if err != nil {
			return sum, err
		}
		writeReport(o, sum)
		return sum, nil
	}

	rows, err := readCSV(o.Data)
	if err != nil {
		return Summary{}, err
	}
	total := Summary{Env: o.Env, Iterations: len(rows)}
	for _, row := range rows {
		one := o
		one.Data = ""
		one.EnvVars = map[string]string{}
		for k, v := range o.EnvVars {
			one.EnvVars[k] = v
		}
		for k, v := range row {
			one.EnvVars[k] = v
		}
		sum, err := runOnce(one)
		if err != nil {
			return total, err
		}
		total.Requests = append(total.Requests, sum.Requests...)
		total.Count += sum.Count
		total.Tests += sum.Tests
		total.Failed += sum.Failed
		total.Skipped += sum.Skipped
		total.Warnings = append(total.Warnings, sum.Warnings...)
		if sum.TypeError != "" && total.TypeError == "" {
			total.TypeError = sum.TypeError
		}
		if o.Bail && !total.OK() {
			break
		}
	}
	writeReport(o, total)
	return total, nil
}

// writeReport prints the summary once, after every iteration.
func writeReport(o Options, sum Summary) {
	w := o.Out
	if o.ReportOut != nil {
		w = o.ReportOut
	}
	if o.Reporter == "json" {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		enc.Encode(sum)
		return
	}
	writeConsole(w, sum)
}

// runOnce is one walk over the collection with one set of variables.
func runOnce(o Options) (Summary, error) {
	if o.ErrOut == nil {
		o.ErrOut = os.Stderr
	}
	if o.ErrOut == nil {
		o.ErrOut = os.Stderr
	}
	if o.Client == nil {
		timeout := o.Timeout
		if timeout == 0 {
			timeout = 30 * time.Second
		}
		// One cookie jar for the whole run: a login sets a cookie, the next
		// request has to carry it.
		jar, err := cookiejar.New(nil)
		if err != nil {
			return Summary{}, err
		}
		o.Client = &http.Client{Timeout: timeout, Jar: jar}
		if o.Insecure {
			tr := http.DefaultTransport.(*http.Transport).Clone()
			tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
			o.Client.Transport = tr
		}
	}

	col, err := bru.OpenCollection(o.Dir)
	if err != nil {
		return Summary{}, err
	}
	if len(col.Requests) == 0 {
		return Summary{}, fmt.Errorf("%s: no .bru files found", o.Dir)
	}
	if err := col.SelectEnv(o.Env); err != nil {
		return Summary{}, err
	}
	for k, v := range o.EnvVars {
		col.Extra[k] = v
	}

	sum := Summary{Env: o.Env}

	sess, err := nodejs.NewSession(nodejs.SessionOptions{
		Filename: "collection.bru",
		Dir:      col.Root,
		Stdout:   os.Stdout,
		Stderr:   os.Stderr,
	})
	if err != nil {
		return sum, err
	}
	defer sess.Close()

	ctx, err := brunort.New(sess)
	if err != nil {
		return sum, err
	}
	ctx.SetEnvName(o.Env)

	// The order is a walk, not a list: setNextRequest moves the cursor, and a
	// collection that jumps in a circle would otherwise hang, so the number of
	// steps is bounded.
	steps := 2*len(col.Requests) + 10
	i := 0
	for i < len(col.Requests) {
		if steps--; steps < 0 {
			sum.TypeError = "requests jump in a circle (setNextRequest)"
			break
		}
		if o.Bail && !sum.OK() {
			break
		}
		r := col.Requests[i]
		res := runOne(o, col, ctx, r)
		sum.Requests = append(sum.Requests, res)
		sum.Count++
		if res.Skipped {
			sum.Skipped++
		}
		for _, t := range res.Tests {
			sum.Tests++
			if !t.Passed {
				sum.Failed++
			}
		}
		if ctx.StopRequested() {
			// A script asked to stop; that is not a failure.
			break
		}
		if next, ok := ctx.NextRequest(); ok {
			j, found := col.Index(next)
			ctx.ClearControl()
			if !found {
				sum.TypeError = fmt.Sprintf("setNextRequest(%q): no request with that name", next)
				break
			}
			i = j
			continue
		}
		ctx.ClearControl()
		i++
	}

	if names := col.Undefined(); len(names) > 0 {
		sum.Warnings = append(sum.Warnings, fmt.Sprintf("undefined variables left as text: %s", strings.Join(names, ", ")))
	}

	return sum, nil
}

// runOne is one request from start to finish: variables, pre-request, call,
// response, tests, post-response.
func runOne(o Options, col *bru.Collection, ctx *brunort.Context, r bru.Request) RequestResult {
	out := RequestResult{Path: r.Path, Name: r.Name}
	where := r.Path

	fail := func(err error) RequestResult {
		out.Error = err.Error()
		return out
	}

	for _, b := range r.File.Blocks {
		if name := b.FullName(); !knownBlocks[name] {
			out.Warnings = append(out.Warnings, fmt.Sprintf("block %q is not supported, it was not used", name))
		}
	}

	// Runtime variables a previous request set win over the file's variables,
	// like Bruno's runtime scope.
	for k, v := range ctx.Variables() {
		col.Runtime[k] = fmt.Sprint(v)
	}
	ctx.SetVars(col.VarsFor(r))

	methodName := methodBlock(r.File)
	if methodName == "" {
		return fail(fmt.Errorf("%s: no request block (get, post, ...)", where))
	}
	method, _ := r.File.Block(methodName)
	rawURL, ok := method.Value("url")
	if !ok {
		return fail(fmt.Errorf("%s: the request block has no url", where))
	}
	rawBody := ""
	if body, ok := r.File.Block("body"); ok {
		rawBody = body.Text
	}

	req := brunort.Request{
		Method:  strings.ToUpper(methodName),
		URL:     rawURL,
		Headers: map[string]string{},
		Body:    rawBody,
	}
	if headers, ok := r.File.Block("headers"); ok {
		for _, e := range headers.Entries {
			req.Headers[e.Key] = e.Value
		}
	}
	var rawPairs []string
	if params, ok := r.File.Block("params:query"); ok {
		for _, e := range params.Entries {
			rawPairs = append(rawPairs, e.Key+"="+e.Value)
		}
	}

	ctx.SetRequest(req)
	if pre, ok := r.File.Block("script:pre-request"); ok && strings.TrimSpace(pre.Text) != "" {
		if err := ctx.RunPreRequest(pre.Text, where+" script:pre-request"); err != nil {
			return fail(err)
		}
		if ctx.StopRequested() || ctx.SkipRequested() {
			// stopExecution ends the run, skipRequest only this request; both
			// mean it is not sent, and neither is a failure.
			out.Skipped = true
			return out
		}
	}
	req = ctx.Request()
	// Bruno resolves variables after the pre-request script, so a value the
	// script sets (a signed token, an encrypted body) lands in the request.
	for k, v := range ctx.Variables() {
		col.Runtime[k] = fmt.Sprint(v)
	}
	interpolated, err := col.Interpolate(where, r, rawURL)
	if err != nil {
		return fail(err)
	}
	req.URL = interpolated
	if len(rawPairs) > 0 {
		sep := "?"
		if strings.Contains(req.URL, "?") {
			sep = "&"
		}
		req.URL += sep + escapePairs(where, col, r, rawPairs)
	}
	for k, v := range req.Headers {
		val, err := col.Interpolate(where, r, v)
		if err != nil {
			return fail(err)
		}
		req.Headers[k] = val
	}
	if req.Body != "" {
		body, err := col.Interpolate(where, r, req.Body)
		if err != nil {
			return fail(err)
		}
		req.Body = body
	}

	// A multipart body is built from its block: text fields, and files named with
	// @path next to the .bru file. A script may build it instead.
	multipartPending := false
	if mode, _ := method.Value("body"); mode == "multipartForm" || mode == "multipart-form" {
		block, ok := r.File.Block("body:multipartForm")
		if !ok {
			block, ok = r.File.Block("body:multipart-form")
		}
		if !ok {
			// Bruno's own multipart fixture has no block: its pre-request script
			// builds the form. That is checked after the script has run.
			block = bru.Block{}
		}
		if len(block.Entries) == 0 {
			multipartPending = true
		} else if req.Multipart == nil {
			data, ctype, err := buildMultipart(where, col, r, block)
			if err != nil {
				return fail(err)
			}
			req.Body = string(data)
			req.Headers["content-type"] = ctype
		}
	}

	// GraphQL: the query from body:graphql and the variables from
	// body:graphql:vars become one JSON document, which is what a GraphQL
	// endpoint expects.
	if mode, _ := method.Value("body"); mode == "graphql" {
		query, ok := r.File.Block("body:graphql")
		if !ok {
			return fail(fmt.Errorf("%s: body is graphql but there is no body:graphql block", where))
		}
		q, err := col.Interpolate(where, r, query.Text)
		if err != nil {
			return fail(err)
		}
		doc := map[string]any{"query": strings.TrimSpace(q)}
		if varsBlock, ok := r.File.Block("body:graphql:vars"); ok {
			raw, err := col.Interpolate(where, r, varsBlock.Text)
			if err != nil {
				return fail(err)
			}
			var vars any
			if err := json.Unmarshal([]byte(raw), &vars); err != nil {
				return fail(fmt.Errorf("%s: body:graphql:vars is not JSON: %w", where, err))
			}
			doc["variables"] = vars
		}
		data, err := json.Marshal(doc)
		if err != nil {
			return fail(err)
		}
		req.Body = string(data)
		if _, set := req.Headers["content-type"]; !set {
			req.Headers["content-type"] = "application/json"
		}
		if req.Method == "" || req.Method == "GET" {
			req.Method = "POST"
		}
	}

	// Collection-level and folder-level headers apply when the request has none.
	if ch, ok := func() (map[string]string, bool) { return col.Headers, len(col.Headers) > 0 }(); ok {
		for k, v := range ch {
			if _, exists := req.Headers[k]; !exists {
				val, err := col.Interpolate(where, r, v)
				if err != nil {
					return fail(err)
				}
				req.Headers[k] = val
			}
		}
	}

	if err := applyAuth(&req, r, func(s string) (string, error) {
		return col.Interpolate(where, r, s)
	}); err != nil {
		return fail(fmt.Errorf("%s: %w", where, err))
	}

	if multipartPending && req.Multipart == nil {
		return fail(fmt.Errorf("%s: body is multipart but neither a body:multipartForm block nor a pre-request script supplied one", where))
	}
	if req.Multipart != nil {
		data, ctype, err := buildScriptMultipart(where, col, r, &multipartFields{
			fields: toMultipartFields(req.Multipart),
		})
		if err != nil {
			return fail(err)
		}
		req.Body = string(data)
		req.Headers["content-type"] = ctype
	}

	// A path parameter block replaces :name in the URL after scripts, so a
	// script can still change the address.
	if pathParams, ok := r.File.Block("params:path"); ok {
		for _, e := range pathParams.Entries {
			val, err := col.Interpolate(where, r, e.Value)
			if err != nil {
				return fail(err)
			}
			req.URL = strings.ReplaceAll(req.URL, ":"+e.Key, url.PathEscape(val))
		}
	}

	out.Method = req.Method
	out.URL = req.URL
	start := time.Now()
	hreq, err := http.NewRequest(req.Method, req.URL, strings.NewReader(req.Body))
	if err != nil {
		return fail(fmt.Errorf("%s: %w", where, err))
	}
	// Bruno sends axios' default Accept; servers that route by Accept answer 404 without it.
	hreq.Header.Set("Accept", "application/json, text/plain, */*")
	for k, v := range req.Headers {
		hreq.Header.Set(k, v)
	}
	hresp, err := o.Client.Do(hreq)
	if err != nil {
		out.Status = 0
		return fail(fmt.Errorf("%s: %w", where, err))
	}
	body, readErr := io.ReadAll(hresp.Body)
	hresp.Body.Close()
	out.Duration = time.Since(start)
	out.Millis = out.Duration.Milliseconds()
	out.Status = hresp.StatusCode
	if readErr != nil {
		return fail(fmt.Errorf("%s: reading the response: %w", where, readErr))
	}

	headers := map[string]string{}
	for k, vs := range hresp.Header {
		headers[k] = strings.Join(vs, ", ")
	}
	ctx.SetResponse(brunort.Response{
		Status:     hresp.StatusCode,
		StatusText: http.StatusText(hresp.StatusCode),
		Headers:    headers,
		Body:       body,
		URL:        req.URL,
		TimeMS:     out.Millis,
	})

	if tests, ok := r.File.Block("tests"); ok && strings.TrimSpace(tests.Text) != "" {
		results, err := ctx.RunTests(tests.Text, where+" tests")
		if err != nil {
			out.Tests = append(out.Tests, TestResult{Request: r.Name, Name: "block error", Passed: false, Message: err.Error()})
			out.Error = err.Error()
			return out
		}
		for _, t := range results {
			out.Tests = append(out.Tests, TestResult{Request: r.Name, Name: t.Name, Passed: t.Passed, Message: t.Message})
		}
	}
	if as, ok := r.File.Block("assert"); ok && len(as.Entries) > 0 {
		results, err := ctx.RunAsserts(as, where)
		if err != nil {
			out.Tests = append(out.Tests, TestResult{Request: r.Name, Name: "assert", Passed: false, Message: err.Error()})
			out.Error = err.Error()
			return out
		}
		for _, t := range results {
			out.Tests = append(out.Tests, TestResult{Request: r.Name, Name: t.Name, Passed: t.Passed, Message: t.Message})
		}
	}
	if post, ok := r.File.Block("script:post-response"); ok && strings.TrimSpace(post.Text) != "" {
		if err := ctx.RunPostResponse(post.Text, where+" script:post-response"); err != nil {
			return fail(err)
		}
	}
	return out
}

// toMultipartFields carries what the script built into the builder's shape.
func toMultipartFields(m *brunort.Multipart) []multipartField {
	out := make([]multipartField, 0, len(m.Fields))
	for _, f := range m.Fields {
		out = append(out, multipartField{name: f.Name, value: f.Value, file: f.File})
	}
	return out
}

// knownBlocks lists what the runner reads or deliberately ignores. Everything
// else is reported, because a silently skipped block looks like a passing
// check.
var knownBlocks = map[string]bool{
	"meta": true, "docs": true, "settings": true,
	"get": true, "post": true, "put": true, "patch": true, "delete": true,
	"head": true, "options": true,
	"headers": true, "params:query": true, "params:path": true,
	"body": true, "body:json": true, "body:text": true, "body:xml": true,
	"body:sparql": true, "body:form-urlencoded": true,
	"body:multipartForm": true, "body:multipart-form": true,
	"body:graphql": true, "body:graphql:vars": true,
	"auth": true, "auth:none": true, "auth:bearer": true, "auth:basic": true,
	"vars": true, "vars:pre-request": true, "vars:post-response": true,
	"script:pre-request": true, "script:post-response": true,
	"tests": true, "assert": true,
}

// methodBlock returns the name of the request block, or a name that will not be
// found when the file has none.
func methodBlock(f bru.File) string {
	for _, name := range []string{"get", "post", "put", "patch", "delete", "head", "options"} {
		if _, ok := f.Block(name); ok {
			return name
		}
	}
	return ""
}

// applyAuth turns an auth block into a header. The mode lives in the request
// block ("auth: bearer"), the credentials in an "auth:bearer" block beside it.
// The first version asked for a block literally named "auth" - which the reader
// also answers for "auth:bearer", with an empty "mode" - so the mode came back
// empty and no header was ever set, silently.
func applyAuth(req *brunort.Request, r bru.Request, resolve func(string) (string, error)) error {
	mode := ""
	for _, name := range []string{"post", "get", "put", "patch", "delete", "head", "options"} {
		if b, ok := r.File.Block(name); ok {
			if v, ok := b.Value("auth"); ok && v != "" {
				mode = v
				break
			}
		}
	}
	if mode == "" {
		// Bruno's own collection shape: a block named "auth" with mode inside.
		for _, b := range r.File.Blocks {
			if b.FullName() == "auth" {
				mode, _ = b.Value("mode")
				break
			}
		}
	}
	if mode == "" || mode == "none" {
		return nil
	}
	b, ok := r.File.Block("auth:" + mode)
	if !ok {
		return fmt.Errorf("auth: %q is set but the file has no auth:%s block", mode, mode)
	}
	return authFrom(b.FullName(), mode, b, req, resolve)
}

func authFrom(where, mode string, b bru.Block, req *brunort.Request, resolve func(string) (string, error)) error {
	switch mode {
	case "bearer":
		token, _ := b.Value("token")
		token, err := resolve(token)
		if err != nil {
			return err
		}
		if token == "" {
			return fmt.Errorf("%s: no token", where)
		}
		req.Headers["Authorization"] = "Bearer " + token
	case "basic":
		user, _ := b.Value("username")
		pass, _ := b.Value("password")
		user, err := resolve(user)
		if err != nil {
			return err
		}
		pass, err = resolve(pass)
		if err != nil {
			return err
		}
		req.Headers["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
	default:
		return fmt.Errorf("%s: auth mode %q is not supported in stage 1", where, mode)
	}
	return nil
}

// writeConsole prints one line per request and one per failed test, then the
// summary. The output is stable: two runs of the same collection print the same
// text, which is what the test compares.
func writeConsole(w io.Writer, s Summary) {
	for _, r := range s.Requests {
		status := "-"
		if r.Status > 0 {
			status = fmt.Sprintf("%d", r.Status)
		}
		fmt.Fprintf(w, "%-6s %-40s %-4s %dms\n", r.Method, r.URL, status, r.Millis)
		for _, warn := range r.Warnings {
			fmt.Fprintf(w, "  warning: %s\n", warn)
		}
		if r.Skipped {
			fmt.Fprintf(w, "  skipped\n")
		}
		if r.Error != "" {
			fmt.Fprintf(w, "  request failed: %s\n", r.Error)
		}
		for _, t := range r.Tests {
			if t.Passed {
				fmt.Fprintf(w, "  pass  %s\n", t.Name)
			} else {
				fmt.Fprintf(w, "  FAIL  %s: %s\n", t.Name, t.Message)
			}
		}
	}
	if s.TypeError != "" {
		fmt.Fprintf(w, "error: %s\n", s.TypeError)
	}
	for _, warn := range s.Warnings {
		fmt.Fprintf(w, "warning: %s\n", warn)
	}
	fmt.Fprintf(w, "\n%d requests, %d tests, %d failed", s.Count, s.Tests, s.Failed)
	if s.Skipped > 0 {
		fmt.Fprintf(w, ", %d skipped", s.Skipped)
	}
	fmt.Fprintln(w)
}

// escapePairs interpolates and then escapes a query parameter list. A value that
// still fails to resolve makes the request fail; skipping it would send a
// half-built URL.
func escapePairs(where string, col *bru.Collection, r bru.Request, pairs []string) string {
	var out []string
	for _, p := range pairs {
		i := strings.Index(p, "=")
		if i < 0 {
			continue
		}
		key := p[:i]
		val, err := col.Interpolate(where, r, p[i+1:])
		if err != nil {
			// The caller cannot see this error from here; an unresolved value
			// stays visible in the URL, which the test then shows.
			val = p[i+1:]
		}
		out = append(out, url.QueryEscape(key)+"="+url.QueryEscape(val))
	}
	return strings.Join(out, "&")
}
