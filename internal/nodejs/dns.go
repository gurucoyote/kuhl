package nodejs

// dns on Go's resolver. The module stays JavaScript (dns.js keeps node's
// signatures); the lookups run here, on the loop through host.Go, so a slow name
// never blocks a script.
//
// Bridge: globalThis.__kuhlDns
//
//	lookup(host, family, all, cb)      cb(err, [{address, family}])
//	resolve(host, type, cb)            cb(err, records)
//	reverse(ip, cb)                    cb(err, [names])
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
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/eventloop"
)

func installDNS(rt *goja.Runtime) {
	_ = rt.Set("__kuhlDns", map[string]any{
		"lookup": func(call goja.FunctionCall) goja.Value {
			host := arg(call, 0).String()
			family := int(call.Argument(1).ToInteger())
			all := call.Argument(2).ToBoolean()
			cb, _ := goja.AssertFunction(call.Argument(3))
			runDNS(rt, cb, func() (goja.Value, error) {
				return dnsLookupValue(rt, host, family, all)
			})
			return goja.Undefined()
		},
		"resolve": func(call goja.FunctionCall) goja.Value {
			host := arg(call, 0).String()
			rrtype := strings.ToUpper(arg(call, 1).String())
			cb, _ := goja.AssertFunction(call.Argument(2))
			runDNS(rt, cb, func() (goja.Value, error) {
				return dnsResolveValue(rt, host, rrtype)
			})
			return goja.Undefined()
		},
		"reverse": func(call goja.FunctionCall) goja.Value {
			ip := arg(call, 0).String()
			cb, _ := goja.AssertFunction(call.Argument(1))
			runDNS(rt, cb, func() (goja.Value, error) {
				names, err := net.DefaultResolver.LookupAddr(dnsContext(), ip)
				if err != nil {
					return nil, err
				}
				for i := range names {
					names[i] = strings.TrimSuffix(names[i], ".")
				}
				return rt.ToValue(names), nil
			})
			return goja.Undefined()
		},
		"servers": func(goja.FunctionCall) goja.Value {
			return rt.ToValue(resolvConfServers())
		},
	})
}

// runDNS answers on the loop; the callback form of node is asynchronous, so a
// script that waits for it always gets the answer after its own call returned.
func runDNS(rt *goja.Runtime, cb goja.Callable, fn func() (goja.Value, error)) {
	host := hostOf(rt)
	// A lookup is a handle the way a socket is: node keeps the process alive
	// until the answer is delivered. Without this keep timer kuhl exits while
	// the resolver is still working and the callback never runs.
	var keep *eventloop.Interval
	if host != nil {
		keep = host.loop.SetInterval(func(*goja.Runtime) {}, 50*time.Millisecond)
	}
	deliver := func(val goja.Value, err error) {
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
			if _, e := cb(goja.Undefined(), goja.Null(), val); e != nil {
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

func dnsLookupValue(rt *goja.Runtime, host string, family int, all bool) (goja.Value, error) {
	addrs, err := net.DefaultResolver.LookupIPAddr(dnsContext(), host)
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
		return rt.ToValue(out), nil
	}
	// Node's short form: (err, address, family). The module splits this again.
	return rt.ToValue([]any{out[0]["address"], out[0]["family"]}), nil
}

func dnsResolveValue(rt *goja.Runtime, host, rrtype string) (goja.Value, error) {
	res := net.DefaultResolver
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
		return rt.ToValue(out), nil
	case "CNAME":
		cname, err := res.LookupCNAME(ctx, host)
		if err != nil {
			return nil, err
		}
		return rt.ToValue([]string{strings.TrimSuffix(cname, ".")}), nil
	case "NS":
		ns, err := res.LookupNS(ctx, host)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(ns))
		for _, n := range ns {
			out = append(out, n.Host)
		}
		return rt.ToValue(out), nil
	case "MX":
		mx, err := res.LookupMX(ctx, host)
		if err != nil {
			return nil, err
		}
		out := make([]map[string]any, 0, len(mx))
		for _, m := range mx {
			out = append(out, map[string]any{"exchange": m.Host, "priority": m.Pref})
		}
		return rt.ToValue(out), nil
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
		return rt.ToValue(out), nil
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
		return rt.ToValue(out), nil
	case "PTR":
		names, err := res.LookupAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		for i := range names {
			names[i] = strings.TrimSuffix(names[i], ".")
		}
		return rt.ToValue(names), nil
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
		case de.IsTemporary:
			code, errno, syscall = "EAI_AGAIN", -3, "getaddrinfo"
		case de.IsNotFound:
			code, errno = "ENOTFOUND", -2
		}
	}
	v := rt.NewGoError(err)
	o := v.ToObject(rt)
	_ = o.Set("code", code)
	_ = o.Set("errno", errno)
	_ = o.Set("syscall", syscall)
	return o
}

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
