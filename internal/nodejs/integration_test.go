package nodejs_test

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The two integration tests below run real libraries: express as the measure of
// a server, ws as the measure of the upgrade path. Both come from the npm cache
// (--offline), so a machine without npm or the cached package skips instead of
// pretending.

// npmDir installs a package into a temporary directory together with the named
// testdata scripts.
func npmDir(t *testing.T, pkg string, scripts ...string) string {
	t.Helper()
	npm, err := exec.LookPath("npm")
	if err != nil {
		t.Skip("npm not installed")
	}
	dir := t.TempDir()
	install := exec.Command(npm, "install", "--offline", "--no-save", "--no-audit", "--no-fund", pkg)
	install.Dir = dir
	var out strings.Builder
	install.Stdout = &out
	install.Stderr = &out
	if err := install.Run(); err != nil {
		t.Skipf("npm install --offline %s failed (%v): %s", pkg, err, out.String())
	}
	for _, name := range scripts {
		b, err := os.ReadFile(filepath.Join(testdata, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return dir
}

// TestExpressApp runs the express app under kuhl and under node; every route
// must answer the same.
func TestExpressApp(t *testing.T) {
	dir := npmDir(t, "express", "express_app.js")
	got := expressProbe(t, startServerIn(t, nodeBin, dir, "express_app.js"))

	node, err := exec.LookPath("node")
	if err != nil {
		t.Log("node not installed: only kuhl is probed")
		return
	}
	want := expressProbe(t, startServerIn(t, node, dir, "express_app.js"))
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("kuhl and node disagree\n kuhl: %v\n node: %v", got, want)
	}
}

func expressProbe(t *testing.T, port string) []probeResult {
	t.Helper()
	base := "http://127.0.0.1:" + port
	var out []probeResult
	get := func(name, path string) {
		resp, err := http.Get(base + path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		out = append(out, probeResult{name: name, status: resp.StatusCode, body: string(b)})
	}
	get("root", "/")
	get("user", "/user/7")
	get("missing", "/nix")

	resp, err := http.Post(base+"/echo", "application/json", strings.NewReader(`{"a":1}`))
	if err != nil {
		t.Fatalf("echo: %v", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	out = append(out, probeResult{name: "echo", status: resp.StatusCode, body: string(b)})
	return out
}

// TestWebSocketServer runs the ws echo server under kuhl; a node client with the
// same library must get the greeting and the echo.
func TestWebSocketServer(t *testing.T) {
	dir := npmDir(t, "ws", "ws_server.js", "ws_client.js")
	port := startServerIn(t, nodeBin, dir, "ws_server.js")
	client := exec.Command("node", filepath.Join(dir, "ws_client.js"), port)
	client.Dir = dir
	out, err := client.CombinedOutput()
	if err != nil {
		t.Fatalf("ws client: %v\n%s", err, out)
	}
	got := strings.TrimSpace(string(out))
	want := "got hello\ngot echo:hi"
	if got != want {
		t.Fatalf("ws dialogue\n kuhl: %q\n want: %q", got, want)
	}
}

// TestWebSocketServerTwoConnections: the upgrade listener must stay for the
// server's life. It was dropped after the first emit, so the second client
// hung without an answer.
func TestWebSocketServerTwoConnections(t *testing.T) {
	dir := npmDir(t, "ws", "ws_server.js", "ws_client.js")
	port := startServerIn(t, nodeBin, dir, "ws_server.js")
	for i := 1; i <= 2; i++ {
		client := exec.Command("node", filepath.Join(dir, "ws_client.js"), port)
		client.Dir = dir
		out, err := client.CombinedOutput()
		if err != nil {
			t.Fatalf("connection %d: %v\n%s", i, err, out)
		}
		if got, want := strings.TrimSpace(string(out)), "got hello\ngot echo:hi"; got != want {
			t.Fatalf("connection %d\n kuhl: %q\n want: %q", i, got, want)
		}
	}
}

// TestWebSocketClient runs the node ws server and the client under kuhl: the
// client side needs net.connect and the client upgrade path in http.
func TestWebSocketClient(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := npmDir(t, "ws", "ws_server.js", "ws_client.js")
	port := startServerIn(t, node, dir, "ws_server.js")

	client := exec.Command(nodeBin, filepath.Join(dir, "ws_client.js"), port)
	client.Dir = dir
	out, err := client.CombinedOutput()
	if err != nil {
		t.Fatalf("ws client under kuhl: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(string(out)); got != "got hello\ngot echo:hi" {
		t.Fatalf("ws dialogue: %q", got)
	}
}
