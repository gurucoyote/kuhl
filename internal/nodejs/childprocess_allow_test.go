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

// TestChildUnrefReleasesLoop: esbuild starts its service child and calls
// child.unref(); without it the 250 ms keep interval held kuhl open forever
// after a finished SvelteKit build. unref() must end the run while the child
// still sleeps, and ref/unref return undefined as in node.
func TestChildUnrefReleasesLoop(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh -c sleep")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh on PATH")
	}
	s, err := NewSession(SessionOptions{Filename: "[child]", AllowProcesses: []string{"sh"}, Timeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	start := time.Now()
	var out string
	_ = s.SetGlobal("report", func(call goja.FunctionCall) goja.Value {
		out = call.Argument(0).String()
		return goja.Undefined()
	})
	if _, err := s.RunBlock("[child]", `
var cp = require("child_process");
var c = cp.spawn("sh", ["-c", "sleep 5"], {stdio: "ignore"});
report(typeof c.unref + " " + (c.unref() === undefined) + " " + (c.ref() === undefined));
c.unref();
`); err != nil {
		t.Fatal(err)
	}
	if out != "function true true" {
		t.Fatalf("out = %q", out)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("unref'd child held the run for %v", d)
	}
}

// TestBatchFilesAreRefusedOnWindows: Go starts a .bat/.cmd through cmd.exe,
// and an argument like `x" & whoami & "` ran whoami (seen on Windows 11,
// 2026-12-11). Node refuses these without shell; so does kuhl.
func TestBatchFilesAreRefusedOnWindows(t *testing.T) {
	for _, c := range []struct {
		goos, path string
		want       bool
	}{
		{"windows", `C:\t\tool.cmd`, true},
		{"windows", `C:\t\TOOL.BAT`, true},
		{"windows", `C:\t\tool.exe`, false},
		{"linux", "/t/tool.cmd", false},
	} {
		if got := batchFile(c.goos, c.path); got != c.want {
			t.Errorf("batchFile(%s, %s) = %v, want %v", c.goos, c.path, got, c.want)
		}
	}
}

// TestSamePathFollowsTheFileSystem: PATH says system32, a person types
// System32; on Windows that is one file, elsewhere two.
func TestSamePathFollowsTheFileSystem(t *testing.T) {
	if !samePath("windows")(`C:\Windows\System32\where.exe`, `C:\Windows\system32\WHERE.EXE`) {
		t.Error("windows: case must not matter")
	}
	if samePath("linux")("/usr/bin/Tool", "/usr/bin/tool") {
		t.Error("linux: case must matter")
	}
}

// TestSyncOutputEncoding: like node, the sync forms give Buffers by default
// and strings when an encoding is asked for (spawnSync ignored it before).
func TestSyncOutputEncoding(t *testing.T) {
	echo, err := exec.LookPath("echo")
	if err != nil {
		t.Skip("no echo program")
	}
	s, err := NewSession(SessionOptions{Filename: "[child]", AllowProcesses: []string{echo}, Timeout: 5 * time.Second})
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
var cp = require("child_process"), e = `+jsString(echo)+`;
var a = cp.spawnSync(e, ["hi"], {encoding: "utf8"}), b = cp.spawnSync(e, ["hi"]);
report([typeof a.stdout, a.stdout.trim(), Buffer.isBuffer(b.stdout), Buffer.isBuffer(cp.execFileSync(e, ["x"])), cp.execFileSync(e, ["x"], {encoding: "hex"})].join("|"));
`); err != nil {
		t.Fatal(err)
	}
	if out != "string|hi|true|true|780a" {
		t.Fatalf("got %q", out)
	}
}
