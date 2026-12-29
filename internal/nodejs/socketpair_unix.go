//go:build !windows

package nodejs

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

// startChild starts cmd with extra as its descriptors 3 and up.
func startChild(cmd *exec.Cmd, extra []*os.File) error {
	cmd.ExtraFiles = extra
	return cmd.Start()
}

// setProcessGroup puts the child in its own group, so a later kill reaches
// everything it started. Playwright starts Chromium detached for exactly this.
func setProcessGroup(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

// killGroup kills a whole process group.
func killGroup(pid int) error {
	return syscall.Kill(-pid, syscall.SIGKILL)
}

// signalGroup sends a named signal to the group.
func signalGroup(pid int, name string) error {
	sig, ok := signalByName(name)
	if !ok {
		return fmt.Errorf("unknown signal %q", name)
	}
	return syscall.Kill(-pid, sig)
}

// signalProcess sends a named signal to one process.
func signalProcess(p *os.Process, name string) error {
	sig, ok := signalByName(name)
	if !ok {
		return fmt.Errorf("unknown signal %q", name)
	}
	return p.Signal(sig)
}

// signalByName maps the names Node accepts.
func signalByName(name string) (syscall.Signal, bool) {
	switch name {
	case "SIGKILL", "KILL":
		return syscall.SIGKILL, true
	case "SIGTERM", "TERM":
		return syscall.SIGTERM, true
	case "SIGINT", "INT":
		return syscall.SIGINT, true
	case "SIGHUP", "HUP":
		return syscall.SIGHUP, true
	case "SIGQUIT", "QUIT":
		return syscall.SIGQUIT, true
	case "SIGSTOP", "STOP":
		return syscall.SIGSTOP, true
	case "SIGCONT", "CONT":
		return syscall.SIGCONT, true
	}
	return 0, false
}

// socketPair is one extra descriptor: the parent holds one end, the child the
// other. Both ends are readable and writable, which is what Playwright's CDP
// channel needs.
type socketPair struct {
	parent *os.File
	child  *os.File
	// closable: close the parent's copy of child right after Start. A pipe
	// reports EOF only when every write end is gone.
	closable bool
}

// readPipe is the read direction alone: the parent reads, the child writes.
func readPipe() (socketPair, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return socketPair{}, fmt.Errorf("pipe for stdio: %w", err)
	}
	return socketPair{parent: r, child: w, closable: true}, nil
}

// socketPairs makes n pairs for descriptors 3 and up.
func socketPairs(n int, forked bool) ([]socketPair, error) {
	out := make([]socketPair, 0, n)
	for i := 0; i < n; i++ {
		fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
		if err != nil {
			for _, p := range out {
				p.parent.Close()
				p.child.Close()
			}
			return nil, fmt.Errorf("socketpair for stdio[%d]: %w", 3+i, err)
		}
		out = append(out, socketPair{
			parent: os.NewFile(uintptr(fds[0]), fmt.Sprintf("stdio[%d]", 3+i)),
			child:  os.NewFile(uintptr(fds[1]), fmt.Sprintf("stdio[%d]-child", 3+i)),
		})
	}
	return out, nil
}

// inheritedFile wraps descriptor fd, which the parent left open for this process.
func inheritedFile(fd int, name string) *os.File { return os.NewFile(uintptr(fd), name) }
