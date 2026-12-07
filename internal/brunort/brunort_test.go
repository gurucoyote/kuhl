package brunort

import (
	"os"
	"strings"
	"testing"

	"github.com/gurucoyote/kuhl/internal/nodejs"
)

func newContext(t *testing.T) *Context {
	t.Helper()
	dir := t.TempDir()
	f, err := os.CreateTemp(dir, "stdio")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	s, err := nodejs.NewSession(nodejs.SessionOptions{Filename: "request.bru", Dir: dir, Stdout: f, Stderr: f})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	c, err := New(s)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// TestScriptStages is the shape of one Bruno request: a pre-request script that
// changes the request, tests that assert on the response, and a post-response
// script whose variable the next block can read.
func TestScriptStages(t *testing.T) {
	c := newContext(t)
	c.SetVars(map[string]string{"host": "http://127.0.0.1:8099"})
	c.SetEnvName("Local")
	c.SetRequest(Request{
		Method:  "GET",
		URL:     "http://127.0.0.1:8099/users",
		Headers: map[string]string{"accept": "application/json"},
	})

	pre := `req.setHeader("x-user", "42"); bru.setVar("page", 3);`
	if err := c.RunPreRequest(pre, "pre-request"); err != nil {
		t.Fatal(err)
	}
	if got := c.Request().Headers["x-user"]; got != "42" {
		t.Fatalf("pre-request header %q, want 42", got)
	}

	c.SetResponse(Response{
		Status:     200,
		StatusText: "OK",
		Headers:    map[string]string{"content-type": "application/json"},
		Body:       []byte(`{"ok":true,"user":{"id":7,"name":"Knoten"},"tags":["a","b"]}`),
		URL:        "http://127.0.0.1:8099/users",
		TimeMS:     12,
	})

	tests := `
		test("status is 200", function () { expect(res.status).to.equal(200); });
		test("user name", function () { expect(res.getBody().user.name).to.equal("Knoten"); });
		test("header", function () { expect(res.getHeader("content-type")).to.include("json"); });
		test("time", function () { expect(res.getResponseTime()).to.be.a("number"); });
	`
	results, err := c.RunTests(tests, "tests")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 4 {
		t.Fatalf("%d results, want 4: %+v", len(results), results)
	}
	for _, r := range results {
		if !r.Passed {
			t.Fatalf("%s failed: %s", r.Name, r.Message)
		}
	}

	post := `bru.setVar("seen", bru.getVar("page") + 1);`
	if err := c.RunPostResponse(post, "post-response"); err != nil {
		t.Fatal(err)
	}
	vars := c.Variables()
	if vars["seen"] != int64(4) {
		t.Fatalf("seen %v (%T), want 4 from bru.getVar", vars["seen"], vars["seen"])
	}
	if vars["page"] != int64(3) {
		t.Fatalf("page %v, want 3", vars["page"])
	}
}

// TestFailingExpectIsRecorded: one wrong assertion is a failed result with its
// message, and the other tests in the block still run.
func TestFailingExpectIsRecorded(t *testing.T) {
	c := newContext(t)
	c.SetResponse(Response{Status: 404, Body: []byte(`{"error":"missing"}`)})

	results, err := c.RunTests(`
		test("status is 200", function () { expect(res.status).to.equal(200); });
		test("body has error", function () { expect(res.getBody()).to.have.property("error", "missing"); });
	`, "tests")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("%d results, want 2", len(results))
	}
	if results[0].Passed || !strings.Contains(results[0].Message, "expected 404 to equal 200") {
		t.Fatalf("first result %+v, want a failure with Chai's message", results[0])
	}
	if !results[1].Passed {
		t.Fatalf("second result %+v, want it to have run", results[1])
	}
}

// TestAwaitInsideTests: a tests block that waits still reports everything, and
// the results are complete when the call returns.
func TestAwaitInsideTests(t *testing.T) {
	c := newContext(t)
	c.SetResponse(Response{Status: 201})
	results, err := c.RunTests(`
		return (async () => {
			await new Promise((r) => setTimeout(r, 5));
			test("after await", function () { expect(res.status).to.equal(201); });
			await new Promise((r) => setTimeout(r, 5));
			test("after second await", function () { expect(res.status).to.be.oneOf([200, 201]); });
		})();
	`, "tests")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("%d results, want 2 after awaits: %+v", len(results), results)
	}
	for _, r := range results {
		if !r.Passed {
			t.Fatalf("%s: %s", r.Name, r.Message)
		}
	}
}

// TestOnceAThrowIsAnError: a throw outside test() (a typo, a missing object) is
// a broken block and must be reported as an error, not as a failed assertion.
func TestOnceAThrowIsAnError(t *testing.T) {
	c := newContext(t)
	_, err := c.RunTests(`undefinedFunction();`, "tests")
	if err == nil {
		t.Fatal("a throw outside test() was swallowed")
	}
	if !strings.Contains(err.Error(), "undefinedFunction") {
		t.Fatalf("error %q does not carry the reason", err)
	}
}

// TestResultsDoNotLeakBetweenBlocks: the second tests block reports its own
// tests, not the ones from the first.
func TestResultsDoNotLeakBetweenBlocks(t *testing.T) {
	c := newContext(t)
	c.SetResponse(Response{Status: 200})
	if _, err := c.RunTests(`test("one", function () { expect(1).to.equal(1); });`, "tests-1"); err != nil {
		t.Fatal(err)
	}
	results, err := c.RunTests(`test("two", function () { expect(2).to.equal(2); });`, "tests-2")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Name != "two" {
		t.Fatalf("second block saw %+v", results)
	}
}
