//go:build windows

package nodejs

import (
	"net"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// serviceFilePaths points at the Windows copy of the port list.
func serviceFilePaths() []string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return []string{filepath.Join(root, "System32", "drivers", "etc", "services")}
}

// resolvConfServers asks the adapter list, the source node uses on Windows:
// there is no /etc/resolv.conf there, and the empty list made dns.setServers
// reject the value dns.getServers had just handed out.
func resolvConfServers() []string {
	const flags = windows.GAA_FLAG_SKIP_ANYCAST | windows.GAA_FLAG_SKIP_MULTICAST |
		windows.GAA_FLAG_SKIP_FRIENDLY_NAME
	out := []string{}
	seen := map[string]bool{}
	size := uint32(15 * 1024)
	for attempt := 0; attempt < 4; attempt++ {
		buf := make([]byte, size)
		addrs := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, flags, 0, addrs, &size)
		if err == windows.ERROR_BUFFER_OVERFLOW {
			continue // size now holds what the list needs
		}
		if err != nil {
			return []string{}
		}
		for a := addrs; a != nil; a = a.Next {
			if a.OperStatus != windows.IfOperStatusUp {
				continue
			}
			for d := a.FirstDnsServerAddress; d != nil; d = d.Next {
				ip := sockaddrIP(d.Address.Sockaddr, d.Address.SockaddrLength)
				if ip == nil {
					continue
				}
				// Node reads GetNetworkParams/FIXED_INFO on Windows, whose
				// IP_ADDR_STRING list holds IPv4 only; the adapter list also
				// carries the site-local IPv6 servers (fec0:0:0:ffff::1..3),
				// which dns.getServers() never shows there. Measured on the
				// Windows runner: kuhl four entries, node one.
				if ip.To4() == nil {
					continue
				}
				s := ip.String()
				if s == "" || seen[s] {
					continue
				}
				seen[s] = true
				out = append(out, s)
			}
		}
		return out
	}
	return out
}

// sockaddrIP turns a socket address of the adapter list into its IP: the
// family sits in the first two bytes and the length says how much is valid.
// RawSockaddrAny pads to 14 bytes, so an IPv6 address is copied through the
// sized struct instead of indexed.
func sockaddrIP(sa *syscall.RawSockaddrAny, length int32) net.IP {
	if sa == nil || length <= 0 {
		return nil
	}
	b := unsafe.Slice((*byte)(unsafe.Pointer(sa)), int(length))
	switch *(*uint16)(unsafe.Pointer(sa)) {
	case windows.AF_INET:
		var in syscall.RawSockaddrInet4
		if len(b) < int(unsafe.Sizeof(in)) {
			return nil
		}
		copy(unsafe.Slice((*byte)(unsafe.Pointer(&in)), unsafe.Sizeof(in)), b)
		return net.IP(in.Addr[:])
	case windows.AF_INET6:
		var in syscall.RawSockaddrInet6
		if len(b) < int(unsafe.Sizeof(in)) {
			return nil
		}
		copy(unsafe.Slice((*byte)(unsafe.Pointer(&in)), unsafe.Sizeof(in)), b)
		return net.IP(in.Addr[:])
	}
	return nil
}
