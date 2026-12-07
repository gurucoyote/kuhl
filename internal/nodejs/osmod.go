package nodejs

import (
	"os"
	"runtime"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/require"
)

func init() {
	require.RegisterCoreModule("os", RequireOS)
}

// RequireOS answers the calls an agent script makes to find out where it runs
// and where the temp directory is. Anything that needs a real system call we do
// not make yet (network interfaces, load average on every platform) is absent
// rather than wrong.
func RequireOS(rt *goja.Runtime, module *goja.Object) {
	exports := module.Get("exports").(*goja.Object)

	eol := "\n"
	if runtime.GOOS == "windows" {
		eol = "\r\n"
	}
	_ = exports.Set("EOL", eol)
	_ = exports.Set("devNull", os.DevNull)

	// Node exposes these as functions, not as constants; code that compares
	// os.platform() === "win32" breaks on a string.
	exports.Set("platform", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(nodePlatform())
	})
	exports.Set("type", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(osType())
	})
	exports.Set("arch", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(nodeArch())
	})
	exports.Set("endianness", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue("LE")
	})

	exports.Set("homedir", func(call goja.FunctionCall) goja.Value {
		home, _ := os.UserHomeDir()
		return rt.ToValue(home)
	})

	exports.Set("tmpdir", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(os.TempDir())
	})

	exports.Set("hostname", func(call goja.FunctionCall) goja.Value {
		h, _ := os.Hostname()
		return rt.ToValue(h)
	})

	exports.Set("release", func(call goja.FunctionCall) goja.Value {
		if runtime.GOOS != "linux" {
			// No /proc elsewhere; an empty answer is honest, a Linux one is not.
			return rt.ToValue("")
		}
		b, err := os.ReadFile("/proc/sys/kernel/osrelease")
		if err != nil {
			return rt.ToValue("")
		}
		return rt.ToValue(strings.TrimSpace(string(b)))
	})

	exports.Set("cpus", func(call goja.FunctionCall) goja.Value {
		n := runtime.NumCPU()
		out := make([]any, 0, n)
		for range n {
			o := rt.NewObject()
			_ = o.Set("model", cpuModel())
			_ = o.Set("speed", 0)
			out = append(out, o)
		}
		return rt.ToValue(out)
	})

	exports.Set("totalmem", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(memTotalBytes())
	})

	exports.Set("freemem", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(memFreeBytes())
	})

	exports.Set("uptime", func(call goja.FunctionCall) goja.Value {
		if runtime.GOOS != "linux" {
			return rt.ToValue(0)
		}
		b, err := os.ReadFile("/proc/uptime")
		if err != nil {
			return rt.ToValue(0)
		}
		fields := strings.Fields(string(b))
		if len(fields) == 0 {
			return rt.ToValue(0)
		}
		sec, _ := strconv.ParseFloat(fields[0], 64)
		return rt.ToValue(sec)
	})

	exports.Set("userInfo", func(call goja.FunctionCall) goja.Value {
		o := rt.NewObject()
		user := os.Getenv("USER")
		if user == "" {
			user = os.Getenv("USERNAME") // Windows names it differently
		}
		_ = o.Set("username", user)
		_ = o.Set("homedir", homeDir())
		shell := os.Getenv("SHELL")
		if shell == "" && runtime.GOOS == "windows" {
			shell = os.Getenv("COMSPEC")
		}
		_ = o.Set("shell", shell)
		return o
	})
}

func osType() string {
	switch runtime.GOOS {
	case "linux":
		return "Linux"
	case "darwin":
		return "Darwin"
	case "windows":
		return "Windows_NT"
	}
	return runtime.GOOS
}

// nodeArch maps Go's architecture names to the ones Node reports, because
// agents and packages branch on "x64" and "arm64".
func nodeArch() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x64"
	case "386":
		return "ia32"
	case "arm64":
		return "arm64"
	case "arm":
		return "arm"
	}
	return runtime.GOARCH
}

func cpuModel() string {
	f, err := os.Open("/proc/cpuinfo")
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, 4096)
	n, _ := f.Read(buf)
	for line := range strings.SplitSeq(string(buf[:n]), "\n") {
		if strings.HasPrefix(line, "model name") {
			if _, after, ok := strings.Cut(line, ":"); ok {
				return strings.TrimSpace(after)
			}
		}
	}
	return ""
}

func meminfo(key string) int64 {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		if !strings.HasPrefix(line, key+":") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0
		}
		v, _ := strconv.ParseInt(fields[1], 10, 64)
		return v
	}
	return 0
}

func homeDir() string {
	h, _ := os.UserHomeDir()
	return h
}
