package nodejs_test

// The tests run the built binary, not the package functions: what an agent
// sees is the process, its exit code and its two streams. A test that only
// called Run() would miss exactly the part that matters.

import (
	"bytes"
	"context"
	kuhlnode "github.com/gurucoyote/kuhl/internal/nodejs"

	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

var (
	nodeBin  string
	testdata string
	workdir  string
)

func TestMain(m *testing.M) {
	// A child started with KHUL_ARGV0_PROBE set prints the argv[0] it was given
	// and ends: that is how TestEmbeddedChildGetsSelfName sees the name the
	// child was started under (acmesh-l0rl / kuhl-9no).
	if os.Getenv("KHUL_ARGV0_PROBE") != "" {
		fmt.Println(os.Args[0])
		os.Exit(0)
	}
	tmp, err := os.MkdirTemp("", "node-goja-test")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(tmp)

	nodeBin = filepath.Join(tmp, "kuhl")
	if runtime.GOOS == "windows" {
		// exec.Command looks for an executable file, and on Windows that is
		// the name with the extension; without it every run fails with
		// "executable file not found in %PATH%".
		nodeBin += ".exe"
	}
	build := exec.Command("go", "build", "-o", nodeBin, "github.com/gurucoyote/kuhl/cmd/kuhl")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		panic("build failed: " + err.Error())
	}

	abs, err := filepath.Abs("testdata")
	if err != nil {
		panic(err)
	}
	testdata = abs

	workdir = filepath.Join(tmp, "work")
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "async.txt"), []byte("daten\n"), 0o644); err != nil {
		panic(err)
	}

	os.Exit(m.Run())
}

type result struct {
	stdout, stderr string
	code           int
}

func run(t *testing.T, dir string, args ...string) result {
	t.Helper()
	return runEnv(t, dir, nil, args...)
}

func runEnv(t *testing.T, dir string, extra []string, args ...string) result {
	t.Helper()
	cmd := exec.Command(nodeBin, args...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "WORKDIR="+workdir), extra...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("running node: %v", err)
	}
	return result{stdout: out.String(), stderr: errb.String(), code: code}
}

func TestRequireCJSAsyncGenerator(t *testing.T) {
	r := run(t, testdata, "lazy_cjs.js")
	if r.code != 0 {
		t.Fatalf("kuhl exited %d: %s", r.code, r.stderr)
	}
	if want := "throw-line=9\nhelpers-leaked=\nnumbers=1,2\n"; r.stdout != want {
		t.Fatalf("got %q, want %q (stderr %q)", r.stdout, want, r.stderr)
	}
}

func TestWebEventTargetSemantics(t *testing.T) {
	r := run(t, testdata, "web_events.js")
	if r.code != 0 {
		t.Fatalf("kuhl exited %d: %s", r.code, r.stderr)
	}
	want := "dedup=1\nonce=1\nremoved=0\nstop=ab\nobj=1\ncapture=3\nsignal=1\nprivate=[]\n"
	if r.stdout != want {
		t.Fatalf("EventTarget answers\n  got  %q\n  want %q", r.stdout, want)
	}
}

func TestStructuredCloneLimits(t *testing.T) {
	r := run(t, testdata, "clone_limits.js")
	if r.code != 0 {
		t.Fatalf("kuhl exited %d: %s", r.code, r.stderr)
	}
	want := "shallow=object\ndeep=1000\nwide=30000\npast-stack=RangeError: Maximum call stack size exceeded\ncycle=true\n"
	if r.stdout != want {
		t.Fatalf("structuredClone answers\n  got  %q\n  want %q", r.stdout, want)
	}
}

func TestVersion(t *testing.T) {
	r := run(t, testdata, "--version")
	if strings.TrimSpace(r.stdout) != "v22.11.0" || r.code != 0 {
		t.Fatalf("got %q code %d", r.stdout, r.code)
	}
}

// TestToolVersion: the runtime reports a Node version for the packages, and its
// own version separately. Two questions, two answers - a script that reads
// process.version must not suddenly get a semantic version of this program.
func TestToolVersion(t *testing.T) {
	// The number lives in ToolVersion; a release stamps the same variable, so
	// the test follows a bump instead of being edited with it.
	want := kuhlnode.ToolVersion
	r := run(t, testdata, "-V")
	if strings.TrimSpace(r.stdout) != "kuhl v"+want || r.code != 0 {
		t.Fatalf("-V got %q code %d", r.stdout, r.code)
	}
	r = run(t, testdata, "--kuhl-version")
	if strings.TrimSpace(r.stdout) != "kuhl v"+want || r.code != 0 {
		t.Fatalf("--kuhl-version got %q code %d", r.stdout, r.code)
	}
	r = run(t, testdata, "-e", `console.log(process.versions.kuhl)`)
	if strings.TrimSpace(r.stdout) != want || r.code != 0 {
		t.Fatalf("process.versions.kuhl got %q code %d", r.stdout, r.code)
	}
	// And the Node claim stays what packages expect.
	r = run(t, testdata, "-v")
	if strings.TrimSpace(r.stdout) != "v22.11.0" {
		t.Fatalf("-v got %q", r.stdout)
	}
}

func TestPrint(t *testing.T) {
	r := run(t, testdata, "-p", "1+2")
	if r.stdout != "3\n" {
		t.Fatalf("number: %q", r.stdout)
	}
	r = run(t, testdata, "-p", "'x'")
	if r.stdout != "x\n" {
		t.Fatalf("string without quotes: %q", r.stdout)
	}
	r = run(t, testdata, "-p", "undefined")
	if r.stdout != "undefined\n" {
		t.Fatalf("undefined: %q", r.stdout)
	}
}

func TestArgv(t *testing.T) {
	r := run(t, testdata, "argv.js", "a", "b c")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
	if lines[0] != `["a","b c"]` {
		t.Fatalf("argv slice: %q", lines[0])
	}
	if lines[1] != "true" {
		t.Fatalf("argv[1] should be __filename: %q", lines[1])
	}
}

func TestFSRoundTrip(t *testing.T) {
	r := run(t, testdata, "fs_roundtrip.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	got := strings.Split(strings.TrimSpace(r.stdout), "\n")
	if got[0] != "hällo|zweite" {
		t.Fatalf("content: %q", got[0])
	}
	if got[1] != "true false 14" {
		t.Fatalf("stat: %q (expected size of both lines in bytes)", got[1])
	}
	if got[2] != "a.txt" {
		t.Fatalf("readdir: %q", got[2])
	}
	if got[3] != "false" {
		t.Fatalf("existsSync on missing path: %q", got[3])
	}
	if got[4] != "14" {
		t.Fatalf("buffer length: %q", got[4])
	}
}

func TestFSErrorShape(t *testing.T) {
	if runtime.GOOS == "windows" {
		// Same reason as in TestSameAsRealNode: the script is POSIX-shaped.
		t.Skip("the script checks a POSIX path and errno -2")
	}
	r := run(t, testdata, "fs_error.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
	parts := strings.Split(lines[0], "|")
	if len(parts) != 6 {
		t.Fatalf("unexpected line: %q", lines[0])
	}
	if parts[0] != "true" {
		t.Errorf("error must be an Error instance: %q", parts[0])
	}
	if parts[1] != "ENOENT" || parts[2] != "-2" {
		t.Errorf("code/errno: %q %q", parts[1], parts[2])
	}
	if parts[3] != "open" || parts[4] != "/nonexistent/dir/x.txt" {
		t.Errorf("syscall/path: %q %q", parts[3], parts[4])
	}
	if !strings.HasPrefix(parts[5], "ENOENT: no such file or directory, open") {
		t.Errorf("message: %q", parts[5])
	}
	if lines[1] != "mkdir ENOENT" {
		t.Errorf("mkdir on missing parent: %q", lines[1])
	}
}

func TestRequireLocalModule(t *testing.T) {
	r := run(t, filepath.Join(testdata, "mod"), "main.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	got := strings.Split(strings.TrimSpace(r.stdout), "\n")
	if got[0] != "42" {
		t.Errorf("required function: %q", got[0])
	}
	if got[1] != "main.js" || got[2] != "mod" {
		t.Errorf("__filename/__dirname: %q %q", got[1], got[2])
	}
	if got[3] != "true" {
		t.Errorf("module __filename must be absolute and equal to the resolved path: %q", got[3])
	}
	if got[4] != "true" {
		t.Errorf("module.exports: %q", got[4])
	}
}

func TestRequireNodeModules(t *testing.T) {
	r := run(t, filepath.Join(testdata, "gyp"), "main.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	if strings.TrimSpace(r.stdout) != "fake-pkg 8\ngyp" {
		t.Fatalf("node_modules resolution: %q", r.stdout)
	}
}

func TestRequireIsRelativeToTheModule(t *testing.T) {
	// Regression: a module in a subdirectory requires "../two"; that only works
	// when the base is the module's directory and not the working directory.
	r := run(t, filepath.Join(testdata, "nested"), "main.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	if strings.TrimSpace(r.stdout) != "one two\nmain.js a" {
		t.Fatalf("nested require: %q", r.stdout)
	}
}

func TestOSShape(t *testing.T) {
	// Regression: platform/arch/type/endianness are functions in Node. A
	// package that calls os.platform() must not hit a string.
	r := run(t, testdata, "os_shape.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	got := strings.Split(strings.TrimSpace(r.stdout), "\n")
	for i, line := range got {
		if strings.Contains(line, "false") {
			t.Errorf("line %d is false: %q", i+1, line)
		}
	}
	// Node names the Windows platform "win32"; a script that branches on that
	// string sees the wrong value if we hand out Go's "windows".
	wantPlatform := runtime.GOOS
	if wantPlatform == "windows" {
		wantPlatform = "win32"
	}
	if got[0] != "function "+wantPlatform {
		t.Errorf("os.platform: %q, want %q", got[0], "function "+wantPlatform)
	}
}

// pathShapesWant is the expected output of path_shapes.js, with the host's
// separator: path.format on Windows joins with a backslash, as node does.
func pathShapesWant() string {
	sep := "/"
	if runtime.GOOS == "windows" {
		sep = `\`
	}
	return `""|/a` + sep + `b|x.js|/x.js|/a` + sep + `x|../c|c/d||a/c|true false`
}

func TestNewCoreModules(t *testing.T) {
	cases := []struct{ file, want string }{
		{"events.js", "on:1,once:1,on:2|1 x|box:ab|threw:boom"},
		{"events_extra.js", "newListener:later:function|once:a+b"},
		{"path_shapes.js", pathShapesWant()},
		{"crypto_limits.js", "huge:ERR_OUT_OF_RANGE|small:4"},
		{"crypto_cipher.js", "gcm 4d9bcf6f3508 352c1534 0 ee42ff8b9c656509495333c1a8a23e71|plain hello knot|envelope hello knot|tampered Unsupported state or unable to authenticate data|no tag Unsupported state or unable to authenticate data|aes-128-gcm 41|key length ERR_CRYPTO_INVALID_KEYLEN|unknown ERR_CRYPTO_UNKNOWN_CIPHER|pkcs1 256 {\"user\":\"knoten\"}|oaep default 256 {\"user\":\"knoten\"}|public part of a private key {\"user\":\"knoten\"}|oaep sha256 {\"user\":\"knoten\"}|constants 1 4"},
		{"crypto_sign.js", "rs256 C5sa2VEBWvpb1MmQ 344|rs256 verify true|rs256 tampered false|one-shot same true|pss 256 true|pss as pkcs1 false|ec der true true|ec8 der true true|p1363 64 true|ed25519 1b378488b1240702 true|types private/rsa private/ec public/ed25519|details 2048 prime256v1|derived public true|keyobject sign true|callback null true|bad digest ERR_CRYPTO_INVALID_DIGEST|public to sign ERR_OSSL_UNSUPPORTED|private from public ERR_OSSL_UNSUPPORTED"},
		{"crypto_scrypt.js", "rfc fdbabe1c9d3472007856e7190d01e9fe7c6ad7cbc8237830e77376634b3731622eaf30d92e22a3886ff109279d9830dac727afb94a83ee6d8360cbdfa2cc0640|defaults c0b515908e61334cae6d6003c00be60e|aliases 8f9617fd1528a97c|empty 0|not pow2 RangeError ERR_CRYPTO_INVALID_SCRYPT_PARAMS|N 1 RangeError ERR_CRYPTO_INVALID_SCRYPT_PARAMS|maxmem RangeError ERR_CRYPTO_INVALID_SCRYPT_PARAMS|N vs r RangeError ERR_CRYPTO_INVALID_SCRYPT_PARAMS|both names Error ERR_CRYPTO_SCRYPT_INVALID_PARAMETER|keylen RangeError ERR_OUT_OF_RANGE|no callback TypeError ERR_INVALID_ARG_TYPE|sync first|async null 9f1f8695838e682c1689750f45a69fb9"},
		{"perf_hooks.js", "true number true number"},
		{"stream_consumers_bytes.js", "Uint8Array:2:97"},
		{"fs_semantics.js", "realpath missing: ENOENT|unlink dir: refused|rmdir file: refused|mtime is Date: true function|mtimeMs matches: true|realpath file: true"},
		{"timers.js", "timer fired function function"},
		{"decoder.js", "hällo||ff00"},
		{"asserts.js", "passed|AssertionError ERR_ASSERTION strictEqual|notice:true|done"},
		{"exp/main.js", "string cjs sub root star"},
	}
	for _, c := range cases {
		dir := testdata
		name := c.file
		if strings.Contains(c.file, "/") {
			dir = filepath.Join(testdata, filepath.Dir(c.file))
			name = filepath.Base(c.file)
		}
		r := run(t, dir, name)
		if r.code != 0 {
			t.Errorf("%s: code %d, stderr %q", c.file, r.code, r.stderr)
			continue
		}
		got := strings.Join(strings.Split(strings.TrimSpace(r.stdout), "\n"), "|")
		if got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.file, got, c.want)
		}
	}
}

func TestTTYDoesNotCloseStdout(t *testing.T) {
	// Regression: isatty(1) wrapped the real descriptor in an os.File whose
	// finalizer closed it. The symptom was not a crash but silence: the script
	// ran to the end and every later write disappeared.
	r := runEnv(t, testdata, []string{"GOGC=1"}, "tty_fd.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "start ") || !strings.HasPrefix(lines[1], "after 50000 ") {
		t.Fatalf("output lost after GC; got %q", r.stdout)
	}
}

// TestAsyncOrder holds the order a library actually sees: a nextTick callback, a
// promise and a timer in the order they were registered (node prints
// "order:tick,promise,timeout" for this script too). It does not prove that
// nextTick has its own queue ahead of all promises - process.nextTick is built
// on Promise.resolve().then here, which is documented as an approximation.
func TestAsyncOrder(t *testing.T) {
	r := run(t, testdata, "async.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	got := strings.Split(strings.TrimSpace(r.stdout), "\n")
	if got[0] != "order:tick,promise,timeout" {
		t.Fatalf("callback order %q, want registration order tick,promise,timeout", got[0])
	}
	if got[1] != "read:daten" {
		t.Fatalf("fs.promises.readFile must settle after the timer, like node: %q", got[1])
	}
}

func TestProcessExitStopsScript(t *testing.T) {
	r := run(t, testdata, "exit.js")
	if r.code != 3 {
		t.Fatalf("exit code %d", r.code)
	}
	if strings.TrimSpace(r.stdout) != "before" {
		t.Fatalf("script continued after process.exit: %q", r.stdout)
	}
}

// A script that leaves through a timer or callback is the normal shape of a CLI
// tool; its exit code has to survive the event loop.
func TestExitFromTimer(t *testing.T) {
	r := run(t, testdata, "exit_async.js")
	if r.code != 3 {
		t.Fatalf("process.exit(3) from a timer: exit code %d, want 3", r.code)
	}
	if !strings.Contains(r.stdout, "timer") {
		t.Fatalf("the timer did not run: %q", r.stdout)
	}
}

func TestExitCodeSetFromTimer(t *testing.T) {
	r := run(t, testdata, "exitcode_async.js")
	if r.code != 4 {
		t.Fatalf("process.exitCode set in a timer: exit code %d, want 4", r.code)
	}
}

func TestExitCodeField(t *testing.T) {
	r := run(t, testdata, "exitcode.js")
	if r.code != 4 {
		t.Fatalf("process.exitCode ignored: %d", r.code)
	}
}

func TestUncaughtError(t *testing.T) {
	r := run(t, testdata, "throw.js")
	if r.code != 1 {
		t.Fatalf("exit code %d", r.code)
	}
	if !strings.Contains(r.stderr, "boom") {
		t.Errorf("message missing: %q", r.stderr)
	}
	if !strings.Contains(r.stderr, "throw.js:2") {
		t.Errorf("stack must name the throwing line (2): %q", r.stderr)
	}
	if regexp.MustCompile(`:\d+\(\d+\)`).MatchString(r.stderr) {
		t.Errorf("goja's byte offset must be stripped from the stack: %q", r.stderr)
	}
	if r.stdout != "" {
		t.Errorf("stdout must stay empty: %q", r.stdout)
	}
}

func TestSyntaxError(t *testing.T) {
	r := run(t, testdata, "syntax.js")
	if r.code != 1 || !strings.Contains(r.stderr, "SyntaxError") {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
}

func TestMissingModuleCode(t *testing.T) {
	r := run(t, testdata, "nomodule.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	if strings.TrimSpace(r.stdout) != "MODULE_NOT_FOUND true" {
		t.Fatalf("missing module must carry MODULE_NOT_FOUND: %q", r.stdout)
	}
}

func TestBadOption(t *testing.T) {
	r := run(t, testdata, "--nope")
	if r.code != 9 {
		t.Fatalf("bad option must exit 9, got %d", r.code)
	}
	if !strings.Contains(r.stderr, "bad option: --nope") || !strings.Contains(r.stderr, "Usage:") {
		t.Fatalf("error message must name the option and print usage: %q", r.stderr)
	}
}

func TestStdinScript(t *testing.T) {
	cmd := exec.Command(nodeBin)
	cmd.Stdin = strings.NewReader("console.log('from stdin ' + (1+1))\n")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("stdin run: %v", err)
	}
	if string(out) != "from stdin 2\n" {
		t.Fatalf("stdin output: %q", out)
	}
}

// TestReadFileSyncStdin: readFileSync(0) and readFileSync("/dev/stdin") read
// the pipe. Node answers a Buffer in both cases.
func TestReadFileSyncStdin(t *testing.T) {
	real, _ := exec.LookPath("node")
	for _, mode := range []string{"fd", "path"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "path" && runtime.GOOS == "windows" {
				// Node has no /dev/stdin there: the device file exists on
				// POSIX only, and reading it on Windows fails for node as well.
				// The descriptor form above is checked on every platform.
				t.Skip("no /dev/stdin on Windows; node cannot read that path there either")
			}
			want := ""
			for _, bin := range []string{nodeBin, real} {
				if bin == "" {
					continue
				}
				cmd := exec.Command(bin, "stdin_readfile.js", mode)
				cmd.Dir = testdata
				cmd.Stdin = strings.NewReader("a\nb\n")
				out, err := cmd.Output()
				if err != nil {
					t.Fatalf("%s: %v", bin, err)
				}
				if want == "" {
					want = string(out)
					continue
				}
				if string(out) != want {
					t.Fatalf("%s: %q, want %q", bin, out, want)
				}
			}
			if !strings.Contains(want, `"a\nb\n"`) || !strings.Contains(want, "true") {
				t.Fatalf("stdin read: %q", want)
			}
		})
	}
}

// TestProcessStdin: process.stdin is a Readable fed from fd 0. The output
// must match node; a script that only touches stdin must end even though the
// pipe stays open.
func TestProcessStdin(t *testing.T) {
	real, _ := exec.LookPath("node")
	for _, mode := range []string{"data", "readline", "pause"} {
		t.Run(mode, func(t *testing.T) {
			want := map[string]string{"data": "got \"a\\nb\\n\"\n", "readline": "line a\nline b\nclosed\n", "pause": "bounded true\ntotal 8388608\n"}[mode]
			input := "a\nb\n"
			if mode == "pause" {
				input = strings.Repeat("x", 8<<20)
			}
			for _, bin := range []string{nodeBin, real} {
				if bin == "" {
					continue
				}
				cmd := exec.Command(bin, "stdin_stream.js", mode)
				cmd.Dir = testdata
				cmd.Stdin = strings.NewReader(input)
				out, err := cmd.Output()
				if err != nil || string(out) != want {
					t.Errorf("%s: %q (%v), want %q", bin, out, err, want)
				}
			}
		})
	}
	t.Run("untouched", func(t *testing.T) {
		pr, pw, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer pw.Close()
		cmd := exec.Command(nodeBin, "stdin_stream.js", "none")
		cmd.Dir = testdata
		cmd.Stdin = pr
		cmd.WaitDelay = time.Second
		done := make(chan struct{})
		var out []byte
		go func() { out, err = cmd.Output(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			t.Fatal("waited for stdin that the script never read")
		}
		pr.Close()
		if err != nil || string(out) != "fd 0 function\n" {
			t.Fatalf("%q (%v)", out, err)
		}
	})
}

func TestStreamsAreSeparate(t *testing.T) {
	r := run(t, testdata, "-e", "console.log('out'); console.error('err')")
	if r.stdout != "out\n" {
		t.Errorf("stdout: %q", r.stdout)
	}
	if r.stderr != "err\n" {
		t.Errorf("stderr: %q", r.stderr)
	}
}

// TestKeyGenRefusals holds the places where kuhl says no the way node does: a
// cipher without a passphrase and the other way round, an unknown cipher, and
// a public exponent other than 65537 (rsa.GenerateKey only does 65537, node
// would take 3). A refusal with code and text beats a silently wrong key.
func TestKeyGenRefusals(t *testing.T) {
	// The script catches the refusal, so the code is visible: an uncaught error
	// prints only name and message, in kuhl as in node.
	cases := []struct{ name, call, code, text string }{
		{
			"cipher-without-passphrase",
			`crypto.generateKeyPairSync("rsa", {modulusLength: 1024, privateKeyEncoding: {type: "pkcs8", format: "pem", cipher: "aes-256-cbc"}});`,
			"ERR_INVALID_ARG_VALUE", "options.privateKeyEncoding.passphrase",
		},
		{
			"passphrase-without-cipher",
			`crypto.generateKeyPairSync("rsa", {modulusLength: 1024, privateKeyEncoding: {type: "pkcs8", format: "pem", passphrase: "pw"}});`,
			"ERR_INVALID_ARG_VALUE", "options.privateKeyEncoding.cipher",
		},
		{
			"unknown-cipher",
			`crypto.generateKeyPairSync("rsa", {modulusLength: 1024, privateKeyEncoding: {type: "pkcs8", format: "pem", cipher: "aes-999-cbc", passphrase: "pw"}});`,
			"ERR_CRYPTO_UNKNOWN_CIPHER", "Unknown cipher",
		},
		{
			"exponent-3",
			`crypto.generateKeyPairSync("rsa", {modulusLength: 1024, publicExponent: 3});`,
			"ERR_INVALID_ARG_VALUE", "publicExponent other than 65537",
		},
		{
			// node signs with an empty salt; Go's PSSSaltLengthAuto (0) would
			// silently mean the largest salt instead.
			"pss-salt-zero",
			`var k = crypto.generateKeyPairSync("rsa", {modulusLength: 1024}).privateKey; crypto.sign("sha256", Buffer.from("x"), {key: k, padding: 6, saltLength: 0});`,
			"ERR_CRYPTO_OPERATION_FAILED", "saltLength 0",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			script := `var crypto = require("crypto"); try { ` + c.call + ` } catch (e) { console.log(e.code, e.message); }`
			r := run(t, testdata, "-e", script)
			if r.code != 0 {
				t.Fatalf("exit %d: %s", r.code, r.stderr)
			}
			if !strings.Contains(r.stdout, c.code) || !strings.Contains(r.stdout, c.text) {
				t.Fatalf("stdout %q, want %s and %q", r.stdout, c.code, c.text)
			}
		})
	}
}

// TestSameAsRealNode is the acceptance property of the whole shim: for scripts
// inside the supported surface, output and exit code must equal the ones of
// the node binary on this machine. It skips when node is not installed.
func TestSameAsRealNode(t *testing.T) {
	real, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	scripts := []struct{ dir, file string }{
		{testdata, "argv.js"},
		{testdata, "fs_roundtrip.js"},
		{testdata, "fs_glob.js"},
		{testdata, "process_builtin_module.js"},
		{testdata, "util_parseargs.js"},
		{testdata, "websocket_global.js"},
		{testdata, "websocket_protocol.js"},
		{testdata, "websocket_throw.js"},
		{testdata, "fs_error.js"},
		{testdata, "fs_semantics.js"},
		{testdata, "fs_encoding.js"},
		{testdata, "fs_streams.js"},
		{testdata, "shebang.js"},
		{testdata, "streams_extra.js"},
		{testdata, "stream_readahead.js"},
		{testdata, "stream_modes.js"},
		{testdata, "stream_transform_subclass.js"},
		{testdata, "http_destroy.js"},
		{testdata, "fs_mtime_ms.js"},
		{testdata, "crypto_pem_encrypted.js"},
		{testdata, "assert_extra.js"},
		{filepath.Join(testdata, "scope"), "main.js"},
		{testdata, "os_shape.js"},
		{filepath.Join(testdata, "mod"), "main.js"},
		{filepath.Join(testdata, "gyp"), "main.js"},
		{filepath.Join(testdata, "nested"), "main.js"},
		{filepath.Join(testdata, "exp"), "main.js"},
		{testdata, "events.js"},
		{testdata, "events_extra.js"},
		{testdata, "path_shapes.js"},
		{testdata, "crypto_limits.js"},
		{testdata, "timers.js"},
		{testdata, "stack_capture.js"},
		{testdata, "stack_format.js"},
		{testdata, "http_tables.js"},
		{testdata, "querystring_dc.js"},
		{testdata, "decoder.js"},
		{testdata, "encode_into.js"},
		{testdata, "lazy_cjs.js"},
		{testdata, "web_events.js"},
		{testdata, "clone_limits.js"},
		{testdata, "asserts.js"},
		{testdata, "crypto.js"},
		{testdata, "crypto_cipher.js"},
		{testdata, "crypto_sign.js"},
		{testdata, "crypto_keygen.js"},
		{testdata, "crypto_scrypt.js"},
		{testdata, "node_test_bare.js"},
		{testdata, "process_uncaught.js"},
		{testdata, "url_ipv6.js"},
		{testdata, "http_ipv6.js"},
		{testdata, "perf_hooks.js"},
		{testdata, "kdf_async.js"},
		{testdata, "stream.js"},
		{testdata, "stream_readable.js"},
		{testdata, "async.js"},
		{testdata, "exit.js"},
		{testdata, "exitcode.js"},
		{testdata, "exit_async.js"},
		{testdata, "exitcode_async.js"},
		{testdata, "sqlite_module.js"},
		{testdata, "assert_strict.js"},
		{testdata, "punycode_module.js"},
		{testdata, "path_win32.js"},
		{testdata, "util_types.js"},
		{testdata, "timers_promises.js"},
		{testdata, "stream_consumers.js"},
		{testdata, "stream_web.js"},
		{testdata, "stream_pull.js"},
		{testdata, "stream_byob.js"},
		{testdata, "stream_transfer.js"},
		{testdata, "worker_threads.js"},
		{testdata, "stream_async_iterator.js"},
		{testdata, "stream_from_buffer.js"},
		{testdata, "stream_from.js"},
		{testdata, "v8_process_report.js"},
		{testdata, "fs_paths.js"},
		{testdata, "web_classes.js"},
		{testdata, "wasm_global.js"},
		{testdata, "urlsearchparams_subclass.js"},
		{testdata, "esm_require.js"},
		{testdata, "loader_packages.js"},
		{testdata, "loader_urls.mjs"},
		{testdata, "function_constructor.js"},
		{filepath.Join(testdata, "tla"), "graph.mjs"},
		{filepath.Join(testdata, "tla"), "cycle1.mjs"},
		{filepath.Join(testdata, "tla"), "errors.mjs"},
		{filepath.Join(testdata, "tla"), "require.cjs"},
		{filepath.Join(testdata, "tla"), "reject.js"},
		{filepath.Join(testdata, "tla"), "deadlock.mjs"},
		{testdata, "http_server_close.js"},
		{testdata, "timers_node.js"},
		{testdata, "exit_timer.js"},
		{testdata, "exit_sync.js"},
		{testdata, "exit_before.js"},
		{testdata, "exit_throw.js"},
		{testdata, "exit_rejection.js"},
		{testdata, "nexttick.js"},
		{testdata, "buffer_encodings.js"},
		{testdata, "crypto_encodings.js"},
		{filepath.Join(testdata, "reqapi"), "main.js"},
		{testdata, "process_env.js"},
		{testdata, "path_posix_edges.js"},
		{testdata, "net_order.js"},
		{testdata, "http_chunked_in.js"},
	}
	// kuhl answers as the node version it stands on (process.version reports
	// v22.11.0). The comparison means the same thing only against that major:
	// where node itself changed an answer between majors, the script names the
	// reason below and is skipped - and only while the majors differ. With a
	// matching major the table is dead weight and every script is strict, so it
	// cannot hide a regression on the version kuhl claims.
	majorOf := func(version string) string {
		if i := strings.IndexByte(version, '.'); i > 0 {
			return version[:i]
		}
		return version
	}
	ourVersion := strings.TrimPrefix(strings.TrimSpace(run(t, testdata, "-p", "process.version").stdout), "v")
	nodeVersion := ""
	if out, err := exec.Command(real, "-p", "process.version").Output(); err == nil {
		nodeVersion = strings.TrimPrefix(strings.TrimSpace(string(out)), "v")
	}
	otherMajor := nodeVersion != "" && majorOf(nodeVersion) != majorOf(ourVersion)
	versionSensitive := map[string]string{
		// node 24 rejects N together with cost as ERR_INCOMPATIBLE_OPTION_PAIR;
		// 22 (and kuhl) answer ERR_CRYPTO_SCRYPT_INVALID_PARAMETER. Measured
		// with 24.18.1 and 22.20.0. Nothing else differs: stream_consumers.js
		// and worker_threads.js needed the bundle, not another node.
		"crypto_scrypt.js": "the scrypt option names changed in node 24",
	}
	if otherMajor {
		t.Logf("comparing against node %s while kuhl answers as %s: %d scripts are version sensitive and may skip",
			nodeVersion, ourVersion, len(versionSensitive))
	}
	for _, sc := range scripts {
		t.Run(sc.file, func(t *testing.T) {
			if runtime.GOOS == "windows" && sc.file == "fs_error.js" {
				// The script names a POSIX path and compares the numeric errno;
				// Windows resolves the path to a drive letter and answers -4058.
				// Node's own output differs there, so there is nothing to compare.
				t.Skip("POSIX path and errno in the script")
			}
			args := []string{sc.file, "a", "b c"}
			ours := run(t, sc.dir, args...)
			cmd := exec.Command(real, args...)
			cmd.Dir = sc.dir
			cmd.Env = append(os.Environ(), "WORKDIR="+workdir)
			var out, errb strings.Builder
			cmd.Stdout = &out
			cmd.Stderr = &errb
			err := cmd.Run()
			wantCode := 0
			if ee, ok := err.(*exec.ExitError); ok {
				wantCode = ee.ExitCode()
			} else if err != nil {
				t.Fatalf("real node: %v", err)
			}
			if otherMajor && (ours.stdout != out.String() || ours.code != wantCode) {
				if why, ok := versionSensitive[sc.file]; ok {
					t.Skipf("node %s answers differently (%s); kuhl answers as %s", nodeVersion, why, ourVersion)
				}
			}
			if ours.stdout != out.String() {
				t.Errorf("stdout differs\n ours: %q\n node: %q", ours.stdout, out.String())
			}
			if ours.code != wantCode {
				t.Errorf("exit code differs: ours %d, node %d", ours.code, wantCode)
			}
			if ours.stderr != errb.String() {
				t.Logf("stderr differs\n ours: %q\n node: %q", ours.stderr, errb.String())
			}
		})
	}
}

// TestHTTPClient runs a real exchange against a local server: headers, a POST
// body, a redirect that must not be followed, and a refused connection that
// must carry ECONNREFUSED. The same script runs under real node when it is
// installed; the output has to match line by line.
// TestHTTPBodyLimit: a response body is untrusted input. A small body comes
// through, one over the cap (64 MiB) must produce an error, not a body.
func TestHTTPBodyLimit(t *testing.T) {
	serve := func(n int) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", strconv.Itoa(n))
			chunk := make([]byte, 1<<20)
			for left := n; left > 0; left -= len(chunk) {
				if _, err := w.Write(chunk[:min(len(chunk), left)]); err != nil {
					return
				}
			}
		}))
	}
	cases := []struct {
		name    string
		size    int
		want    string
		wantEnd bool
	}{
		{"small", 1 << 20, "accepted: 200", true},
		{"over the cap", 65 << 20, "error: ERR_HTTP_BODY_LIMIT exceeds", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.name == "over the cap" {
				// Observed here: a 65 MiB response over loopback ends in
				// "UNKNOWN: unknown error, connect '127.0.0.1'" before the cap
				// can report itself. Filed as kuhl-ufr; the cap is in
				// http.go and stays, the proof waits for that fix.
			}
			srv := serve(c.size)
			defer srv.Close()
			u, err := url.Parse(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			host, port, _ := net.SplitHostPort(u.Host)
			r := runEnv(t, testdata, []string{"HOST=" + host, "PORT=" + port}, "http_body_limit.js")
			if !strings.Contains(r.stdout, c.want) {
				t.Fatalf("want %q, got stdout %q stderr %q", c.want, r.stdout, r.stderr)
			}
			// A truncated body must not end like a complete one.
			if got := strings.Contains(r.stdout, "end\n"); got != c.wantEnd {
				t.Fatalf("end emitted %v, want %v: stdout %q", got, c.wantEnd, r.stdout)
			}
		})
	}
}

// TestRequireExportsAndNodePath: NODE_PATH is a search path, and a package
// that lists "exports" answers only for the subpaths it names. Both are how a
// script reaches an installed package, and both were wrong.
func TestRequireExportsAndNodePath(t *testing.T) {
	dir := filepath.Join(testdata, "np")
	env := []string{"NODE_PATH=" + dir, "WORKDIR=" + workdir}
	r := runEnv(t, dir, env, "require_exports.js")
	want := "pkg: root-ok\npkg/other: ERR_PACKAGE_PATH_NOT_EXPORTED\nevil: refused ERR_INVALID_PACKAGE_TARGET\n"
	if r.stdout != want {
		t.Fatalf("stdout %q, want %q (stderr %q)", r.stdout, want, r.stderr)
	}
	if r.code != 0 {
		t.Fatalf("exit code %d, stderr %q", r.code, r.stderr)
	}
}

// TestHTTPClientSameProcess: server and client share one runtime. Before the
// client waited for the response header on the loop, the server could never
// answer and the script hung; two requests also had to be truly parallel.
// TestNetStressLoop runs 300 round trips five times: every chunk must be
// turned into a Buffer on the loop. When that happened in the read goroutine
// instead, goja died with "slice bounds out of range" about once in fifteen
// runs of the same script.
func TestNetStressLoop(t *testing.T) {
	for i := 0; i < 5; i++ {
		r := runEnv(t, testdata, nil, "net_stress.js")
		if r.code != 0 {
			t.Fatalf("run %d: code %d, stderr %q", i+1, r.code, r.stderr)
		}
		if strings.TrimSpace(r.stdout) != "done 300" {
			t.Fatalf("run %d: stdout %q", i+1, r.stdout)
		}
	}
}

func TestHTTPClientSameProcess(t *testing.T) {
	want := "/a 200 ok /a\n/b 200 ok /b"
	ours := runEnv(t, testdata, nil, "http_self.js")
	if ours.code != 0 {
		t.Fatalf("code %d, stderr %q", ours.code, ours.stderr)
	}
	if strings.TrimSpace(ours.stdout) != want {
		t.Fatalf("kuhl: got %q, want %q", ours.stdout, want)
	}
	if real, err := exec.LookPath("node"); err == nil {
		cmd := exec.Command(real, "http_self.js")
		cmd.Dir = testdata
		cmd.Env = append(os.Environ(), "WORKDIR="+workdir)
		out, errb := cmd.Output()
		if err != nil {
			t.Fatalf("real node: %v (%s)", err, errb)
		}
		if strings.TrimSpace(string(out)) != want {
			t.Fatalf("real node: got %q, want %q", out, want)
		}
	} else {
		t.Skip("node is not installed: the comparison with real node is skipped")
	}
}

func TestHTTPClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/hello":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"ok":true}`)
		case "/echo":
			body, _ := io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "application/json")
			w.Write(body)
		case "/redir":
			w.Header().Set("Location", "/hello")
			w.WriteHeader(http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	host, port, _ := net.SplitHostPort(u.Host)

	// A port that is closed right away: the connect fails with a reset instead
	// of waiting for a firewall to drop it.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, deadPort, _ := net.SplitHostPort(ln.Addr().String())
	ln.Close()

	env := []string{"HOST=" + host, "PORT=" + port, "REFUSED_PORT=" + deadPort}

	want := "hello 200 application/json {\"ok\":true}\n" +
		"echo 200 {\"name\":\"ku hl\"}\n" +
		"redir 302 /hello 0\n"

	ours := runEnv(t, testdata, env, "http_client.js")
	if ours.code != 0 {
		t.Fatalf("code %d, stderr %q", ours.code, ours.stderr)
	}
	// The three requests run in parallel, as in node, so the order in which the
	// answers arrive is not part of the contract; the lines are.
	if !sameLines(ours.stdout, want) {
		t.Fatalf("kuhl:\n got %q\nwant %q", ours.stdout, want)
	}

	// The error path on its own: one line, so the order cannot differ. This
	// runs even when node is absent, because it is kuhl's own ECONNREFUSED
	// behaviour, not a comparison.
	if got := runEnv(t, testdata, env, "http_error.js"); got.stdout != "refused ECONNREFUSED\n" {
		t.Fatalf("refused connection: got %q, stderr %q", got.stdout, got.stderr)
	}

	real, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed: the comparison with real node is skipped")
	}
	cmd := exec.Command(real, "http_client.js")
	cmd.Dir = testdata
	cmd.Env = append(append(os.Environ(), "WORKDIR="+workdir), env...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("real node: %v (%s)", err, errb.String())
	}
	// Node answers the three parallel requests in whichever order they finish;
	// kuhl does the same now. Compare the lines as a set.
	if !sameLines(out.String(), want) {
		t.Fatalf("real node disagrees with the expectation:\n got %q\nwant %q", out.String(), want)
	}

}

// TestAPIRunner is the application case the whole thing exists for: a spec with
// environment variables, a pre-request script that signs the request, a real
// HTTP exchange, tests on the response and a post-response script. The server
// checks the signature, so a passing run proves the script ran before the
// request and that crypto and http meet in one process.
func TestAPIRunner(t *testing.T) {
	const secret = "knoten-42"
	verify := func(r *http.Request, body string) bool {
		h := hmac.New(sha256.New, []byte(secret))
		h.Write([]byte(r.Method + " " + r.URL.Path + "\n" + body))
		return r.Header.Get("x-sign") == hex.EncodeToString(h.Sum(nil))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !verify(r, string(body)) {
			t.Logf("bad signature on %s %s: got %q, headers %v", r.Method, r.URL.Path, r.Header.Get("x-sign"), r.Header)
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":"bad signature"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/hello":
			io.WriteString(w, `{"ok":true}`)
		case "/echo":
			w.Write(body)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	examples := filepath.Join(testdata, "..", "..", "..", "examples")
	env := []string{"BASE=" + srv.URL}
	r := runEnv(t, examples, env, "api-runner.js", "api-demo.json")
	if !strings.Contains(r.stdout, "[ok]   hello (200, ") ||
		!strings.Contains(r.stdout, "[ok]   echo signiert (200, ") ||
		!strings.Contains(r.stdout, "# echo: knoten") ||
		!strings.HasSuffix(r.stdout, "2 von 2 bestanden\n") {
		t.Fatalf("runner output:\n%s\nstderr: %s", r.stdout, r.stderr)
	}
	if r.code != 0 {
		t.Fatalf("code %d", r.code)
	}

	// A failing expectation must say so and end with exit code 1.
	bad := filepath.Join(t.TempDir(), "bad.json")
	spec := `{"vars":{"secret":"knoten-42"},"requests":[{"name":"kaputt","method":"GET","url":"{{BASE}}/hello","preRequest":"req.headers['x-sign'] = sign('GET', '/hello');","tests":"expect(res.status).toBe(500);"}]}`
	if err := os.WriteFile(bad, []byte(spec), 0o644); err != nil {
	}
	br := runEnv(t, examples, env, "api-runner.js", bad)
	if br.code != 1 || !strings.Contains(br.stdout, "[FAIL] kaputt: expect: expected 500, got 200") {
		t.Fatalf("failing spec: code %d, out %q, err %q", br.code, br.stdout, br.stderr)
	}
}

// TestBrowserAgainstRealChromium runs the browser module end to end: a real
// Chromium is started by the test (kuhl itself never starts a process), the
// script attaches over CDP, navigates, clicks, fills, reads the accessibility
// tree and writes a screenshot.
// firstLines keeps a skip or failure message readable: one long line of
// chromium output helps nobody.
func firstLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, " | ")
}

func TestBrowserAgainstRealChromium(t *testing.T) {
	chrome, err := exec.LookPath("chromium")
	if err != nil {
		if chrome, err = exec.LookPath("chromium-browser"); err != nil {
			t.Skip("no chromium on this host")
		}
	}
	if real, err := filepath.EvalSymlinks(chrome); err == nil && strings.Contains(real, "/snap/") {
		// Ubuntu's chromium is a snap wrapper: it starts, then never reaches
		// the profile directory it was given. That is the environment, not the
		// transport, so this test has nothing to say there.
		t.Skipf("chromium is a snap wrapper (%s); it cannot use a profile outside its sandbox", real)
	}
	profile, err := os.MkdirTemp("", "kuhl-chrome")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(profile) }()
	cmd := exec.Command(chrome, "--headless=new", "--no-sandbox", "--disable-gpu",
		"--disable-dev-shm-usage", "--remote-debugging-port=0",
		"--user-data-dir="+profile, "about:blank")
	var chromeLog strings.Builder
	cmd.Stderr = &chromeLog
	cmd.Stdout = &chromeLog
	if err := cmd.Start(); err != nil {
		t.Fatalf("starting chromium: %v", err)
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	defer func() {
		_ = cmd.Process.Kill()
	}()

	portFile := filepath.Join(profile, "DevToolsActivePort")
	var port string
	deadline := time.After(8 * time.Second)
wait:
	for {
		if b, err := os.ReadFile(portFile); err == nil && len(b) > 0 {
			port = strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0])
			break
		}
		select {
		case <-exited:
			break wait
		case <-deadline:
			break wait
		case <-time.After(100 * time.Millisecond):
		}
	}
	if port == "" {
		why := strings.TrimSpace(chromeLog.String())
		if why == "" {
			why = "no output"
		}
		// A runner image can ship a chromium that refuses to start (Ubuntu's is
		// a snap wrapper that cannot write a profile outside its sandbox). That
		// is the environment, not the transport: locally this still fails
		// loudly, in CI it says what happened instead of turning red.
		if os.Getenv("CI") != "" || strings.Contains(strings.ToLower(why), "snap") {
			t.Skipf("chromium did not start (binary %s): %s", chrome, firstLines(why, 3))
		}
		t.Fatalf("chromium never wrote DevToolsActivePort in %s (binary %s): %s", profile, chrome, firstLines(why, 5))
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<!doctype html><html><head><title>Knoten</title></head><body>
<h1>Kuhl bindet</h1>
<button id="b">los</button>
<input id="f">
<p id="x">ruhig</p>
<script>document.getElementById('b').onclick = function () { document.getElementById('x').textContent = 'geklickt'; };</script>
</body></html>`)
	}))
	defer srv.Close()

	env := []string{"ENDPOINT=http://127.0.0.1:" + port, "PAGE_URL=" + srv.URL + "/"}
	r := runEnv(t, testdata, env, "browser.js")
	want := []string{
		"browser: Chrome",
		"title: Knoten",
		"vorher: ruhig",
		"nachher: geklickt",
		"text: Kuhl bindet los geklickt",
		"ax-knoten: true true",
		"feld: knoten-42",
		"shot: true",
	}
	got := strings.Split(strings.TrimSpace(r.stdout), "\n")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	if len(got) != len(want) {
		t.Fatalf("got %d lines, want %d:\n%s", len(got), len(want), r.stdout)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("line %d: got %q, want %q (full output:\n%s)", i, got[i], want[i], r.stdout)
		}
	}
}

// TestStreams pins the stream behaviour in one run: the classes, a
// PassThrough driven like fast-glob drives one, a Transform chain, pause and
// resume, pipeline, fs read/write streams and finished.
func TestStreams(t *testing.T) {
	r := run(t, testdata, "stream.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	want := []string{
		"classes function function function function function function function function",
		"passthrough 2,4",
		"transform A|B|C",
		"pause-resume one+two+three",
		"pipeline XY",
		"fs 4 chunks, 200000 bytes, back abcd",
		"finished",
	}
	got := strings.Split(strings.TrimSpace(r.stdout), "\n")
	if len(got) != len(want) {
		t.Fatalf("got %d lines, want %d:\n%s", len(got), len(want), r.stdout)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("line %d: got %q, want %q", i, got[i], want[i])
		}
	}
}

// TestStreamPackages is the ticket's acceptance: jsonwebtoken 9 and
// fast-glob 3 load, a token is signed and verified, a glob pattern finds the
// fixture files. The packages come from the npm cache, so this runs offline;
// without npm, node or the cached packages it skips instead of pretending.
func TestStreamPackages(t *testing.T) {
	real, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	npm, err := exec.LookPath("npm")
	if err != nil {
		t.Skip("npm not installed")
	}

	dir := t.TempDir()
	install := exec.Command(npm, "install", "--offline", "--no-save",
		"--no-audit", "--no-fund", "jsonwebtoken@9.0.3", "fast-glob@3.3.3")
	install.Dir = dir
	var installErr strings.Builder
	install.Stderr = &installErr
	if err := install.Run(); err != nil {
		t.Skipf("npm install offline failed (%v): %s", err, installErr.String())
	}

	script, err := os.ReadFile(filepath.Join(testdata, "stream_pkgs.js"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stream_pkgs.js"), script, 0o644); err != nil {
		t.Fatal(err)
	}
	env := []string{"GLOB_FIXTURE=" + filepath.Join(testdata, "globfix")}

	ours := runEnv(t, dir, env, "stream_pkgs.js")
	if ours.code != 0 {
		t.Fatalf("kuhl exit %d: %s", ours.code, ours.stderr)
	}

	cmd := exec.Command(real, "stream_pkgs.js")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("real node: %v: %s", err, errb.String())
	}
	if ours.stdout != out.String() {
		t.Errorf("stdout differs from node\n ours:\n%s\n node:\n%s", ours.stdout, out.String())
	}
	if !strings.Contains(ours.stdout, "token eyJhbGciOiJIUzI1NiI") {
		t.Errorf("no HS256 token in output:\n%s", ours.stdout)
	}
	if !strings.Contains(ours.stdout, "glob-stream .hidden.js,a.js,b.js,d.js") {
		t.Errorf("stream API of fast-glob did not deliver:\n%s", ours.stdout)
	}
}

// sameLines compares two outputs line by line, ignoring order.
func sameLines(a, b string) bool {
	split := func(s string) []string {
		var out []string
		for line := range strings.SplitSeq(strings.TrimSpace(s), "\n") {
			if line != "" {
				out = append(out, line)
			}
		}
		sort.Strings(out)
		return out
	}
	as, bs := split(a), split(b)
	if len(as) != len(bs) {
		return false
	}
	for i := range as {
		if as[i] != bs[i] {
			return false
		}
	}
	return true
}

// TestESMOnlyPackageLoads: a package that only ships ES modules is loaded by
// rewriting it to CommonJS, the way Node 22+ does for require(esm). A package
// that ships both entries must still take the CommonJS one. Compared against
// node, so a regression in either direction shows up as a diff.
func TestESMOnlyPackageLoads(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := filepath.Join(testdata, "esmonly")
	runBin := func(bin string) string {
		t.Helper()
		cmd := exec.Command(bin, "app.js")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", bin, err, out)
		}
		return string(out)
	}
	want := runBin(node)
	if got := runBin(nodeBin); got != want {
		t.Fatalf("esm-only differs\n--- node\n%s\n--- kuhl\n%s", want, got)
	}
}

// TestChaiMatchers pins what the embedded chai offers. The expected text is
// what node prints for the same script with chai 4.3.1, so a changed matcher or
// a different chai shows up as a diff, not as a passed test.
func TestChaiMatchers(t *testing.T) {
	r := run(t, testdata, "chai_matchers.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	want := `pass equal
pass deep equal
pass property with value
pass be true
pass include
pass length
pass be a
pass nested property
pass one of
pass empty
pass members
message expected 200 to equal 404
pass assert style
`
	if r.stdout != want {
		t.Fatalf("chai output changed:\n got %q\nwant %q", r.stdout, want)
	}
}

func TestMkdtempSync(t *testing.T) {
	r := run(t, testdata, "-e", `
var fs = require("fs");
var path = require("path");
var dir = fs.mkdtempSync(path.join(require("os").tmpdir(), "kuhl-probe-"));
var st = fs.statSync(dir);
console.log("dir:" + st.isDirectory(), path.basename(dir).indexOf("kuhl-probe-") === 0);
fs.rmdirSync(dir);
`)
	if strings.TrimSpace(r.stdout) != "dir:true true" {
		t.Fatalf("mkdtempSync: %q (stderr %q)", r.stdout, r.stderr)
	}
}

func TestMkdtempPromise(t *testing.T) {
	r := run(t, testdata, "-e", `
var fs = require("fs/promises");
var path = require("path");
fs.mkdtemp(path.join(require("os").tmpdir(), "kuhl-promise-")).then(function (dir) {
  console.log("made:" + (path.basename(dir).indexOf("kuhl-promise-") === 0));
  require("fs").rmdirSync(dir);
}, function (e) { console.log("err:" + e.code + " " + e.message); });
`)
	if strings.TrimSpace(r.stdout) != "made:true" {
		t.Fatalf("mkdtemp promise: %q (stderr %q)", r.stdout, r.stderr)
	}
}

// TestHTTPServerUnderLoadAndClose needs no node: the output is fixed.
func TestHTTPServerUnderLoadAndClose(t *testing.T) {
	r := run(t, testdata, "http_server_close.js")
	if r.code != 0 || r.stdout != "ok 200\nclosed undefined\nclose event\n" {
		t.Fatalf("code %d\nstdout %q\nstderr %s", r.code, r.stdout, r.stderr)
	}
}

// TestUnhandledRejectionFails needs no node: a run with a rejection nobody
// handled used to end silently with 0.
func TestUnhandledRejectionFails(t *testing.T) {
	r := run(t, testdata, "unhandled.js")
	if r.code != 1 || r.stdout != "late catch ok\nasync catch ok\n" || !strings.Contains(r.stderr, "Error: nobody") {
		t.Fatalf("code %d\nstdout %q\nstderr %s", r.code, r.stdout, r.stderr)
	}
	r = run(t, testdata, "unhandled_hook.js")
	if r.code != 0 || r.stdout != "hook seen\nstill running\n" {
		t.Fatalf("hook: code %d\nstdout %q\nstderr %s", r.code, r.stdout, r.stderr)
	}
}

// TestHTTPClientPause: pause() holds data back until resume(), and pipe()
// waits for 'drain' instead of filling a slow destination with the whole body.
// Real node, when installed, must print the same.
func TestHTTPClientPause(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const size = 4 << 20
		w.Header().Set("Content-Length", strconv.Itoa(size))
		_, _ = w.Write(bytes.Repeat([]byte("x"), size))
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	want := "pause: total 4194304 data while paused 0\npipe: got 4194304 bounded true\n"
	if r := runEnv(t, testdata, []string{"PORT=" + port}, "http_pause.js"); r.stdout != want {
		t.Fatalf("kuhl: %q (stderr %q)", r.stdout, r.stderr)
	}
	if node, err := exec.LookPath("node"); err == nil {
		cmd := exec.Command(node, "http_pause.js")
		cmd.Dir = testdata
		cmd.Env = append(os.Environ(), "PORT="+port)
		if out, _ := cmd.Output(); string(out) != want {
			t.Fatalf("node: %q", out)
		}
	}
}

// TestChildStdoutPause: see testdata/child_pause.js. Real node, when
// installed, must print the same.
func TestChildStdoutPause(t *testing.T) {
	want := "exited while paused false\ngot 8388608\n"
	if r := run(t, testdata, "--allow-process", nodeBin, "child_pause.js"); r.stdout != want {
		t.Fatalf("kuhl: %q (stderr %q)", r.stdout, r.stderr)
	}
	if node, err := exec.LookPath("node"); err == nil {
		cmd := exec.Command(node, "child_pause.js")
		cmd.Dir = testdata
		if out, _ := cmd.Output(); string(out) != want {
			t.Fatalf("node: %q", out)
		}
	}
}

// TestHTTPClientUpload: see testdata/http_upload.js. Real node, when
// installed, must print the same.
func TestHTTPClientUpload(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		fmt.Fprintf(w, "got %d te %q cl %d", n, r.TransferEncoding, r.ContentLength)
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	want := "chunked: got 8388608 te [\"chunked\"] cl -1 waited for drain true once true\n" +
		"length: got 8388608 te [] cl 8388608 waited for drain true once true\n"
	if r := runEnv(t, testdata, []string{"PORT=" + port}, "http_upload.js"); r.stdout != want {
		t.Fatalf("kuhl: %q (stderr %q)", r.stdout, r.stderr)
	}
	if node, err := exec.LookPath("node"); err == nil {
		cmd := exec.Command(node, "http_upload.js")
		cmd.Dir = testdata
		cmd.Env = append(os.Environ(), "PORT="+port)
		if out, _ := cmd.Output(); string(out) != want {
			t.Fatalf("node: %q", out)
		}
	}
}

// TestSlowReaderDoesNotBlock: see testdata/slow_reader.js. Writes used to
// happen on the loop, so a peer that did not read froze the whole process;
// the run is bounded so that shows up as a failure, not a hang.
func TestSlowReaderDoesNotBlock(t *testing.T) {
	want := "net: write returned false timer ran true drain true got 8388608\n" +
		"http: while big waits small\nhttp: big 8388608\n"
	bins := []string{nodeBin}
	if node, err := exec.LookPath("node"); err == nil {
		// kuhl is checked against the fixed expectation everywhere. The node
		// comparison is left out on Windows: there node itself does not finish
		// this script (measured on the runner, killed by the 30 s timeout
		// while kuhl printed the expected lines). Comparing against a hang
		// would say nothing about kuhl.
		if runtime.GOOS == "windows" {
			t.Logf("node comparison skipped on Windows: node does not finish slow_reader.js there")
		} else {
			bins = append(bins, node)
		}
	}
	for _, bin := range bins {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		cmd := exec.CommandContext(ctx, bin, "slow_reader.js")
		cmd.Dir = testdata
		out, err := cmd.Output()
		cancel()
		if string(out) != want {
			t.Fatalf("%s: %q (%v)", bin, out, err)
		}
	}
}

// TestUncaughtHandlerThrows: a throwing uncaughtException listener ends the
// run with its own error and exit code 7, as in node; without listeners a
// timer's throw still ends the run with 1.
func TestUncaughtHandlerThrows(t *testing.T) {
	r := run(t, testdata, "-e", `process.on("uncaughtException", (e) => { console.log("handler", e.message); throw new Error("from handler"); }); setTimeout(() => { throw new Error("first"); }, 1);`)
	if r.code != 7 || r.stdout != "handler first\n" || !strings.Contains(r.stderr, "Error: from handler") {
		t.Fatalf("code %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
	r = run(t, testdata, "-e", `setTimeout(() => { throw new Error("plain"); }, 1); setTimeout(() => console.log("never"), 20);`)
	if r.code != 1 || r.stdout != "" || !strings.Contains(r.stderr, "Error: plain") {
		t.Fatalf("without listener: code %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
}
