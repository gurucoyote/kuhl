package nodejs

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// TestConcurrentRunsKeepTheirStreams: an embedding host may run several scripts
// at once (akmesh serves scripts from one process). Every run has its own
// streams and its own exit code, and -race must stay quiet about the process
// state that used to be a package variable.
func TestConcurrentRunsKeepTheirStreams(t *testing.T) {
	const n = 8
	dir := t.TempDir()
	results := make([]int, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			f, err := os.Create(filepath.Join(dir, fmt.Sprintf("out%d", i)))
			if err != nil {
				t.Errorf("create output %d: %v", i, err)
				return
			}
			defer f.Close()
			src := fmt.Sprintf("process.stdout.write('run%d'); process.exitCode = %d;", i, i)
			results[i] = Run(Options{Source: src, Filename: "[eval]", Stdout: f, Stderr: f})
		}(i)
	}
	wg.Wait()
	for i := 0; i < n; i++ {
		b, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("out%d", i)))
		if err != nil {
			t.Fatalf("read output %d: %v", i, err)
		}
		if want := fmt.Sprintf("run%d", i); string(b) != want {
			t.Errorf("run %d wrote %q, want %q", i, string(b), want)
		}
		if results[i] != i {
			t.Errorf("run %d exit code %d, want %d", i, results[i], i)
		}
	}
}
