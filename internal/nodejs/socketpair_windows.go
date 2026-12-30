//go:build windows

package nodejs

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// startupInfo is STARTUPINFOW. The library types leave cbReserved2 and
// lpReserved2 blank, and those two carry the descriptors.
type startupInfo struct {
	cb                                                       uint32
	reserved, desktop, title                                 *uint16
	x, y, xSize, ySize, xChars, yChars, fillAttribute, flags uint32
	showWindow, cbReserved2                                  uint16
	reserved2                                                *byte
	stdin, stdout, stderr                                    windows.Handle
}

type startupInfoEx struct {
	startupInfo
	attributes *windows.ProcThreadAttributeList
}

var (
	kernel32           = windows.NewLazySystemDLL("kernel32.dll")
	procCreateProcess  = kernel32.NewProc("CreateProcessW")
	procGetStartupInfo = kernel32.NewProc("GetStartupInfoW")
)

// startChild starts cmd with extra as its C descriptors 3 and up. os/exec has no
// ExtraFiles on Windows, so with extra files this calls CreateProcess itself and
// passes the descriptor table in lpReserved2, as node does. The child gets these
// handles and no others. Afterwards cmd.Wait works as after cmd.Start.
func startChild(cmd *exec.Cmd, extra []*os.File) error {
	if len(extra) == 0 {
		return cmd.Start()
	}
	if cmd.Err != nil {
		return cmd.Err
	}
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer null.Close()

	// spawnChildFrom sets files only: a pipe end, an inherited stream, or nothing.
	files := []*os.File{null, null, null}
	if f, ok := cmd.Stdin.(*os.File); ok {
		files[0] = f
	}
	if f, ok := cmd.Stdout.(*os.File); ok {
		files[1] = f
	}
	if f, ok := cmd.Stderr.(*os.File); ok {
		files[2] = f
	}
	// The pipe ends of the child close here either way, or no EOF ever arrives.
	defer func() {
		for i, f := range files {
			if f != null && (i > 2 || f != []*os.File{os.Stdin, os.Stdout, os.Stderr}[i]) {
				f.Close()
			}
		}
	}()
	files = append(files, extra...)

	self := windows.CurrentProcess()
	handles := make([]windows.Handle, len(files))
	for i, f := range files {
		if err := windows.DuplicateHandle(self, windows.Handle(f.Fd()), self, &handles[i], 0, true, windows.DUPLICATE_SAME_ACCESS); err != nil {
			return fmt.Errorf("stdio[%d]: %w", i, err)
		}
		defer windows.CloseHandle(handles[i])
	}
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return err
	}
	defer attrs.Delete()
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), uintptr(len(handles))*unsafe.Sizeof(handles[0])); err != nil {
		return err
	}

	path, err := windows.UTF16PtrFromString(cmd.Path)
	if err != nil {
		return err
	}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(cmd.Args))
	if err != nil {
		return err
	}
	var dir *uint16
	if cmd.Dir != "" {
		if dir, err = windows.UTF16PtrFromString(cmd.Dir); err != nil {
			return err
		}
	}
	var env []uint16
	for _, kv := range cmd.Environ() {
		u, err := windows.UTF16FromString(kv)
		if err != nil {
			return err
		}
		env = append(env, u...)
	}
	env = append(env, 0, 0)

	table := crtTable(handles)
	si := &startupInfoEx{attributes: attrs.List()}
	si.cb = uint32(unsafe.Sizeof(*si))
	si.flags = windows.STARTF_USESTDHANDLES
	si.stdin, si.stdout, si.stderr = handles[0], handles[1], handles[2]
	si.cbReserved2 = uint16(len(table))
	si.reserved2 = &table[0]
	var pi windows.ProcessInformation
	ok, _, callErr := procCreateProcess.Call(
		uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(line)), 0, 0, 1,
		windows.CREATE_UNICODE_ENVIRONMENT|windows.EXTENDED_STARTUPINFO_PRESENT,
		uintptr(unsafe.Pointer(&env[0])), uintptr(unsafe.Pointer(dir)),
		uintptr(unsafe.Pointer(si)), uintptr(unsafe.Pointer(&pi)))
	runtime.KeepAlive(files)
	runtime.KeepAlive(handles)
	runtime.KeepAlive(table)
	if ok == 0 {
		return &os.PathError{Op: "fork/exec", Path: cmd.Path, Err: callErr}
	}
	windows.CloseHandle(pi.Thread)
	// The process handle stays open until FindProcess has its own: the pid cannot
	// be reused before that.
	defer windows.CloseHandle(pi.Process)
	cmd.Process, err = os.FindProcess(int(pi.ProcessId))
	if err != nil {
		_ = windows.TerminateProcess(pi.Process, 1)
	}
	return err
}

// crtTable is the descriptor table the C runtime of the child reads at start: a
// count, one flag byte per descriptor, then the handles, unaligned.
func crtTable(handles []windows.Handle) []byte {
	const open, pipe, device = 0x01, 0x08, 0x40
	size := int(unsafe.Sizeof(handles[0]))
	table := make([]byte, 4, 4+len(handles)*(1+size))
	table[0] = byte(len(handles))
	for _, h := range handles {
		flags := byte(open)
		switch t, _ := windows.GetFileType(h); t {
		case windows.FILE_TYPE_PIPE:
			flags |= pipe
		case windows.FILE_TYPE_CHAR:
			flags |= device
		}
		table = append(table, flags)
	}
	for _, h := range handles {
		for i := range size {
			table = append(table, byte(uint64(h)>>(8*i)))
		}
	}
	return table
}

// inheritedFile wraps descriptor fd from the table the parent passed (crtTable),
// or returns nil when there is none: Go does not read that table itself.
func inheritedFile(fd int, name string) *os.File {
	var si startupInfo
	procGetStartupInfo.Call(uintptr(unsafe.Pointer(&si)))
	if si.reserved2 == nil {
		return nil
	}
	h, ok := crtHandle(unsafe.Slice(si.reserved2, si.cbReserved2), fd)
	if !ok {
		return nil
	}
	return os.NewFile(uintptr(h), name)
}

// crtHandle reads one open descriptor from a crtTable.
func crtHandle(table []byte, fd int) (windows.Handle, bool) {
	size := int(unsafe.Sizeof(windows.Handle(0)))
	if len(table) < 4 || fd < 0 {
		return 0, false
	}
	n := int(binary.LittleEndian.Uint32(table))
	at := 4 + n + fd*size
	if fd >= n || at+size > len(table) || table[4+fd]&0x01 == 0 {
		return 0, false
	}
	var h uint64
	for i := range size {
		h |= uint64(table[at+i]) << (8 * i)
	}
	return windows.Handle(h), true
}

type socketPair struct {
	parent *os.File
	child  *os.File
	// closable marks the read direction; startChild closes every child end.
	closable bool
}

// socketPairs makes n two-way pipes for descriptors 3 and up. An anonymous pipe
// runs one way only, so these are named. The parent's end is overlapped: on a
// synchronous handle a waiting read would block every write. In a fork the same
// holds for the child's end of the channel; a browser expects a synchronous one.
func socketPairs(n int, forked bool) (pairs []socketPair, err error) {
	defer func() {
		if err != nil {
			for _, p := range pairs {
				p.parent.Close()
				p.child.Close()
			}
			pairs = nil
		}
	}()
	for i := range n {
		name := `\\.\pipe\kuhl-` + rand.Text()
		p, err := windows.UTF16PtrFromString(name)
		if err != nil {
			return pairs, err
		}
		parent, err := windows.CreateNamedPipe(p,
			windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
			windows.PIPE_TYPE_BYTE|windows.PIPE_REJECT_REMOTE_CLIENTS, 1, 65536, 65536, 0, nil)
		if err != nil {
			return pairs, fmt.Errorf("pipe for stdio[%d]: %w", 3+i, err)
		}
		var flags uint32
		if forked && i == 0 {
			flags = windows.FILE_FLAG_OVERLAPPED
		}
		child, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, flags, 0)
		if err != nil {
			windows.CloseHandle(parent)
			return pairs, fmt.Errorf("pipe for stdio[%d]: %w", 3+i, err)
		}
		pairs = append(pairs, socketPair{
			parent: os.NewFile(uintptr(parent), name),
			child:  os.NewFile(uintptr(child), name),
		})
	}
	return pairs, nil
}

// readPipe is the read direction alone: the parent reads, the child writes.
func readPipe() (socketPair, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return socketPair{}, fmt.Errorf("pipe for stdio: %w", err)
	}
	return socketPair{parent: r, child: w, closable: true}, nil
}

// setProcessGroup does nothing on Windows: there are no process groups to put
// the child into, and killGroup above already answers that it is unsupported.
func setProcessGroup(cmd *exec.Cmd) {}

func killGroup(pid int) error { return fmt.Errorf("kuhl: process groups are not supported on Windows") }

func signalGroup(pid int, name string) error {
	return fmt.Errorf("kuhl: process groups are not supported on Windows")
}

// signalProcess ends the process, whatever signal the script named. Node does
// the same on Windows: there are no Unix signals, the argument is ignored and
// the process is killed abruptly (a default child.kill() used to leave the
// child alive here, and with it the whole run).
func signalProcess(p *os.Process, name string) error {
	return p.Kill()
}
