package nodejs_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// TestNetServer starts testdata/net_echo.js, speaks to it over a real TCP
// connection and repeats the same exchange with node.
func TestNetServer(t *testing.T) {
	kuhl := startServer(t, nodeBin, "net_echo.js")
	want := talkTCP(t, kuhl)

	node, err := exec.LookPath("node")
	if err != nil {
		t.Log("node not installed: only kuhl is probed")
		return
	}
	if got := talkTCP(t, startServer(t, node, "net_echo.js")); got != want {
		t.Fatalf("kuhl and node disagree\n kuhl: %q\n node: %q", want, got)
	}
}

// TestTLSServer does the same over TLS with a certificate made for the test.
func TestTLSServer(t *testing.T) {
	dir := t.TempDir()
	crt := filepath.Join(dir, "cert.pem")
	key := filepath.Join(dir, "key.pem")
	makeCert(t, crt, key)
	env := []string{"TLS_CRT=" + crt, "TLS_KEY=" + key}

	kuhl := startServer(t, nodeBin, "net_tls.js", env...)
	want := talkTLS(t, kuhl)

	node, err := exec.LookPath("node")
	if err != nil {
		t.Log("node not installed: only kuhl is probed")
		return
	}
	if got := talkTLS(t, startServer(t, node, "net_tls.js", env...)); got != want {
		t.Fatalf("kuhl and node disagree\n kuhl: %q\n node: %q", want, got)
	}
}

func talkTCP(t *testing.T, port string) string {
	t.Helper()
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+port, 5*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	return exchange(t, conn)
}

func talkTLS(t *testing.T, port string) string {
	t.Helper()
	conn, err := tls.Dial("tcp", "127.0.0.1:"+port, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatalf("tls dial: %v", err)
	}
	defer conn.Close()
	return exchange(t, conn)
}

func exchange(t *testing.T, conn net.Conn) string {
	t.Helper()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte("hi")); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, 64)
	n, err := conn.Read(buf)
	if err != nil && err != io.EOF {
		t.Fatalf("read: %v", err)
	}
	return string(buf[:n])
}

// makeCert writes a self-signed certificate for 127.0.0.1. The test only needs
// a working handshake, not a trusted chain.
func makeCert(t *testing.T, crtPath, keyPath string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "kuhl test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("cert: %v", err)
	}
	if err := os.WriteFile(crtPath, pemBlock("CERTIFICATE", der), 0o600); err != nil {
		t.Fatalf("write cert: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	if err := os.WriteFile(keyPath, pemBlock("EC PRIVATE KEY", keyDER), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
}

func pemBlock(kind string, der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der})
}

// TestHTTPUpgrade sends a handshake with Connection: upgrade and expects the
// script's own 101, then the bytes it echoes on the same socket.
func TestHTTPUpgrade(t *testing.T) {
	want := upgradeTalk(t, startServer(t, nodeBin, "http_upgrade.js"))

	node, err := exec.LookPath("node")
	if err != nil {
		t.Log("node not installed: only kuhl is probed")
		return
	}
	if got := upgradeTalk(t, startServer(t, node, "http_upgrade.js")); got != want {
		t.Fatalf("kuhl and node disagree\n kuhl: %q\n node: %q", want, got)
	}
}

func upgradeTalk(t *testing.T, port string) string {
	t.Helper()
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+port, 5*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	req := "GET /ws HTTP/1.1\r\nHost: 127.0.0.1\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n"
	if _, err := conn.Write([]byte(req)); err != nil {
		t.Fatalf("write handshake: %v", err)
	}
	buf := make([]byte, 512)
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatalf("read 101: %v", err)
	}
	first := strings.SplitN(string(buf[:n]), "\r\n", 2)[0]
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatalf("write ping: %v", err)
	}
	n, err = conn.Read(buf)
	if err != nil {
		t.Fatalf("read echo: %v", err)
	}
	return first + "|" + string(buf[:n])
}

// TestNetClient runs net_client.js against a Go echo server and repeats it with
// node. The client side speaks to the echo server in the test, not to itself,
// so a wrong write path cannot be hidden by a matching wrong read path.
func TestNetClient(t *testing.T) {
	port, stop := echoServer(t, false)
	defer stop()
	want := runClient(t, nodeBin, "net_client.js", port)

	node, err := exec.LookPath("node")
	if err != nil {
		t.Log("node not installed: only kuhl is probed")
		return
	}
	if got := runClient(t, node, "net_client.js", port); got != want {
		t.Fatalf("kuhl and node disagree\n kuhl: %q\n node: %q", want, got)
	}
	if want != "got echo:ping" {
		t.Fatalf("unexpected answer %q", want)
	}
}

// TestTLSClient does the same through tls.connect with the test's certificate.
func TestTLSClient(t *testing.T) {
	dir := t.TempDir()
	crt := filepath.Join(dir, "cert.pem")
	key := filepath.Join(dir, "key.pem")
	makeCert(t, crt, key)
	port, stop := tlsEchoServer(t, crt, key)
	defer stop()

	want := runClient(t, nodeBin, "tls_client.js", port)
	node, err := exec.LookPath("node")
	if err != nil {
		t.Log("node not installed: only kuhl is probed")
		return
	}
	if got := runClient(t, node, "tls_client.js", port); got != want {
		t.Fatalf("kuhl and node disagree\n kuhl: %q\n node: %q", want, got)
	}
	if want != "got echo:ping" {
		t.Fatalf("unexpected answer %q", want)
	}
}

func runClient(t *testing.T, bin, script, port string) string {
	t.Helper()
	cmd := exec.Command(bin, script)
	cmd.Dir = testdata
	cmd.Env = append(os.Environ(), "PORT="+port)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", bin, script, err, out)
	}
	return strings.TrimSpace(string(out))
}

// echoServer answers every connection with "echo:" plus the bytes it got.
func echoServer(t *testing.T, useTLS bool) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	stop := func() { _ = ln.Close() }
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go echoConn(c)
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	return itoaTest(port), stop
}

func tlsEchoServer(t *testing.T, crt, key string) (string, func()) {
	t.Helper()
	pair, err := tls.LoadX509KeyPair(crt, key)
	if err != nil {
		t.Fatalf("load pair: %v", err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{pair}})
	if err != nil {
		t.Fatalf("tls listen: %v", err)
	}
	stop := func() { _ = ln.Close() }
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go echoConn(c)
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	return itoaTest(port), stop
}

func echoConn(c net.Conn) {
	defer c.Close()
	buf := make([]byte, 4096)
	for {
		n, err := c.Read(buf)
		if n > 0 {
			_, _ = c.Write(append([]byte("echo:"), buf[:n]...))
		}
		if err != nil {
			return
		}
	}
}

func itoaTest(v int) string { return fmt.Sprint(v) }

// TestDgram runs the UDP echo under kuhl and under node and compares the answer
// to one datagram.
func TestDgram(t *testing.T) {
	want := udpTalk(t, startServer(t, nodeBin, "dgram_echo.js"))
	node, err := exec.LookPath("node")
	if err != nil {
		t.Log("node not installed: only kuhl is probed")
		return
	}
	if got := udpTalk(t, startServer(t, node, "dgram_echo.js")); got != want {
		t.Fatalf("kuhl and node disagree\n kuhl: %q\n node: %q", want, got)
	}
	if want != "echo:ping" {
		t.Fatalf("unexpected answer %q", want)
	}
}

func udpTalk(t *testing.T, port string) string {
	t.Helper()
	addr, err := net.ResolveUDPAddr("udp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	conn, err := net.DialUDP("udp", nil, addr)
	if err != nil {
		t.Fatalf("dial udp: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, 64)
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return string(buf[:n])
}

// TestDNSParity compares dns lookups with node. The lines are sorted: the
// resolver answers in its own order, and that order is not part of the contract.
func TestDNSParity(t *testing.T) {
	got := runScript(t, nodeBin, "dns_probe.js")
	node, err := exec.LookPath("node")
	if err != nil {
		t.Log("node not installed: only kuhl is probed")
		return
	}
	want := runScript(t, node, "dns_probe.js")
	if got != want {
		t.Fatalf("kuhl and node disagree\n kuhl: %q\n node: %q", got, want)
	}
	for _, line := range strings.Split(want, "\n") {
		if strings.Contains(line, "ENOTFOUND") {
			return
		}
	}
	t.Fatalf("no ENOTFOUND in %q", want)
}

func runScript(t *testing.T, bin, script string) string {
	t.Helper()
	cmd := exec.Command(bin, script)
	cmd.Dir = testdata
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", bin, script, err, out)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

// TestDgramConnect sends through a connected socket, without a port on send.
func TestDgramConnect(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	for _, server := range []struct{ name, bin string }{{"kuhl", nodeBin}, {"node", node}} {
		port := startServerIn(t, server.bin, testdata, "dgram_echo.js")
		for _, client := range []struct{ name, bin string }{{"kuhl", nodeBin}, {"node", node}} {
			cmd := exec.Command(client.bin, "dgram_connect.js")
			cmd.Dir = testdata
			cmd.Env = append(os.Environ(), "PORT="+port)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%s client at %s server: %v\n%s", client.name, server.name, err, out)
			}
			if got := strings.TrimSpace(string(out)); got != "got echo:ping" {
				t.Fatalf("%s client at %s server: %q", client.name, server.name, got)
			}
		}
	}
}
