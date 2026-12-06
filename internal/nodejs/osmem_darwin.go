//go:build darwin

package nodejs

import "golang.org/x/sys/unix"

// Memory as sysctl reports it on macOS. Node counts free plus speculative
// pages as free, so this does too.
func memTotalBytes() uint64 {
	v, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		return 0
	}
	return v
}

func memFreeBytes() uint64 {
	free, err := unix.SysctlUint32("vm.page_free_count")
	if err != nil {
		return 0
	}
	var speculative uint32
	if v, err := unix.SysctlUint32("vm.page_speculative_count"); err == nil {
		speculative = v
	}
	return uint64(free+speculative) * uint64(unix.Getpagesize())
}
