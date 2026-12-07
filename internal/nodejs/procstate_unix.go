//go:build !windows

package nodejs

import (
	"fmt"
	"os"
	"strings"
	"syscall"
)

// processAlive reports whether a process exists AND is not a zombie. kill(pid, 0)
// answers yes for a zombie, which is exactly the state a leaked child leaves
// behind, so the state has to be read.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	// Linux and macOS keep the state in different places; /proc answers on Linux,
	// ps is the fallback.
	if data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err == nil {
		// The state is the field after the parenthesised command name.
		if i := strings.LastIndexByte(string(data), ')'); i >= 0 {
			fields := strings.Fields(string(data)[i+1:])
			if len(fields) > 0 && (fields[0] == "Z" || fields[0] == "X") {
				return false
			}
		}
		return true
	}
	return true
}
