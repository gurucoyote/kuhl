package nodejs_test

// A child process that is the multicall binary itself has to be started under
// the command name, not under the file name: the dispatcher reads argv[0]. The
// probe lives in TestMain (KHUL_ARGV0_PROBE): it prints the argv[0] it got.
//
// Test binary as the child keeps this test independent of python and of a
// second build; what is asserted is the name, not the program.

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gurucoyote/kuhl/internal/nodejs"
)

const argv0Script = `const {spawnSync} = require("child_process");
const r = spawnSync(process.execPath, [], {env: Object.assign({}, process.env, {KHUL_ARGV0_PROBE: "1"})});
console.log("status:" + r.status + "|" + String(r.stdout).trim() + "|" + String(r.stderr).trim());
`

func runArgv0Probe(t *testing.T, selfName string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Skipf("cannot name the test binary: %v", err)
	}
	out, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	code := nodejs.Run(nodejs.Options{
		Source:         argv0Script,
		Filename:       "[eval]",
		Argv:           []string{self},
		Stdout:         out,
		Stderr:         out,
		AllowProcesses: []string{self},
		SelfName:       selfName,
		Timeout:        30 * time.Second,
	})
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	if code != 0 {
		t.Fatalf("script exited %d: %s", code, b)
	}
	return strings.TrimSpace(string(b))
}

// Embedded in a multicall host: the child learns the command name.
func TestEmbeddedChildGetsSelfName(t *testing.T) {
	got := runArgv0Probe(t, "kuhl")
	if want := "status:0|kuhl|"; got != want {
		t.Fatalf("child argv[0] was not the command name\nwant %q\ngot  %q", want, got)
	}
}

// Standalone: no self name, so the child keeps the file name it was started
// with. This is the behaviour that must not change.
func TestStandaloneChildKeepsFileName(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Skipf("cannot name the test binary: %v", err)
	}
	got := runArgv0Probe(t, "")
	if !strings.HasPrefix(got, "status:0|"+self+"|") {
		t.Fatalf("standalone child lost its file name\nwant prefix %q\ngot %q", "status:0|"+self+"|", got)
	}
}
