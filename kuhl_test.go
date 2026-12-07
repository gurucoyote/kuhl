package kuhl_test

import (
	"io"
	"os"
	"testing"

	"github.com/gurucoyote/kuhl"
)

func runCLI(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	code = kuhl.Command(args, in, outW, errW, "kuhl")
	outW.Close()
	errW.Close()
	outB, _ := io.ReadAll(outR)
	errB, _ := io.ReadAll(errR)
	outR.Close()
	errR.Close()
	return string(outB), string(errB), code
}

// node -p runs the code as a script and prints the value of its last
// expression, so a declaration followed by an expression works. Wrapping the
// whole argument in parentheses made every semicolon a syntax error.
func TestPrintEvaluatesStatements(t *testing.T) {
	cases := []struct{ code, want string }{
		{"1+1", "2\n"},
		{"1+1; 2+2", "4\n"},
		{"const a = 2; a * 3", "6\n"},
		{`"text"`, "text\n"},
	}
	for _, c := range cases {
		out, errs, code := runCLI(t, "-p", c.code)
		if code != 0 {
			t.Errorf("-p %q: exit %d, stderr %q", c.code, code, errs)
			continue
		}
		if out != c.want {
			t.Errorf("-p %q: stdout %q, want %q", c.code, out, c.want)
		}
	}
}
