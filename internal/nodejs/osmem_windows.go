//go:build windows

package nodejs

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// memoryStatusEx is MEMORYSTATUSEX; x/sys/windows has no wrapper for it.
type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

var procGlobalMemoryStatusEx = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

// memoryStatus is the same call Node uses: GlobalMemoryStatusEx.
func memoryStatus() (memoryStatusEx, bool) {
	var m memoryStatusEx
	m.Length = uint32(unsafe.Sizeof(m))
	r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m)))
	if r == 0 {
		return m, false
	}
	return m, true
}

func memTotalBytes() uint64 {
	m, ok := memoryStatus()
	if !ok {
		return 0
	}
	return m.TotalPhys
}

func memFreeBytes() uint64 {
	m, ok := memoryStatus()
	if !ok {
		return 0
	}
	return m.AvailPhys
}
