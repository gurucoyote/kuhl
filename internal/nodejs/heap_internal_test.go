package nodejs

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSessionHeapLimit(t *testing.T) {
	s, err := NewSession(SessionOptions{Filename: "[heap]", MaxJSHeapBytes: 16 << 20, Timeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	start := time.Now()
	_, err = s.RunBlock("heap", `const a = []; while (true) a.push("x".repeat(1024 * 1024));`)
	if err == nil || !strings.Contains(err.Error(), "heap limit") {
		t.Fatalf("expected heap limit error, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("heap watchdog took %v to stop the block", elapsed)
	}
}

func TestHeapLimitOffByDefault(t *testing.T) {
	for _, limit := range []int64{0, -1} {
		s, err := NewSession(SessionOptions{Filename: "[heap]", MaxJSHeapBytes: limit, Timeout: 5 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		v, err := s.RunBlock("ok", `return 6 * 7;`)
		s.Close()
		if err != nil || v.String() != "42" {
			t.Fatalf("limit %d: got %v, %v; want 42", limit, v, err)
		}
	}
}

func TestRunHeapLimit(t *testing.T) {
	out, err := os.CreateTemp(t.TempDir(), "heap-out")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	outPath := filepath.Join(filepath.Dir(out.Name()), "heap.log")
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatal(err)
	}
	code := Run(Options{
		Source:         `const a = []; while (true) a.push("x".repeat(1024 * 1024));`,
		Filename:       "[heap]",
		Stdout:         f,
		Stderr:         f,
		MaxJSHeapBytes: 16 << 20,
		Timeout:        10 * time.Second,
	})
	f.Close()
	data, _ := os.ReadFile(outPath)
	if code != 1 || !strings.Contains(string(data), "heap limit") {
		t.Fatalf("Run exit %d, output %q; want exit 1 naming the heap limit", code, string(data))
	}
}

// Garbage is not heap growth: a block whose live set stays small must survive
// even while it churns through many times the limit. A large live heap from
// before the block (held below) sets the collector's target far above the
// limit, so uncollected garbage alone would cross it.
func TestHeapLimitIgnoresGarbage(t *testing.T) {
	before := make([][]byte, 128)
	for i := range before {
		before[i] = make([]byte, 1<<20)
	}
	defer runtime.KeepAlive(before)
	s, err := NewSession(SessionOptions{Filename: "[heap]", MaxJSHeapBytes: 16 << 20, Timeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	v, err := s.RunBlock("garbage", `let keep = ""; let n = 0; const t0 = Date.now(); while (Date.now() - t0 < 1500) { keep = "y".repeat(1 << 20) + n++; } return n > 0;`)
	if err != nil || v.String() != "true" {
		t.Fatalf("garbage-only block: %v, %v; want true", v, err)
	}
}

// The known limit, pinned so no comment can claim otherwise: Go cannot tell
// which goroutine owns a heap byte, so the ceiling is process-wide. Live memory
// the host allocates while a block runs counts against that block.
func TestHeapLimitIsProcessWide(t *testing.T) {
	s, err := NewSession(SessionOptions{Filename: "[heap]", MaxJSHeapBytes: 16 << 20, Timeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var hold [][]byte
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 64; i++ {
			hold = append(hold, make([]byte, 1<<20))
			time.Sleep(5 * time.Millisecond)
		}
	}()
	_, err = s.RunBlock("idle", `const t0 = Date.now(); while (Date.now() - t0 < 1500); return 1;`)
	<-done
	if err == nil || !strings.Contains(err.Error(), "heap limit") {
		t.Fatalf("idle block with a 64 MiB host allocation: %v; the documented process-wide limit should have stopped it", err)
	}
	if len(hold) != 64 {
		t.Fatal("host allocation did not finish")
	}
}
