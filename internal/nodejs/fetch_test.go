package nodejs_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestFetchLikeNode runs testdata/fetch.js under node and under kuhl against
// the same local server and compares the output line by line.
func TestFetchLikeNode(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/hello", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "text/plain")
		_, _ = io.WriteString(w, "hallo")
	})
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"method": r.Method,
			"probe":  r.Header.Get("x-probe"),
			"body":   string(body),
		})
	})
	mux.HandleFunc("/missing", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "nein")
	})
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/hello", http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	script, err := filepath.Abs(filepath.Join(testdata, "fetch.js"))
	if err != nil {
		t.Fatal(err)
	}

	run := func(bin string) string {
		t.Helper()
		cmd := exec.Command(bin, script, srv.URL)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", bin, err, out)
		}
		return string(out)
	}

	fromNode := run(node)
	fromKuhl := run(nodeBin)
	if strings.TrimSpace(fromNode) != strings.TrimSpace(fromKuhl) {
		t.Fatalf("fetch differs\n--- node\n%s\n--- kuhl\n%s", fromNode, fromKuhl)
	}
}

// fetch honours HTTP_PROXY and NO_PROXY (README, "Offene Lücken"); http and
// https do not, as in node.
func TestFetchHonoursProxyEnvironment(t *testing.T) {
	var proxied []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied = append(proxied, r.URL.String())
		_, _ = io.WriteString(w, "via-proxy")
	}))
	defer proxy.Close()

	script := `fetch("http://kuhl-proxy-probe.invalid/x").then(r => r.text()).then(t => console.log("body=" + t), e => console.log("failed"));`
	// Windows environment names are case-insensitive: an empty http_proxy would
	// clear HTTP_PROXY there, so only the upper-case names are passed.
	proxyEnv := func(noProxy string) []string {
		env := []string{"HTTP_PROXY=" + proxy.URL, "NO_PROXY=" + noProxy}
		if runtime.GOOS != "windows" {
			env = append(env, "http_proxy=", "no_proxy=")
		}
		return env
	}
	r := runEnv(t, testdata, proxyEnv(""), "-e", script)
	if strings.TrimSpace(r.stdout) != "body=via-proxy" || len(proxied) != 1 || proxied[0] != "http://kuhl-proxy-probe.invalid/x" {
		t.Fatalf("with HTTP_PROXY: stdout %q, proxy saw %v (stderr %q)", r.stdout, proxied, r.stderr)
	}

	r = runEnv(t, testdata, proxyEnv("kuhl-proxy-probe.invalid"), "-e", script)
	if strings.TrimSpace(r.stdout) != "failed" || len(proxied) != 1 {
		t.Fatalf("with NO_PROXY: stdout %q, proxy saw %v (stderr %q)", r.stdout, proxied, r.stderr)
	}
}
