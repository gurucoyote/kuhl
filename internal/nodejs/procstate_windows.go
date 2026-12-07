//go:build windows

package nodejs

import "os"

// processAlive on Windows: FindProcess succeeds for any pid, so the answer comes
// from opening the handle. The child tests that use this skip on Windows, where
// process groups are not available either.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Signal(os.Signal(nil)) == nil
}
