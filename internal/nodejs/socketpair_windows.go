//go:build windows

package nodejs

import (
	"fmt"
	"os"
	"os/exec"
)

// The extra descriptors of a child (Playwright's CDP channel) have no portable
// Windows shape here: passing them needs a handle duplication that is a project
// of its own. The start is refused with a text that says so, instead of a child
// that starts and then hangs on a channel that is not there.
func socketPairs(n int) ([]socketPair, error) {
	return nil, fmt.Errorf("child_process: extra descriptors (stdio[3] and up) are not available on Windows in kuhl; Playwright's pipe transport needs --remote-debugging-port there")
}

type socketPair struct {
	parent *os.File
	child  *os.File
	// closable exists so the shared start code compiles here; on Windows the
	// pairs never come into being, socketPairs refuses first.
	closable bool
}

// readPipe belongs to the same start code and is refused like the pairs: the
// pipe that replaces descriptor 4 is only built after socketPairs succeeded.
func readPipe() (socketPair, error) {
	return socketPair{}, fmt.Errorf("child_process: extra descriptors (stdio[3] and up) are not available on Windows in kuhl; Playwright's pipe transport needs --remote-debugging-port there")
}

// setProcessGroup does nothing on Windows: there are no process groups to put
// the child into, and killGroup above already answers that it is unsupported.
func setProcessGroup(cmd *exec.Cmd) {}

func killGroup(pid int) error { return fmt.Errorf("kuhl: process groups are not supported on Windows") }

func signalGroup(pid int, name string) error {
	return fmt.Errorf("kuhl: process groups are not supported on Windows")
}

func signalProcess(p *os.Process, name string) error {
	if name == "SIGKILL" || name == "KILL" {
		return p.Kill()
	}
	return p.Signal(os.Interrupt)
}
