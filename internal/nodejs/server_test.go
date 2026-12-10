package nodejs_test

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestHTTPServer starts the server script, talks to it over a real socket and
// repeats the same probes against real node. Both must answer identically: a
// server that only answers when a test calls it directly proves nothing.
func TestHTTPServer(t *testing.T) {
	const script = "server_http.js"
	kuhl := startServer(t, nodeBin, script)

	real, err := exec.LookPath("node")
	if err != nil {
		t.Log("node not installed: only kuhl is probed")
		real = ""
	}

	want := probe(t, kuhl)
	if real == "" {
		return
	}
	got := probe(t, startServer(t, real, script))
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("kuhl and node disagree\n kuhl: %v\n node: %v", want, got)
	}
}

// startServer runs the script in testdata and waits for the port line.
func startServer(t *testing.T, bin, script string, env ...string) string {
	return startServerIn(t, bin, testdata, script, env...)
}

// startServerIn runs a script from dir and waits for its listening line.
func startServerIn(t *testing.T, bin, dir, script string, env ...string) string {
	t.Helper()
	cmd := exec.Command(bin, script)
	cmd.Dir = dir
	// The H2_* names belong to the test that sets them; an inherited value
	// would silently turn the cleartext test into a TLS test.
	base := []string{}
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "H2_KEY=") || strings.HasPrefix(kv, "H2_CERT=") {
			continue
		}
		base = append(base, kv)
	}
	cmd.Env = append(base, env...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	errb, err := cmd.StderrPipe()
	if err != nil {
		t.Fatalf("stderr pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start %s: %v", bin, err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})

	type line struct {
		text string
		err  error
	}
	lines := make(chan line, 8)
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			lines <- line{text: sc.Text()}
		}
		lines <- line{err: io.EOF}
	}()
	go io.Copy(io.Discard, errb)

	deadline := time.After(20 * time.Second)
	for {
		select {
		case l := <-lines:
			if l.err != nil {
				t.Fatalf("%s ended before listening", bin)
			}
			if strings.HasPrefix(l.text, "listening ") {
				return strings.TrimSpace(strings.TrimPrefix(l.text, "listening "))
			}
		case <-deadline:
			t.Fatalf("%s printed no listening line", bin)
		}
	}
}

type probeResult struct {
	name   string
	status int
	body   string
	header string
}

func probe(t *testing.T, port string) []probeResult {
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
		out = append(out, probeResult{name: name, status: resp.StatusCode, body: string(b),
			header: resp.Header.Get("X-Made")})
	}

	get("hello", "/hello")
	get("status", "/status")
	get("missing", "/missing")

	resp, err := http.Post(base+"/echo", "text/plain", strings.NewReader("x=1"))
	if err != nil {
		t.Fatalf("echo: %v", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	out = append(out, probeResult{name: "echo", status: resp.StatusCode, body: string(b)})
	return out
}
