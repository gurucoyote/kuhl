//go:build !windows

package nodejs

import (
	"os"
	"strings"
)

// resolvConfServers reads the nameservers the way node's dns.getServers reports
// them; an empty list when the file is missing.
func resolvConfServers() []string {
	b, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		return []string{}
	}
	out := []string{}
	for _, line := range strings.Split(string(b), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "nameserver" {
			continue
		}
		ip := fields[1]
		if strings.Contains(ip, ":") {
			ip = "[" + ip + "]"
		}
		out = append(out, ip)
	}
	return out
}
