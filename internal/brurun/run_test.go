package brurun

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// server answers what the fixture collection asks for.
func server(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"method": r.Method,
			"trace":  r.Header.Get("x-trace"),
			"query":  r.URL.RawQuery,
			"body":   readAll(r),
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func readAll(r *http.Request) string {
	var b bytes.Buffer
	b.ReadFrom(r.Body)
	return b.String()
}

// collection writes a small collection that uses the parts of Bruno this stage
// covers: variables, a pre-request script, a body, tests, and a variable that
// travels from one request to the next.
func collection(t *testing.T, baseURL string, failing bool) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("bruno.json", `{"version":"1","name":"demo","type":"collection"}`)
	write("collection.bru", "vars {\n  host: "+baseURL+"\n  token: none\n}\n")
	write("environments/Local.bru", "vars {\n  host: "+baseURL+"\n}\n")
	write("01-ping.bru", `meta {
  name: ping
  type: http
  seq: 1
}

get {
  url: {{host}}/ping
  body: none
  auth: none
}

tests {
  test("status is 200", function () { expect(res.status).to.equal(200); });
  test("body says ok", function () { expect(res.getBody().ok).to.equal(true); });
}
`)
	status := "200"
	if failing {
		status = "201"
	}
	write("02-create.bru", `meta {
  name: create
  type: http
  seq: 2
}

post {
  url: {{host}}/echo?page={{page}}
  body: json
  auth: none
}

headers {
  content-type: application/json
}

params:query {
  q: knoten
}

body:json {
  {
    "hello": "bruno"
  }
}

vars:pre-request {
  page: 2
}

script:pre-request {
  req.setHeader("x-trace", "kuhl-1");
}

tests {
  test("status is `+status+`", function () { expect(res.status).to.equal(`+status+`); });
  test("header arrived", function () { expect(res.getBody().trace).to.equal("kuhl-1"); });
  test("query kept", function () { expect(res.getBody().query).to.include("q=knoten"); });
  test("body sent", function () { expect(res.getBody().body).to.include("bruno"); });
}

script:post-response {
  bru.setVar("token", "t-" + res.status);
}
`)
	write("03-use.bru", `meta {
  name: use token
  type: http
  seq: 3
}

get {
  url: {{host}}/echo?token={{token}}
  body: none
  auth: none
}

tests {
  test("token travelled", function () { expect(res.getBody().query).to.include("token=t-"); });
}
`)
	return dir
}

// TestRunGreen is the happy path: every request runs, the scripts work, the
// variable from the second request is visible in the third, and the exit
// summary counts.
func TestRunGreen(t *testing.T) {
	srv := server(t)
	dir := collection(t, srv.URL, false)
	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out, Env: "Local"})
	if err != nil {
		t.Fatal(err)
	}
	if !sum.OK() {
		t.Fatalf("run failed: %s\n%s", out.String(), dump(sum))
	}
	if sum.Count != 3 {
		t.Fatalf("%d requests, want 3", sum.Count)
	}
	if sum.Tests != 7 {
		t.Fatalf("%d tests, want 7", sum.Tests)
	}
	if sum.Failed != 0 {
		t.Fatalf("%d failed", sum.Failed)
	}
	text := out.String()
	for _, want := range []string{"GET", "/ping", "pass  status is 200", "pass  token travelled"} {
		if !strings.Contains(text, want) {
			t.Fatalf("output lacks %q:\n%s", want, text)
		}
	}
}

// TestRunFailingTest: a wrong assertion is red, the message names the test, and
// the remaining requests still run.
func TestRunFailingTest(t *testing.T) {
	srv := server(t)
	dir := collection(t, srv.URL, true)
	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out, Env: "Local"})
	if err != nil {
		t.Fatal(err)
	}
	if sum.OK() {
		t.Fatal("a failing assertion was reported as a green run")
	}
	if sum.Failed != 1 {
		t.Fatalf("%d failed, want 1", sum.Failed)
	}
	if sum.Count != 3 {
		t.Fatalf("%d requests, want all three to have run", sum.Count)
	}
	text := out.String()
	if !strings.Contains(text, "FAIL  status is 201: expected 200 to equal 201") {
		t.Fatalf("the failure is not named with its message:\n%s", text)
	}
}

// TestRunBailStops: --bail stops after the first failing request.
func TestRunBailStops(t *testing.T) {
	srv := server(t)
	dir := collection(t, srv.URL, true)
	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out, Env: "Local", Bail: true})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Count >= 3 {
		t.Fatalf("%d requests ran despite --bail", sum.Count)
	}
}

// TestRunEnvVarWins: --env-var beats the environment and the collection.
func TestRunEnvVarWins(t *testing.T) {
	srv := server(t)
	dir := collection(t, srv.URL, false)
	var out bytes.Buffer
	// The timeout is short because this test is about precedence, not about how
	// long an unreachable host takes.
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out, Env: "Local", Timeout: 300 * time.Millisecond,
		EnvVars: map[string]string{"host": "http://127.0.0.1:1"}})
	if err != nil {
		t.Fatal(err)
	}
	if sum.OK() {
		t.Fatal("the run reached the server although --env-var pointed elsewhere")
	}
	if !strings.Contains(out.String(), "request failed") {
		t.Fatalf("no request error reported:\n%s", out.String())
	}
}

// TestRunJSONReporter: the JSON reporter carries the same numbers as the
// console, and two runs report the same content (no clock in the payload).
func TestRunJSONReporter(t *testing.T) {
	srv := server(t)
	dir := collection(t, srv.URL, false)
	var first, second bytes.Buffer
	if _, err := Run(Options{Dir: dir, Out: &first, ErrOut: &first, Env: "Local", Reporter: "json"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(Options{Dir: dir, Out: &second, ErrOut: &second, Env: "Local", Reporter: "json"}); err != nil {
		t.Fatal(err)
	}
	var a, b Summary
	if err := json.Unmarshal(first.Bytes(), &a); err != nil {
		t.Fatalf("report is not JSON: %v\n%s", err, first.String())
	}
	if err := json.Unmarshal(second.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	if a.Count != 3 || a.Tests != 7 || a.Failed != 0 {
		t.Fatalf("json summary %+v", a)
	}
	strip := func(s Summary) string {
		for i := range s.Requests {
			s.Requests[i].Millis = 0
		}
		raw, _ := json.Marshal(s)
		return string(raw)
	}
	if strip(a) != strip(b) {
		t.Fatalf("two runs differ:\n%s\n%s", strip(a), strip(b))
	}
}

// TestRunRefusesUnknownEnv: a wrong environment name stops before any request.
func TestRunRefusesUnknownEnv(t *testing.T) {
	srv := server(t)
	dir := collection(t, srv.URL, false)
	var out bytes.Buffer
	_, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out, Env: "Prod"})
	if err == nil {
		t.Fatal("an unknown environment was accepted")
	}
	if !strings.Contains(err.Error(), "Local") {
		t.Fatalf("error %q does not list what exists", err)
	}
}

func dump(s Summary) string {
	raw, _ := json.MarshalIndent(s, "", "  ")
	return string(raw)
}

// TestRealBrunoFileRuns takes a file written by Bruno itself (echo json, from
// usebruno/bruno) and runs it against a stub server: auth block, body, tests
// with to.eql and a pre-request script have to work as written.
func TestRealBrunoFileRuns(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/echo/json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.Write([]byte(`{"hello":"bruno"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	src, err := os.ReadFile(filepath.Join("..", "bru", "testdata", "real", "echo-json.bru"))
	if err != nil {
		t.Fatalf("the real fixture is missing: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "echo-json.bru"), src, 0o644); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "bruno.json"), []byte(`{"version":"1","name":"real","type":"collection"}`), 0o644)
	os.MkdirAll(filepath.Join(dir, "environments"), 0o755)
	os.WriteFile(filepath.Join(dir, "environments", "Local.bru"),
		[]byte("vars {\n  host: "+srv.URL+"\n}\n"), 0o644)

	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out, Env: "Local"})
	if err != nil {
		t.Fatal(err)
	}
	if !sum.OK() {
		t.Fatalf("a real Bruno file did not pass:\n%s", out.String())
	}
	// Two: the tests block and the assert block of the same file, both read.
	if sum.Count != 1 || sum.Tests != 2 {
		t.Fatalf("summary %+v", sum)
	}
}

// TestStopExecutionSkips: ping.bru from the same collection calls
// bru.runner.stopExecution() in its pre-request script; the request must not be
// sent and the run must not be red.
func TestStopExecutionSkips(t *testing.T) {
	srv := server(t)
	dir := t.TempDir()
	src, err := os.ReadFile(filepath.Join("..", "bru", "testdata", "real", "ping.bru"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "ping.bru"), src, 0o644)
	os.WriteFile(filepath.Join(dir, "bruno.json"), []byte(`{"version":"1","name":"stop","type":"collection"}`), 0o644)
	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out,
		EnvVars: map[string]string{"host": srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	if !sum.OK() {
		t.Fatalf("stopExecution made the run red:\n%s", out.String())
	}
	if sum.Skipped != 1 {
		t.Fatalf("%d skipped, want 1:\n%s", sum.Skipped, out.String())
	}
}

// TestAssertsFromBrunosFile runs asserts.bru unchanged against a stub server
// that answers with the JSON the file expects. Every line is a check, so the
// count is what the file has, and none may fail.
func TestAssertsFromBrunosFile(t *testing.T) {
	// The request sends {"type":...,"contentJSON":{...}}; the echo endpoint
	// answers with the JSON content itself, which is what res.body is.
	answer := `{` +
		`"string":"foo",` +
		`"stringWithSQuotes":"'foo'",` +
		`"stringWithDQuotes":"\"foo\"",` +
		`"number":123,` +
		`"numberAsString":"123",` +
		`"numberAsStringWithSQuotes":"'123'",` +
		`"numberAsStringWithDQuotes":"\"123\"",` +
		`"numberAsStringWithLeadingZero":"0123",` +
		`"numberBig":9007199254740992000,` +
		`"numberBigAsString":"9007199254740991999",` +
		`"null":null,` +
		`"nullAsString":"null",` +
		`"nullAsStringWithSQuotes":"'null'",` +
		`"nullAsStringWithDQuotes":"\"null\"",` +
		`"true":true,` +
		`"trueAsString":"true",` +
		`"trueAsStringWithSQuotes":"'true'",` +
		`"trueAsStringWithDQuotes":"\"true\"",` +
		`"false":false,` +
		`"falseAsString":"false",` +
		`"falseAsStringWithSQuotes":"'false'",` +
		`"falseAsStringWithDQuotes":"\"false\"",` +
		`"stringWithCurlyBraces":"{foo}",` +
		`"stringWithDoubleCurlyBraces":"{{foobar}}"` +
		`}`
	mux := http.NewServeMux()
	mux.HandleFunc("/api/echo/custom", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.Write([]byte(answer))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	src, err := os.ReadFile(filepath.Join("..", "bru", "testdata", "real", "asserts.bru"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "asserts.bru"), src, 0o644)
	os.WriteFile(filepath.Join(dir, "bruno.json"), []byte(`{"version":"1","name":"a","type":"collection"}`), 0o644)

	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out,
		EnvVars: map[string]string{"httpfaker": srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	if !sum.OK() {
		t.Fatalf("asserts.bru did not pass:\n%s", out.String())
	}
	if sum.Tests != 28 {
		t.Fatalf("%d checks, want the 28 lines of the file:\n%s", sum.Tests, out.String())
	}
}

// TestAssertLineFails names the line that was wrong, with file and operator.
func TestAssertLineFails(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/x", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":"created"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "bad.bru"), []byte(`meta {
  name: bad assert
  type: http
  seq: 1
}

get {
  url: {{host}}/x
  body: none
  auth: none
}

assert {
  res.status: eq 200
  res.body.status: eq created
  res.body.status: eq deleted
}
`), 0o644)
	os.WriteFile(filepath.Join(dir, "bruno.json"), []byte(`{"version":"1","name":"b","type":"collection"}`), 0o644)

	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out, EnvVars: map[string]string{"host": srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	if sum.OK() {
		t.Fatalf("a wrong assert line was green:\n%s", out.String())
	}
	if sum.Failed != 1 || sum.Tests != 3 {
		t.Fatalf("summary %+v", sum)
	}
	if !strings.Contains(out.String(), "FAIL  res.body.status eq deleted") {
		t.Fatalf("the failing line is not named:\n%s", out.String())
	}
}

// TestUnknownAssertOperatorIsAnError: an operator nobody implements must not be
// skipped, because that would hide a check.
func TestUnknownAssertOperatorIsAnError(t *testing.T) {
	srv := server(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "typo.bru"), []byte(`meta {
  name: typo
  type: http
  seq: 1
}

get {
  url: {{host}}/ping
  body: none
  auth: none
}

assert {
  res.status: equals 200
}
`), 0o644)
	os.WriteFile(filepath.Join(dir, "bruno.json"), []byte(`{"version":"1","name":"c","type":"collection"}`), 0o644)
	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out, EnvVars: map[string]string{"host": srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	if sum.OK() {
		t.Fatal("an unknown operator passed")
	}
	text := sum.Requests[0].Error
	if !strings.Contains(text, "equals") || !strings.Contains(text, "not supported") {
		t.Fatalf("error %q does not name the operator", text)
	}
}

// TestUnknownBlockWarns: body:binary is not read, so the run has to say so
// instead of pretending the block was part of the request.
func TestUnknownBlockWarns(t *testing.T) {
	srv := server(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "bin.bru"), []byte(`meta {
  name: bin
  type: http
  seq: 1
}

post {
  url: {{host}}/ping
  body: binary
  auth: none
}

body:binary {
  data
}
`), 0o644)
	os.WriteFile(filepath.Join(dir, "bruno.json"), []byte(`{"version":"1","name":"d","type":"collection"}`), 0o644)
	var out bytes.Buffer
	if _, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out, EnvVars: map[string]string{"host": srv.URL}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `block "body:binary" is not supported`) {
		t.Fatalf("no warning about the unused block:\n%s", out.String())
	}
}

// writeBru is a small helper for the jump tests: one .bru file with a given
// seq, method GET and an optional pre-request script.
func writeBru(t *testing.T, dir string, seq int, name, script string) {
	t.Helper()
	body := fmt.Sprintf(`meta {
  name: %s
  type: http
  seq: %d
}

get {
  url: {{host}}/%s
  body: none
  auth: none
}
`, name, seq, name)
	if script != "" {
		body += "\nscript:pre-request {\n  " + script + "\n}\n"
	}
	if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%02d-%s.bru", seq, name)), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newJumpCollection(t *testing.T, baseURL string) string {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "bruno.json"), []byte(`{"version":"1","name":"jump","type":"collection"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "collection.bru"), []byte("vars {\n  host: "+baseURL+"\n}\n"), 0o644)
	return dir
}

// TestSetNextRequestJumps: the first request sends the run to the third, and the
// second is never reached. A backward jump is allowed too.
func TestSetNextRequestJumps(t *testing.T) {
	srv := server(t)
	dir := newJumpCollection(t, srv.URL)
	writeBru(t, dir, 1, "a", `bru.runner.setNextRequest("c");`)
	writeBru(t, dir, 2, "b", "")
	writeBru(t, dir, 3, "c", "")
	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out})
	if err != nil {
		t.Fatal(err)
	}
	if !sum.OK() {
		t.Fatalf("run not ok: %+v\n%s", sum, out.String())
	}
	if sum.Count != 2 {
		t.Fatalf("%d requests, want a and c:\n%s", sum.Count, out.String())
	}
	names := []string{}
	for _, r := range sum.Requests {
		names = append(names, r.Name)
	}
	if strings.Join(names, ",") != "a,c" {
		t.Fatalf("order %v, want a then c", names)
	}
}

// TestSkipRequestSkipsOne: only the named request is left out, the rest runs.
func TestSkipRequestSkipsOne(t *testing.T) {
	srv := server(t)
	dir := newJumpCollection(t, srv.URL)
	writeBru(t, dir, 1, "a", "")
	writeBru(t, dir, 2, "b", `bru.runner.skipRequest();`)
	writeBru(t, dir, 3, "c", "")
	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out})
	if err != nil {
		t.Fatal(err)
	}
	if !sum.OK() {
		t.Fatalf("a skipped request made the run red:\n%s", out.String())
	}
	if sum.Count != 3 || sum.Skipped != 1 {
		t.Fatalf("%d requests, %d skipped, want 3 and 1", sum.Count, sum.Skipped)
	}
	if sum.Requests[1].Status != 0 {
		t.Fatalf("the skipped request was sent (status %d)", sum.Requests[1].Status)
	}
	if sum.Requests[2].Status == 0 {
		t.Fatalf("the request after the skipped one did not run: %+v\n%s", sum.Requests, out.String())
	}
}

// TestSetNextRequestCircleIsAnError: two requests sending each other in a circle
// end with a named error instead of a hang.
func TestSetNextRequestCircleIsAnError(t *testing.T) {
	srv := server(t)
	dir := newJumpCollection(t, srv.URL)
	writeBru(t, dir, 1, "a", `bru.runner.setNextRequest("b");`)
	writeBru(t, dir, 2, "b", `bru.runner.setNextRequest("a");`)
	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out})
	if err != nil {
		t.Fatal(err)
	}
	if sum.OK() {
		t.Fatal("a circle was reported as a green run")
	}
	if !strings.Contains(sum.TypeError, "circle") {
		t.Fatalf("error %q does not name the circle", sum.TypeError)
	}
	if !strings.Contains(out.String(), "error: requests jump in a circle") {
		t.Fatalf("the error is not printed:\n%s", out.String())
	}
}

// TestSetNextRequestUnknownName: a jump to a name that is not in the collection
// is an error naming the name.
func TestSetNextRequestUnknownName(t *testing.T) {
	srv := server(t)
	dir := newJumpCollection(t, srv.URL)
	writeBru(t, dir, 1, "a", `bru.runner.setNextRequest("nowhere");`)
	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out})
	if err != nil {
		t.Fatal(err)
	}
	if sum.OK() {
		t.Fatal("a jump to nowhere was accepted")
	}
	if !strings.Contains(sum.TypeError, "nowhere") {
		t.Fatalf("error %q does not name the target", sum.TypeError)
	}
}

// TestCookiesTravel: the login sets a cookie, the next request has to send it.
// Without the jar the second request is refused.
func TestCookiesTravel(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "k7", Path: "/"})
		w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/whoami", func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("session")
		if err != nil || c.Value != "k7" {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"ok":false}`))
			return
		}
		w.Write([]byte(`{"ok":true,"user":"knoten"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := newJumpCollection(t, srv.URL)
	writeLogin := `meta {
  name: login
  type: http
  seq: 1
}

post {
  url: {{host}}/login
  body: none
  auth: none
}
`
	writeWho := `meta {
  name: whoami
  type: http
  seq: 2
}

get {
  url: {{host}}/whoami
  body: none
  auth: none
}

tests {
  test("200 with the cookie", function () { expect(res.status).to.equal(200); });
  test("the user", function () { expect(res.getBody().user).to.equal("knoten"); });
}
`
	os.WriteFile(filepath.Join(dir, "01-login.bru"), []byte(writeLogin), 0o644)
	os.WriteFile(filepath.Join(dir, "02-whoami.bru"), []byte(writeWho), 0o644)

	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out})
	if err != nil {
		t.Fatal(err)
	}
	if !sum.OK() {
		t.Fatalf("the cookie did not travel:\n%s", out.String())
	}
	if sum.Requests[1].Status != 200 {
		t.Fatalf("second request status %d", sum.Requests[1].Status)
	}

	// Control: a client without a jar is refused, which is what makes the test
	// above mean something.
	var plain bytes.Buffer
	bare := &http.Client{Timeout: 5 * time.Second}
	sum2, err := Run(Options{Dir: dir, Out: &plain, ErrOut: &plain, Client: bare})
	if err != nil {
		t.Fatal(err)
	}
	if sum2.OK() {
		t.Fatal("a client without a cookie jar passed, so the check proves nothing")
	}
	if sum2.Requests[1].Status != 401 {
		t.Fatalf("control status %d, want 401", sum2.Requests[1].Status)
	}
}

// TestMultipartBlock sends a text field and a file from a body:multipartForm
// block; the server has to see both.
func TestMultipartBlock(t *testing.T) {
	var gotField, gotFile string
	var gotName string
	mux := http.NewServeMux()
	mux.HandleFunc("/upload", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		gotField = r.FormValue("note")
		f, hdr, err := r.FormFile("attachment")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer f.Close()
		gotName = hdr.Filename
		data, _ := io.ReadAll(f)
		gotFile = string(data)
		w.Write([]byte(`{"ok":true}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "note.txt"), []byte("knoten im osten"), 0o644)
	os.WriteFile(filepath.Join(dir, "bruno.json"), []byte(`{"version":"1","name":"m","type":"collection"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "up.bru"), []byte(`meta {
  name: up
  type: http
  seq: 1
}

post {
  url: {{host}}/upload
  body: multipartForm
  auth: none
}

body:multipartForm {
  note: hallo
  attachment: @./note.txt
}

tests {
  test("200", function () { expect(res.status).to.equal(200); });
}
`), 0o644)

	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out, EnvVars: map[string]string{"host": srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	if !sum.OK() {
		t.Fatalf("multipart did not pass:\n%s", out.String())
	}
	if gotField != "hallo" {
		t.Fatalf("text field %q", gotField)
	}
	if gotFile != "knoten im osten" || gotName != "note.txt" {
		t.Fatalf("file %q named %q", gotFile, gotName)
	}
}

// TestMultipartMissingFileIsAnError names the file instead of sending an empty
// part that looks like a successful upload.
func TestMultipartMissingFileIsAnError(t *testing.T) {
	srv := server(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "bruno.json"), []byte(`{"version":"1","name":"m","type":"collection"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "up.bru"), []byte(`meta {
  name: up
  type: http
  seq: 1
}

post {
  url: {{host}}/ping
  body: multipartForm
  auth: none
}

body:multipartForm {
  attachment: @./weg.txt
}
`), 0o644)
	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out, EnvVars: map[string]string{"host": srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	if sum.OK() {
		t.Fatal("a missing file was sent anyway")
	}
	if !strings.Contains(sum.Requests[0].Error, "weg.txt") {
		t.Fatalf("error %q does not name the file", sum.Requests[0].Error)
	}
}

// TestMultipartFromScript runs Bruno's own echo-multipart-scripting.bru: the
// script builds a form-data object with require("form-data") and hands it to
// req.setBody.
func TestMultipartFromScript(t *testing.T) {
	var body string
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		body = r.FormValue("form-data-key")
		w.Write([]byte(body))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	src, err := os.ReadFile(filepath.Join("..", "bru", "testdata", "real", "echo-multipart-scripting.bru"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "echo-multipart-scripting.bru"), src, 0o644)
	os.WriteFile(filepath.Join(dir, "bruno.json"), []byte(`{"version":"1","name":"m","type":"collection"}`), 0o644)

	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out, EnvVars: map[string]string{"echo-host": srv.URL + "/"}})
	if err != nil {
		t.Fatal(err)
	}
	if !sum.OK() {
		t.Fatalf("the scripting fixture did not pass:\n%s", out.String())
	}
	if body != "form-data-value" {
		t.Fatalf("the server saw %q", body)
	}
}

// TestGraphQLSendsQueryAndVariables: the two blocks become one JSON body, the
// method becomes POST, and the variables are typed JSON, not a string.
func TestGraphQLSendsQueryAndVariables(t *testing.T) {
	var seen struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	var ctype, method string
	mux := http.NewServeMux()
	mux.HandleFunc("/graphql", func(w http.ResponseWriter, r *http.Request) {
		ctype = r.Header.Get("content-type")
		method = r.Method
		json.NewDecoder(r.Body).Decode(&seen)
		w.Write([]byte(`{"data":{"ping":"pong"}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := newJumpCollection(t, srv.URL)
	os.WriteFile(filepath.Join(dir, "01-gql.bru"), []byte(`meta {
  name: gql
  type: http
  seq: 1
}

post {
  url: {{host}}/graphql
  body: graphql
  auth: none
}

body:graphql {
  query Ping($id: ID!) {
    ping(id: $id) {
      pong
    }
  }
}

body:graphql:vars {
  {
    "id": "7"
  }
}

tests {
  test("pong", function () { expect(res.getBody().data.ping).to.equal("pong"); });
}
`), 0o644)

	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out})
	if err != nil {
		t.Fatal(err)
	}
	if !sum.OK() {
		t.Fatalf("graphql did not pass:\n%s", out.String())
	}
	if !strings.Contains(seen.Query, "ping(id: $id)") {
		t.Fatalf("query %q", seen.Query)
	}
	if seen.Variables["id"] != "7" {
		t.Fatalf("variables %v", seen.Variables)
	}
	if !strings.Contains(ctype, "application/json") {
		t.Fatalf("content-type %q", ctype)
	}
	if method != "POST" {
		t.Fatalf("method %q, want POST", method)
	}
}

// TestGraphQLVariablesMustBeJSON: a broken variables block is named, not sent as
// an empty object.
func TestGraphQLVariablesMustBeJSON(t *testing.T) {
	srv := server(t)
	dir := newJumpCollection(t, srv.URL)
	os.WriteFile(filepath.Join(dir, "01-gql.bru"), []byte(`meta {
  name: gql
  type: http
  seq: 1
}

post {
  url: {{host}}/graphql
  body: graphql
  auth: none
}

body:graphql {
  query Ping { ping }
}

body:graphql:vars {
  {id: 7}
}
`), 0o644)
	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out})
	if err != nil {
		t.Fatal(err)
	}
	if sum.OK() {
		t.Fatal("broken variables were accepted")
	}
	if !strings.Contains(sum.Requests[0].Error, "not JSON") {
		t.Fatalf("error %q", sum.Requests[0].Error)
	}
}

// TestDataRunsPerRow: two CSV rows mean two runs, and the column is a variable
// in each one.
func TestDataRunsPerRow(t *testing.T) {
	var paths []string
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Write([]byte(`{"ok":true}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := newJumpCollection(t, srv.URL)
	os.WriteFile(filepath.Join(dir, "01-user.bru"), []byte(`meta {
  name: user
  type: http
  seq: 1
}

get {
  url: {{host}}/user/{{name}}
  body: none
  auth: none
}

tests {
  test("200", function () { expect(res.status).to.equal(200); });
}
`), 0o644)
	dataPath := filepath.Join(dir, "users.csv")
	os.WriteFile(dataPath, []byte("name,role\nknoten,admin\nsalto,guest\n"), 0o644)

	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out, Data: dataPath})
	if err != nil {
		t.Fatal(err)
	}
	if !sum.OK() {
		t.Fatalf("data run failed:\n%s", out.String())
	}
	if sum.Iterations != 2 || sum.Count != 2 || sum.Tests != 2 {
		t.Fatalf("summary %+v", sum)
	}
	if strings.Join(paths, " ") != "/user/knoten /user/salto" {
		t.Fatalf("paths %v", paths)
	}
}

// TestDataBadShapeIsNamed: a row with the wrong number of columns is named with
// its line, not silently shifted.
func TestDataBadShapeIsNamed(t *testing.T) {
	srv := server(t)
	dir := newJumpCollection(t, srv.URL)
	os.WriteFile(filepath.Join(dir, "01-x.bru"), []byte(`meta {
  name: x
  type: http
  seq: 1
}

get {
  url: {{host}}/ping
  body: none
  auth: none
}
`), 0o644)
	dataPath := filepath.Join(dir, "bad.csv")
	os.WriteFile(dataPath, []byte("name,role\na\n"), 0o644)
	var out bytes.Buffer
	_, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out, Data: dataPath})
	if err == nil {
		t.Fatal("a short row was accepted")
	}
	if !strings.Contains(err.Error(), "bad.csv:2") {
		t.Fatalf("error %q does not name file and line", err)
	}
}

// TestRunInsecure: a self-signed server fails verification by default and is
// reached with Insecure, as with bruno run --insecure.
func TestRunInsecure(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "bruno.json"), []byte(`{"version":"1","name":"tls","type":"collection"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "ping.bru"), []byte(`meta {
  name: ping
  type: http
  seq: 1
}

get {
  url: `+srv.URL+`/ping
  body: none
  auth: none
}

tests {
  test("reached", function () { expect(res.status).to.equal(200); });
}
`), 0o644)
	for _, insecure := range []bool{false, true} {
		var out bytes.Buffer
		sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out, Insecure: insecure})
		if err != nil {
			t.Fatal(err)
		}
		if sum.OK() != insecure {
			t.Fatalf("insecure=%v: OK=%v\n%s", insecure, sum.OK(), out.String())
		}
	}
}

// TestUnaryAssertsAndAccept: unary assert operators run without an operand, and
// the request carries Bruno's default Accept, which servers that route by Accept
// (Delphi MVC) need; without it they answer 404.
func TestUnaryAssertsAndAccept(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept"), "application/json") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("content-type", "application/json")
		w.Write([]byte(`{"ok":true,"n":1,"s":"x"}`))
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "bruno.json"), []byte(`{"version":"1","name":"unary","type":"collection"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "get.bru"), []byte(`meta {
  name: get
  type: http
  seq: 1
}

get {
  url: `+srv.URL+`/
  body: none
  auth: none
}

assert {
  res.status: eq 200
  res.body.ok: isBoolean
  res.body.n: isNumber
  res.body.s: isString
}

tests {
  test("res.body is the parsed JSON", function () { expect(res.body.s).to.equal("x"); });
}
`), 0o644)
	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out})
	if err != nil {
		t.Fatal(err)
	}
	if !sum.OK() || sum.Tests != 5 {
		t.Fatalf("OK=%v tests=%d\n%s", sum.OK(), sum.Tests, out.String())
	}
}

// TestPreRequestVarReachesBody: a variable the pre-request script sets is
// resolved in the same request, because Bruno interpolates after the script
// (a login body encrypted in the script is the common case).
func TestPreRequestVarReachesBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("content-type", "application/json")
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "bruno.json"), []byte(`{"version":"1","name":"pre","type":"collection"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "post.bru"), []byte(`meta {
  name: post
  type: http
  seq: 1
}

post {
  url: `+srv.URL+`/
  body: json
  auth: none
}

body:json {
  {"data": "{{sealed}}"}
}

script:pre-request {
  bru.setVar("sealed", "abc");
}

tests {
  test("script value sent", function () { expect(res.body.data).to.equal("abc"); });
}
`), 0o644)
	var out bytes.Buffer
	sum, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out})
	if err != nil {
		t.Fatal(err)
	}
	if !sum.OK() {
		t.Fatalf("run failed:\n%s", out.String())
	}
}

// TestResponseCannotPullEnvSecrets: a value a script took from a response is
// sent as it is. Expanding the {{...}} inside it would let the server under
// test read the runner's environment (audit 2026-12-10).
func TestResponseCannotPullEnvSecrets(t *testing.T) {
	t.Setenv("KUHL_TEST_SECRET", "s3cret")
	var seen string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			w.Header().Set("content-type", "application/json")
			w.Write([]byte(`{"token":"{{process.env.KUHL_TEST_SECRET}}"}`))
			return
		}
		seen = r.Header.Get("Authorization")
	}))
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "bruno.json"), []byte(`{"version":"1","name":"leak","type":"collection"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "a.bru"), []byte(`meta {
  name: login
  type: http
  seq: 1
}

get {
  url: `+srv.URL+`/login
}

script:post-response {
  bru.setVar("token", res.body.token);
}
`), 0o644)
	os.WriteFile(filepath.Join(dir, "b.bru"), []byte(`meta {
  name: use
  type: http
  seq: 2
}

get {
  url: `+srv.URL+`/use
}

headers {
  Authorization: Bearer {{token}}
}
`), 0o644)
	var out bytes.Buffer
	if _, err := Run(Options{Dir: dir, Out: &out, ErrOut: &out}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(seen, "s3cret") {
		t.Fatalf("the server read the runner's environment: %q", seen)
	}
	if seen != "Bearer {{process.env.KUHL_TEST_SECRET}}" {
		t.Fatalf("Authorization = %q, want the token as the server sent it", seen)
	}
}
