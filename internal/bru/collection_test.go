package bru

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const shop = "testdata/shop"

// TestCollectionOrder: folders and requests come in a defined order - by
// meta.seq, requests without a seq last, ties by path.
func TestCollectionOrder(t *testing.T) {
	c, err := OpenCollection(shop)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range c.Requests {
		got = append(got, r.Path)
	}
	want := "01-login.bru admin/secret.bru users/list.bru users/create.bru broken-var.bru ping.bru"
	if strings.Join(got, " ") != want {
		t.Fatalf("order %q, want %q", strings.Join(got, " "), want)
	}
	if c.Name != "shop" {
		t.Fatalf("collection name %q, want shop (from bruno.json)", c.Name)
	}
	// The environment directory holds variables, not requests.
	for _, r := range c.Requests {
		if strings.HasPrefix(r.Path, "environments/") {
			t.Fatalf("%s was taken as a request", r.Path)
		}
	}
}

// TestPrecedence: environment beats collection, request vars beat environment,
// and a command-line variable beats everything. The proof is the same URL
// rendered in three ways.
func TestPrecedence(t *testing.T) {
	c, err := OpenCollection(shop)
	if err != nil {
		t.Fatal(err)
	}
	list := findRequest(t, c, "users/list.bru")

	if err := c.SelectEnv("Staging"); err != nil {
		t.Fatal(err)
	}
	got, err := c.Interpolate("users/list.bru", list, "{{host}}|{{page}}")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://staging.example.com|7" {
		t.Fatalf("staging: %q, want staging host and the request-level page 7", got)
	}

	if err := c.SelectEnv("Local"); err != nil {
		t.Fatal(err)
	}
	got, _ = c.Interpolate("users/list.bru", list, "{{host}}")
	if got != "http://127.0.0.1:8099" {
		t.Fatalf("local: %q", got)
	}

	c.Extra["host"] = "http://127.0.0.1:1234"
	got, _ = c.Interpolate("users/list.bru", list, "{{host}}")
	if got != "http://127.0.0.1:1234" {
		t.Fatalf("extra: %q, want the command line value", got)
	}

	// Folder variables sit between environment and request: the request's own
	// page wins in users/list.bru, a request without one sees the folder value.
	got, _ = c.Interpolate("users/create.bru", findRequest(t, c, "users/create.bru"), "{{page}}|{{folderOnly}}")
	if got != "9|from-folder" {
		t.Fatalf("folder vars: %q, want 9|from-folder", got)
	}

	// Without an environment the collection value is used.
	if err := c.SelectEnv(""); err != nil {
		t.Fatal(err)
	}
	delete(c.Extra, "host")
	got, _ = c.Interpolate("users/list.bru", list, "{{host}}")
	if got != "https://prod.example.com" {
		t.Fatalf("no env: %q, want the collection value", got)
	}
}

// TestUnknownVariableStaysAndIsReported: Bruno leaves a name nobody defines in
// the text; asserts.bru depends on it (its body carries "{{foobar}}"). The
// placeholder stays, and the collection remembers the name so the run can say
// it instead of pretending everything resolved.
func TestUnknownVariableStaysAndIsReported(t *testing.T) {
	c, err := OpenCollection(shop)
	if err != nil {
		t.Fatal(err)
	}
	broken := findRequest(t, c, "broken-var.bru")
	got, err := c.Interpolate("broken-var.bru", broken, "{{nope}}/x")
	if err != nil {
		t.Fatalf("an undefined name stopped the run: %v", err)
	}
	if got != "{{nope}}/x" {
		t.Fatalf("interpolated to %q, want the placeholder untouched", got)
	}
	found := false
	for _, name := range c.Undefined() {
		if name == "nope" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the undefined name is not reported: %v", c.Undefined())
	}

	// A missing process environment variable is a different thing: the request
	// would go to the wrong place, so it stays an error.
	if _, err := c.Interpolate("broken-var.bru", broken, "{{$processEnv KUHL_SURELY_UNSET}}"); err == nil {
		t.Fatal("a missing process environment variable was accepted")
	}
}

// TestDynamicVariables: the three a first-stage request uses, with the type a
// script expects.
func TestDynamicVariables(t *testing.T) {
	c, err := OpenCollection(shop)
	if err != nil {
		t.Fatal(err)
	}
	r := findRequest(t, c, "ping.bru")

	ts, err := c.Interpolate("ping.bru", r, "{{$timestamp}}")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^\d{10}$`).MatchString(ts) {
		t.Fatalf("$timestamp %q, want ten digits", ts)
	}

	guid, err := c.Interpolate("ping.bru", r, "{{$guid}}")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(guid) {
		t.Fatalf("$guid %q is not a version 4 UUID", guid)
	}

	n, err := c.Interpolate("ping.bru", r, "{{$randomInt}}")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^\d+$`).MatchString(n) {
		t.Fatalf("$randomInt %q, want a number", n)
	}

	t.Setenv("BRUNO_TEST_VALUE", "from-env")
	got, err := c.Interpolate("ping.bru", r, "{{$processEnv BRUNO_TEST_VALUE}}")
	if err != nil {
		t.Fatal(err)
	}
	if got != "from-env" {
		t.Fatalf("$processEnv %q", got)
	}
	if _, err := c.Interpolate("ping.bru", r, "{{$processEnv BRUNO_TEST_MISSING}}"); err == nil {
		t.Fatal("a missing process variable was accepted")
	}
}

// TestNestedExpansion: a variable whose value contains another variable is
// resolved, and a cycle stops with an error instead of spinning.
func TestNestedExpansion(t *testing.T) {
	c, err := OpenCollection(shop)
	if err != nil {
		t.Fatal(err)
	}
	r := findRequest(t, c, "ping.bru")
	c.Vars["base"] = "{{host}}/api"
	got, err := c.Interpolate("ping.bru", r, "{{base}}/ping")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://prod.example.com/api/ping" {
		t.Fatalf("nested %q", got)
	}

	c.Vars["a"] = "{{b}}"
	c.Vars["b"] = "{{a}}"
	if _, err := c.Interpolate("ping.bru", r, "{{a}}"); err == nil {
		t.Fatal("a cycle did not stop")
	}
}

// TestUnknownEnvironmentLists: a wrong --env says what exists.
func TestUnknownEnvironmentLists(t *testing.T) {
	c, err := OpenCollection(shop)
	if err != nil {
		t.Fatal(err)
	}
	err = c.SelectEnv("Prod")
	if err == nil {
		t.Fatal("an unknown environment was accepted")
	}
	if !strings.Contains(err.Error(), "Local") || !strings.Contains(err.Error(), "Staging") {
		t.Fatalf("error %q does not list the environments", err)
	}
}

// TestInterpolateInBody keeps the body byte-identical when it has no variables.
func TestInterpolateInBody(t *testing.T) {
	c, err := OpenCollection(shop)
	if err != nil {
		t.Fatal(err)
	}
	r := findRequest(t, c, "01-login.bru")
	body, _ := r.File.Block("body:json")
	got, err := c.Interpolate("01-login.bru", r, body.Text)
	if err != nil {
		t.Fatal(err)
	}
	if got != body.Text {
		t.Fatalf("body changed by interpolation: %q", got)
	}
}

func findRequest(t *testing.T, c *Collection, path string) Request {
	t.Helper()
	for _, r := range c.Requests {
		if r.Path == path {
			return r
		}
	}
	t.Fatalf("%s not in the collection", path)
	return Request{}
}

// TestCollectionReadsRealCollection runs the reader over Bruno's own test
// collection, which has collection.bru, environments and many folders.
func TestCollectionReadsRealCollection(t *testing.T) {
	dir := filepath.Join(testdata, "real")
	if _, err := os.Stat(filepath.Join(dir, "collection.bru")); err != nil {
		t.Skip("the real collection fixture is not present")
	}
	c, err := OpenCollection(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Requests) == 0 {
		t.Fatal("no requests found in the real collection")
	}
	for _, r := range c.Requests {
		if r.Path == "collection.bru" {
			t.Fatal("collection.bru was taken as a request")
		}
	}
}
