package nodejs

// dns on Go's resolver. The module stays JavaScript (dns.js keeps node's
// signatures); the lookups run here, on the loop through host.Go, so a slow name
// never blocks a script.
//
// Bridge: globalThis.__kuhlDns
//
//	lookup(host, family, all, cb)      cb(err, [{address, family}])
//	resolve(host, type, servers, cb)   cb(err, records)
//	reverse(ip, servers, cb)           cb(err, [names])
//	servers()                          ["10.0.2.3"]
//
// Node's error shape (code, syscall, hostname) is kept: libraries branch on
// err.code === "ENOTFOUND", not on the message.

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/eventloop"
)

// dnsServers holds the list set by dns.setServers; empty means the resolver
// reads /etc/resolv.conf as usual.
var dnsServers struct {
	sync.Mutex
	list []string
}

// dnsSystem answers the calls node sends to getaddrinfo/getnameinfo, which
// never consult dns.setServers; only resolve and reverse do.
func dnsSystem() *net.Resolver { return net.DefaultResolver }

// dnsResolver answers from the configured servers, or from Go's default one.
func dnsResolver() *net.Resolver {
	dnsServers.Lock()
	list := append([]string(nil), dnsServers.list...)
	dnsServers.Unlock()
	return dnsResolverFor(list)
}

// dnsResolverFor is the same resolver over a given server list. A Resolver
// instance carries its own list, so it must not read the global one.
func dnsResolverFor(list []string) *net.Resolver {
	if len(list) == 0 {
		return net.DefaultResolver
	}
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			var d net.Dialer
			// A server without a port gets 53 here, once, at the dial.
			target := list[0]
			if _, _, err := net.SplitHostPort(target); err != nil {
				target = net.JoinHostPort(strings.Trim(target, "[]"), "53")
			}
			return d.DialContext(ctx, "udp", target)
		},
	}
}

func installDNS(rt *goja.Runtime) {
	_ = rt.Set("__kuhlDns", map[string]any{
		"lookup": func(call goja.FunctionCall) goja.Value {
			host := arg(call, 0).String()
			family := int(call.Argument(1).ToInteger())
			all := call.Argument(2).ToBoolean()
			cb, _ := goja.AssertFunction(call.Argument(3))
			runDNS(rt, cb, func() (any, error) {
				return dnsLookupValue(host, family, all)
			})
			return goja.Undefined()
		},
		"resolve": func(call goja.FunctionCall) goja.Value {
			host := arg(call, 0).String()
			rrtype := strings.ToUpper(arg(call, 1).String())
			servers := dnsServerList(rt, call.Argument(2))
			cb, _ := goja.AssertFunction(call.Argument(3))
			runDNS(rt, cb, func() (any, error) {
				return dnsResolveValue(host, rrtype, servers)
			})
			return goja.Undefined()
		},
		"reverse": func(call goja.FunctionCall) goja.Value {
			ip := arg(call, 0).String()
			servers := dnsServerList(rt, call.Argument(1))
			cb, _ := goja.AssertFunction(call.Argument(2))
			runDNS(rt, cb, func() (any, error) {
				names, err := dnsResolverFor(servers).LookupAddr(dnsContext(), ip)
				if err != nil {
					return nil, err
				}
				for i := range names {
					names[i] = strings.TrimSuffix(names[i], ".")
				}
				return names, nil
			})
			return goja.Undefined()
		},
		"servers": func(goja.FunctionCall) goja.Value {
			dnsServers.Lock()
			list := append([]string(nil), dnsServers.list...)
			dnsServers.Unlock()
			if len(list) > 0 {
				return rt.ToValue(list)
			}
			return rt.ToValue(resolvConfServers())
		},
		"setServers": func(call goja.FunctionCall) goja.Value {
			// getServers hands out a []string through goja, a script often an
			// []any; both have to pass.
			var raw []any
			switch v := call.Argument(0).Export().(type) {
			case []any:
				raw = v
			case []string:
				for _, s := range v {
					raw = append(raw, s)
				}
			default:
				panic(rt.NewTypeError("dns.setServers needs an array of addresses"))
			}
			list := make([]string, 0, len(raw))
			for _, v := range raw {
				// The list keeps what the script wrote - node's getServers
				// answers the same way - and the port is added when dialling.
				ip := strings.TrimSpace(fmt.Sprint(v))
				if _, _, err := net.SplitHostPort(ip); err != nil {
					if net.ParseIP(strings.Trim(ip, "[]")) == nil {
						panic(rt.NewTypeError("dns.setServers: not an address: " + fmt.Sprint(v)))
					}
				}
				list = append(list, ip)
			}
			dnsServers.Lock()
			dnsServers.list = list
			dnsServers.Unlock()
			return goja.Undefined()
		},
		"lookupService": func(call goja.FunctionCall) goja.Value {
			ip := arg(call, 0).String()
			port := int(call.Argument(1).ToInteger())
			cb, _ := goja.AssertFunction(call.Argument(2))
			runDNS(rt, cb, func() (any, error) {
				names, err := dnsSystem().LookupAddr(dnsContext(), ip)
				if err != nil {
					return nil, err
				}
				host := ""
				if len(names) > 0 {
					host = strings.TrimSuffix(names[0], ".")
				}
				return []any{host, serviceName(port)}, nil
			})
			return goja.Undefined()
		},
	})
}

// runDNS answers on the loop; the callback form of node is asynchronous, so a
// script that waits for it always gets the answer after its own call returned.
// runDNS runs fn off the loop and hands its result back on the loop. fn must
// return plain Go values: calling rt.ToValue from the worker goroutine touches
// goja's method cache while the loop reads it, and Go dies with "concurrent map
// read and map write".
func runDNS(rt *goja.Runtime, cb goja.Callable, fn func() (any, error)) {
	host := hostOf(rt)
	// A lookup is a handle the way a socket is: node keeps the process alive
	// until the answer is delivered. Without this keep timer kuhl exits while
	// the resolver is still working and the callback never runs.
	var keep *eventloop.Interval
	if host != nil {
		keep = host.loop.SetInterval(func(*goja.Runtime) {}, 50*time.Millisecond)
	}
	deliver := func(val any, err error) {
		if host == nil {
			return
		}
		host.Go(func(rt *goja.Runtime) {
			if keep != nil {
				host.loop.ClearInterval(keep)
			}
			if cb == nil {
				return
			}
			if err != nil {
				if _, e := cb(goja.Undefined(), dnsErrorValue(rt, err)); e != nil {
					panic(e)
				}
				return
			}
			var jsVal goja.Value = goja.Null()
			if val != nil {
				jsVal = rt.ToValue(val)
			}
			if _, e := cb(goja.Undefined(), goja.Null(), jsVal); e != nil {
				panic(e)
			}
		})
	}
	go func() {
		v, err := fn()
		deliver(v, err)
	}()
}

func dnsContext() context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	_ = cancel // the resolver's own deadline covers the call
	return ctx
}

func dnsLookupValue(host string, family int, all bool) (any, error) {
	addrs, err := dnsSystem().LookupIPAddr(dnsContext(), host)
	if err != nil {
		return nil, err
	}
	// Maps, not a struct: goja exposes struct fields under their Go names, and
	// node's objects are lower case.
	var out []map[string]any
	for _, a := range addrs {
		fam := 6
		if a.IP.To4() != nil {
			fam = 4
		}
		if family == 4 && fam != 4 || family == 6 && fam != 6 {
			continue
		}
		out = append(out, map[string]any{"address": a.IP.String(), "family": fam})
	}
	if len(out) == 0 {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	if all {
		return out, nil
	}
	// Node's short form: (err, address, family). The module splits this again.
	return []any{out[0]["address"], out[0]["family"]}, nil
}

// dnsServerList reads the optional per-call server list: a Resolver instance
// passes its own, the module functions pass null for the global list.
func dnsServerList(rt *goja.Runtime, v goja.Value) []string {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	obj := v.ToObject(rt)
	if obj == nil {
		return nil
	}
	length := int(obj.Get("length").ToInteger())
	out := make([]string, 0, length)
	for i := 0; i < length; i++ {
		out = append(out, obj.Get(fmt.Sprint(i)).String())
	}
	return out
}

func dnsResolveValue(host, rrtype string, servers []string) (any, error) {
	res := dnsResolverFor(servers)
	ctx := dnsContext()
	switch rrtype {
	case "A", "AAAA":
		ips, err := res.LookupIP(ctx, rrtypeToNetwork(rrtype), host)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(ips))
		for _, ip := range ips {
			out = append(out, ip.String())
		}
		return out, nil
	case "CNAME":
		cname, err := res.LookupCNAME(ctx, host)
		if err != nil {
			return nil, err
		}
		return []string{strings.TrimSuffix(cname, ".")}, nil
	case "NS":
		ns, err := res.LookupNS(ctx, host)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(ns))
		for _, n := range ns {
			out = append(out, n.Host)
		}
		return out, nil
	case "MX":
		mx, err := res.LookupMX(ctx, host)
		if err != nil {
			return nil, err
		}
		out := make([]map[string]any, 0, len(mx))
		for _, m := range mx {
			out = append(out, map[string]any{"exchange": m.Host, "priority": m.Pref})
		}
		return out, nil
	case "TXT":
		txt, err := res.LookupTXT(ctx, host)
		if err != nil {
			return nil, err
		}
		// Node answers [[chunk, chunk], ...]; Go joins the chunks of one record.
		out := make([][]string, 0, len(txt))
		for _, t := range txt {
			out = append(out, []string{t})
		}
		return out, nil
	case "SRV":
		_, srv, err := res.LookupSRV(ctx, "", "", host)
		if err != nil {
			return nil, err
		}
		out := make([]map[string]any, 0, len(srv))
		for _, s := range srv {
			out = append(out, map[string]any{
				"name": s.Target, "port": s.Port, "priority": s.Priority, "weight": s.Weight,
			})
		}
		return out, nil
	case "PTR":
		names, err := res.LookupAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		for i := range names {
			names[i] = strings.TrimSuffix(names[i], ".")
		}
		return names, nil
	case "SOA":
		// Go has no SOA lookup; the record is rare in application code.
		return nil, fmt.Errorf("dns.resolve SOA is not supported in kuhl")
	default:
		return nil, fmt.Errorf("dns.resolve %s is not supported in kuhl", rrtype)
	}
}

func rrtypeToNetwork(rrtype string) string {
	if rrtype == "AAAA" {
		return "ip6"
	}
	return "ip4"
}

// dnsErrorValue is node's error shape: code, errno, syscall, hostname.
func dnsErrorValue(rt *goja.Runtime, err error) goja.Value {
	code := "ENOTFOUND"
	errno := -2
	syscall := "getaddrinfo"
	if de, ok := err.(*net.DNSError); ok {
		switch {
		case de.IsTimeout:
			code, errno, syscall = "ETIMEOUT", -3, "getaddrinfo"
		case de.IsNotFound || strings.Contains(strings.ToLower(de.Err), "no such host"):
			// Before IsTemporary: a missing name can carry both flags, and
			// node reports ENOTFOUND for it.
			code, errno = "ENOTFOUND", -2
		case de.IsTemporary:
			code, errno, syscall = "EAI_AGAIN", -3, "getaddrinfo"
		}
	}
	v := rt.NewGoError(err)
	o := v.ToObject(rt)
	_ = o.Set("code", code)
	_ = o.Set("errno", errno)
	_ = o.Set("syscall", syscall)
	return o
}

// serviceName turns a port into its service name the way /etc/services lists
// it; node's lookupService asks the OS for the same and falls back to the
// number. Windows keeps the list elsewhere, and a host may have none at all,
// so the well-known ports are also carried here.
func serviceName(port int) string {
	var b []byte
	for _, path := range serviceFilePaths() {
		var err error
		if b, err = os.ReadFile(path); err == nil {
			break
		}
		b = nil
	}
	if b != nil {
		want := fmt.Sprint(port)
		for _, line := range strings.Split(string(b), "\n") {
			if i := strings.Index(line, "#"); i >= 0 {
				line = line[:i]
			}
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			pp := strings.Split(fields[1], "/")
			if len(pp) == 2 && pp[0] == want {
				return fields[0]
			}
		}
	}
	if name, ok := wellKnownServices[port]; ok {
		return name
	}
	return fmt.Sprint(port)
}

// wellKnownServices holds the ports scripts ask about; /etc/services wins when
// it is there.
var wellKnownServices = map[int]string{
	7: "echo", 20: "ftp-data", 21: "ftp", 22: "ssh", 23: "telnet",
	25: "smtp", 43: "whois", 53: "domain", 67: "bootps", 68: "bootpc",
	69: "tftp", 80: "http", 88: "kerberos", 110: "pop3", 111: "sunrpc",
	119: "nntp", 123: "ntp", 135: "msrpc", 137: "netbios-ns", 138: "netbios-dgm",
	139: "netbios-ssn", 143: "imap", 161: "snmp", 162: "snmptrap", 179: "bgp",
	389: "ldap", 443: "https", 445: "microsoft-ds", 465: "smtps", 514: "shell",
	515: "printer", 587: "submission", 631: "ipp", 636: "ldaps", 993: "imaps",
	995: "pop3s", 1080: "socks", 1194: "openvpn", 1433: "ms-sql-s", 1723: "pptp",
	1883: "mqtt", 2049: "nfs", 3306: "mysql", 3389: "ms-wbt-server", 5060: "sip",
	5222: "xmpp-client", 5269: "xmpp-server", 5432: "postgresql", 5672: "amqp",
	5900: "rfb", 6379: "redis", 8080: "http-alt", 8443: "https-alt", 9090: "zeus-admin",
}
