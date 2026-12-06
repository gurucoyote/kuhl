//go:build linux

package nodejs

// Memory as /proc reports it.
func memTotalBytes() uint64 { return uint64(meminfo("MemTotal")) * 1024 }
func memFreeBytes() uint64  { return uint64(meminfo("MemAvailable")) * 1024 }
