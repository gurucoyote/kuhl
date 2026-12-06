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

	_ = exports.Set("EOL", "\n")
	_ = exports.Set("devNull", "/dev/null")

	// Node exposes these as functions, not as constants; code that compares
	// os.platform() === "win32" breaks on a string.
	exports.Set("platform", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(runtime.GOOS)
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
		b, err := os.ReadFile("/proc/sys/kernel/osrelease")
		if err != nil {
			return rt.ToValue("")
		}
		return rt.ToValue(strings.TrimSpace(string(b)))
	})

	exports.Set("cpus", func(call goja.FunctionCall) goja.Value {
		n := runtime.NumCPU()
		out := make([]interface{}, 0, n)
		for i := 0; i < n; i++ {
			o := rt.NewObject()
			_ = o.Set("model", cpuModel())
			_ = o.Set("speed", 0)
			out = append(out, o)
		}
		return rt.ToValue(out)
	})

	exports.Set("totalmem", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(meminfo("MemTotal") * 1024)
	})

	exports.Set("freemem", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(meminfo("MemAvailable") * 1024)
	})

	exports.Set("uptime", func(call goja.FunctionCall) goja.Value {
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
		_ = o.Set("username", os.Getenv("USER"))
		_ = o.Set("homedir", homeDir())
		_ = o.Set("shell", os.Getenv("SHELL"))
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
	for _, line := range strings.Split(string(buf[:n]), "\n") {
		if strings.HasPrefix(line, "model name") {
			if i := strings.Index(line, ":"); i >= 0 {
				return strings.TrimSpace(line[i+1:])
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
	for _, line := range strings.Split(string(b), "\n") {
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
