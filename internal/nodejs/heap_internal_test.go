package nodejs

import (
	"os"
	"path/filepath"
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
