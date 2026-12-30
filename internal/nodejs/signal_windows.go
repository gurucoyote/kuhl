//go:build windows

package nodejs

import (
	"os"
	"os/exec"
)

// Windows has no Unix signals, no process groups and no wait status carrying a
// signal. What a script can still ask for is answered here, and the rest fails
// with a sentence instead of a build error: the same files build on both
// targets, which is what a Windows download needs.
//
// signalProcess and signalGroup for a single process already live in
// socketpair_windows.go; this file adds the parts that process_signals.go and
// childprocess.go reach for.

// signalFor maps the names a run uses onto what Windows has. SIGINT and SIGTERM
// both become os.Interrupt, which is what a console program gets on Ctrl-C;
// anything else stays unknown rather than being mapped to something that means
// a different thing.
func signalFor(name string) (os.Signal, bool) {
	switch name {
	case "SIGINT", "INT", "SIGTERM", "TERM":
		return os.Interrupt, true
	case "SIGKILL", "KILL":
		// No signal Windows has, but process.kill(pid, "SIGKILL") means "end
		// it", and that is what sendSignal does with it.
		return os.Kill, true
	}
	return nil, false
}

// sendSignal sends one signal to one pid. A negative pid (a process group) never
// arrives here: signalGroup answers it in socketpair_windows.go.
func sendSignal(pid int, sig os.Signal) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	// As on node for Windows: every named signal ends the process abruptly.
	return p.Kill()
}

// inOwnGroup reports whether the child was started in a group of its own. There
// are no process groups on Windows, so callers fall back to the child alone.
func inOwnGroup(cmd *exec.Cmd) bool { return false }

// signalOf reports the signal that ended a process. Windows has exit codes
// only, so the answer is always "no signal".
func signalOf(ps *os.ProcessState) (string, bool) { return "", false }
