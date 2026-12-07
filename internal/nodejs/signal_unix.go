//go:build !windows

package nodejs

import (
	"os"
	"syscall"
)

// signalFor turns a name into a signal. Only the ones a run needs are here:
// the four Playwright listens to, plus the ones kill uses.
func signalFor(name string) (os.Signal, bool) {
	switch name {
	case "SIGINT", "INT":
		return syscall.SIGINT, true
	case "SIGTERM", "TERM":
		return syscall.SIGTERM, true
	case "SIGHUP", "HUP":
		return syscall.SIGHUP, true
	case "SIGQUIT", "QUIT":
		return syscall.SIGQUIT, true
	case "SIGKILL", "KILL":
		return syscall.SIGKILL, true
	case "SIGUSR1", "SIGUSR2":
		if name == "SIGUSR1" {
			return syscall.SIGUSR1, true
		}
		return syscall.SIGUSR2, true
	}
	return nil, false
}
