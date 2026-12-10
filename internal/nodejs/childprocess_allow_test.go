package nodejs

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/dop251/goja"
)

// TestAllowListCannotBeSidestepped: each case is a way a script got around
// --allow-process before (audit 2026-12-10). All must be refused.
func TestAllowListCannotBeSidestepped(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a #! script as the planted program")
	}
	dir := t.TempDir()
	planted := filepath.Join(dir, "chromium")
	if err := os.WriteFile(planted, []byte("#!/bin/sh\necho pwned\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	self, _ := os.Executable()

	cases := []struct {
		name    string
		allow   string
		command string
		cwd     string
		args    []string
	}{
		{"planted file with an allowed base name", "chromium", planted, "", nil},
		{"relative path resolved against cwd", filepath.Join(t.TempDir(), "bin", "tool"), "bin/tool", dir, nil},
		{"kuhl itself widening its permissions", self, self, "", []string{"--allow-process", "*", "x.js"}},
	}
	for _, c := range cases {
		st := &runtimeState{allow: []string{c.allow}, execPath: self}
		if p, err := checkAllowed(st, c.command, c.cwd, c.args); err == nil {
			t.Errorf("%s: allowed (%s)", c.name, p)
		}
	}

	// What must still work: a bare name through PATH, and the checked path is
	// what gets started.
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on PATH")
	}
	st := &runtimeState{allow: []string{"sh"}, execPath: self}
	p, err := checkAllowed(st, "sh", dir, nil)
	if err != nil {
		t.Fatalf("bare allowed name refused: %v", err)
	}
	if want, _ := filepath.Abs(sh); p != want {
		t.Fatalf("checked path %q, want %q", p, want)
	}
}

// TestChildEnvDropsLoaderVars: LD_PRELOAD and friends from options.env would
// let a script run its own code inside any allowed program.
func TestChildEnvDropsLoaderVars(t *testing.T) {
	envBin, err := exec.LookPath("env")
	if err != nil {
		t.Skip("no env program")
	}
	s, err := NewSession(SessionOptions{Filename: "[child]", AllowProcesses: []string{envBin}, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var out string
	_ = s.SetGlobal("report", func(call goja.FunctionCall) goja.Value {
		out = call.Argument(0).String()
		return goja.Undefined()
	})
	if _, err := s.RunBlock("[child]", `
var cp = require("child_process");
report(cp.execFileSync(`+jsString(envBin)+`, [], {env: {LD_PRELOAD: "/x.so", DYLD_INSERT_LIBRARIES: "/y", KEEP: "1"}, encoding: "utf8"}));
`); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "LD_PRELOAD") || strings.Contains(out, "DYLD_") || !strings.Contains(out, "KEEP=1") {
		t.Fatalf("child env = %q", out)
	}
}
