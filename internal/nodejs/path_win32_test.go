package nodejs

import "testing"

// TestWinResolveCwd: node's win32.resolve with a Windows working directory,
// which TestSameAsRealNode cannot show on a POSIX host. The expectations follow
// lib/path.js of node 22: a drive-relative path resolves against the cwd of
// its drive (cwd itself, the "=D:" variable, or the drive root).
func TestWinResolveCwd(t *testing.T) {
	defer func(old func(string) string) { winDriveCwd = old }(winDriveCwd)
	winDriveCwd = func(device string) string {
		if device == "E:" {
			return `E:\elsewhere`
		}
		return ""
	}
	const cwd = `C:\work\x`
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"C:foo"}, `C:\work\x\foo`},
		{[]string{"C:"}, `C:\work\x`},
		{[]string{"C:.."}, `C:\work`},
		{[]string{"c:foo"}, `c:\work\x\foo`},
		{[]string{`C:\a`, "C:b"}, `C:\a\b`},
		{[]string{`\\srv\share\a`, "C:b"}, `C:\work\x\b`},
		{[]string{"D:foo"}, `D:\foo`},
		{[]string{"E:foo"}, `E:\elsewhere\foo`},
		{[]string{`D:\a`, "C:b"}, `C:\work\x\b`},
		{[]string{"/a"}, `C:\a`},
		{[]string{"//x"}, `C:\x`},
		{[]string{`\\srv\share`}, `\\srv\share\`},
		{[]string{"a", "..", ".."}, `C:\work`},
		{nil, `C:\work\x`},
		{[]string{"."}, `C:\work\x`},
	}
	for _, c := range cases {
		if got := winResolve(c.args, cwd); got != c.want {
			t.Errorf("resolve(%q) with cwd %s = %q, want %q", c.args, cwd, got, c.want)
		}
	}
	// A POSIX cwd has no drive: node on Linux roots the drive-relative path
	// in it ("C:foo" -> "C:\w\foo"), and a bare resolve flips the slashes.
	if got := winResolve([]string{"C:foo"}, "/w"); got != `C:\w\foo` {
		t.Errorf("posix cwd: %q", got)
	}
	if got := winResolve(nil, "/w/x"); got != `\w\x` {
		t.Errorf("posix cwd, no args: %q", got)
	}
}
