//go:build !windows

package nodejs

import (
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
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

// sendSignal sends one signal to one pid. A negative pid never arrives here:
// killProcess answers that with signalGroup.
func sendSignal(pid int, sig os.Signal) error {
	return syscall.Kill(pid, sig.(syscall.Signal))
}

// inOwnGroup reports whether the child was started detached, in a group of its
// own, so a kill reaches everything it started.
func inOwnGroup(cmd *exec.Cmd) bool {
	return cmd.SysProcAttr != nil && cmd.SysProcAttr.Setpgid
}

// signalOf reports the signal that ended a process, for the exit event.
func signalOf(ps *os.ProcessState) (string, bool) {
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return unix.SignalName(ws.Signal()), true
	}
	return "", false
}
