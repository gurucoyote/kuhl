package nodejs_test

// http2 is checked from outside: a real node client talks to the server under
// kuhl, and the same client talks to a node server, so the answer can be
// compared. Then the kuhl client talks to the node server.

import (
	"bufio"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHTTP2Secure(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	cert, key := dir+"/cert.pem", dir+"/key.pem"
	makeCert(t, cert, key)
	env := []string{"H2_KEY=" + key, "H2_CERT=" + cert}

	kuhlPort := startServerIn(t, nodeBin, testdata, "h2_server.js", env...)
	nodePort := startServerIn(t, node, testdata, "h2_server.js", env...)

	fromKuhl := http2Client(t, node, kuhlPort, env...)
	fromNode := http2Client(t, node, nodePort, env...)
	if fromKuhl != fromNode {
		t.Fatalf("node client sees different answers\n kuhl server: %q\n node server: %q", fromKuhl, fromNode)
	}
	checkHTTP2Answer(t, fromNode)
	// The client under kuhl against the node server.
	if got := http2Client(t, nodeBin, nodePort, env...); got != fromNode {
		t.Fatalf("kuhl client differs from node client\n kuhl: %q\n node: %q", got, fromNode)
	}
}

func TestHTTP2Cleartext(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	kuhlPort := startServerIn(t, nodeBin, testdata, "h2_server.js")
	nodePort := startServerIn(t, node, testdata, "h2_server.js")

	fromKuhl := http2Client(t, node, kuhlPort)
	fromNode := http2Client(t, node, nodePort)
	if fromKuhl != fromNode {
		t.Fatalf("node client sees different answers\n kuhl server: %q\n node server: %q", fromKuhl, fromNode)
	}
	checkHTTP2Answer(t, fromNode)
	if got := http2Client(t, nodeBin, nodePort); got != fromNode {
		t.Fatalf("kuhl client differs from node client\n kuhl: %q\n node: %q", got, fromNode)
	}
}

func http2Client(t *testing.T, bin, port string, env ...string) string {
	t.Helper()
	cmd := exec.Command(bin, "h2_client.js")
	cmd.Dir = testdata
	base := []string{}
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "H2_KEY=") || strings.HasPrefix(kv, "H2_CERT=") {
			continue
		}
		base = append(base, kv)
	}
	cmd.Env = append(append(base, env...), "PORT="+port)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("h2 client %s: %v\n%s", bin, err, out)
	}
	return strings.TrimSpace(string(out))
}

func checkHTTP2Answer(t *testing.T, out string) {
	t.Helper()
	for _, want := range []string{"status 200", `"proto":"2.0"`, `"body":"ping"`, `"url":"/hello?x=1"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("answer lacks %q: %q", want, out)
		}
	}
}

// TestHTTP2ConnectClosesProbe: connect() dials once to report connect errors
// as node does. That probe connection must be closed again, or every session
// leaks one socket for the life of the process.
func TestHTTP2ConnectClosesProbe(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var accepted, closed atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			go func() {
				_, _ = io.Copy(io.Discard, c)
				closed.Add(1)
			}()
		}
	}()
	const n = 5
	script := `const http2 = require('http2'); let n = 0;
function one() {
  const c = http2.connect('http://` + ln.Addr().String() + `');
  c.on('connect', () => { c.close(); if (++n < ` + strconv.Itoa(n) + `) one(); else { console.log('done'); setTimeout(() => {}, 5000); } });
}
one();`
	cmd := exec.Command(nodeBin, "-e", script)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	line, _ := bufio.NewReader(out).ReadString('\n')
	if line != "done\n" {
		t.Fatalf("script output %q", line)
	}
	deadline := time.Now().Add(2 * time.Second)
	for closed.Load() < n && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if a, c := accepted.Load(), closed.Load(); c < n {
		t.Fatalf("%d connections accepted, only %d closed while the script runs", a, c)
	}
}
