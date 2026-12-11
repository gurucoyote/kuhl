package nodejs

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
)

// TestServersCloseWithTheirRun: a server a script leaves open is closed when
// the run ends, so a second run in the same process can listen on the same
// port, and the server's state is not kept.
func TestServersCloseWithTheirRun(t *testing.T) {
	free := func(network string) int {
		if network == "udp" {
			c, err := net.ListenPacket("udp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			return c.LocalAddr().(*net.UDPAddr).Port
		}
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		return l.Addr().(*net.TCPAddr).Port
	}
	cases := map[string]struct{ network, src string }{
		"http":  {"tcp", "require('http').createServer(() => {}).listen(%d, '127.0.0.1', () => process.exit(0))"},
		"net":   {"tcp", "require('net').createServer(() => {}).listen(%d, '127.0.0.1', () => process.exit(0))"},
		"dgram": {"udp", "require('dgram').createSocket('udp4').bind(%d, '127.0.0.1', () => process.exit(0))"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f, err := os.Create(filepath.Join(t.TempDir(), "out"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			src := fmt.Sprintf(c.src, free(c.network))
			for i := 0; i < 2; i++ {
				if code := Run(Options{Source: src, Filename: "[eval]", Stdout: f, Stderr: f}); code != 0 {
					out, _ := os.ReadFile(f.Name())
					t.Fatalf("run %d: code %d: %s", i+1, code, out)
				}
			}
		})
	}
	serverStates.Lock()
	n := len(serverStates.m)
	serverStates.Unlock()
	if n != 0 {
		t.Fatalf("%d server states left after the runs", n)
	}
}

// TestBootProgramsAreShared: the bootstrap scripts are compiled once and the
// same programs serve every runtime; two runs in one process both work.
func TestBootProgramsAreShared(t *testing.T) {
	// Two calls must hand out the same program: bootPrograms is a
	// sync.OnceValue, and the pointer is the proof it compiled once.
	first := bootPrograms()["bootstrap"]
	if first == nil {
		t.Fatal("no bootstrap program")
	}
	if second := bootPrograms()["bootstrap"]; first != second {
		t.Fatal("bootstrap compiled twice")
	}
	f, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for i := 0; i < 2; i++ {
		if code := Run(Options{Source: "console.log(typeof EventTarget, typeof AbortController)", Filename: "[eval]", Stdout: f, Stderr: f}); code != 0 {
			t.Fatalf("run %d: code %d", i+1, code)
		}
	}
	out, _ := os.ReadFile(f.Name())
	if string(out) != "function function\nfunction function\n" {
		t.Fatalf("output %q", out)
	}
}
