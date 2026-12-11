package kpm

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha512"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// makeTarball builds an npm-shaped archive ("package/" prefix) in memory.
func makeTarball(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, name := range sortedKeys(files) {
		body := files[name]
		hdr := &tar.Header{Name: "package/" + name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// integrityOf is the registry's "sha512-<base64>" form.
func integrityOf(data []byte) string {
	sum := sha512.Sum512(data)
	return "sha512-" + base64.StdEncoding.EncodeToString(sum[:])
}

// fixture serves one tiny package called "foo" and its tarball.
func fixture(t *testing.T, files map[string]string) (*httptest.Server, []byte) {
	t.Helper()
	tarball := makeTarball(t, files)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, ".tgz"):
			w.Write(tarball)
		case strings.HasSuffix(r.URL.Path, "/foo"):
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"name":"foo","dist-tags":{"latest":"1.0.0"},"versions":{"1.0.0":{"name":"foo","version":"1.0.0","dist":{"tarball":"` +
				srv.URL + `/foo/-/foo-1.0.0.tgz","integrity":"` + integrityOf(tarball) + `"}}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, tarball
}

// streams opens a write-only file for Main and returns it with a reader that
// shows what was written.
func streams(t *testing.T) (out, errw *os.File) {
	t.Helper()
	dir := t.TempDir()
	o, err := os.Create(filepath.Join(dir, "out"))
	if err != nil {
		t.Fatal(err)
	}
	e, err := os.Create(filepath.Join(dir, "err"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		o.Close()
		e.Close()
	})
	return o, e
}

func contents(t *testing.T, f *os.File) string {
	t.Helper()
	b, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeLock(t *testing.T, dir, resolved, integrity string) {
	t.Helper()
	lock := NewLock()
	lock.Packages["foo"] = LockedPackage{Version: "1.0.0", Resolved: resolved, Integrity: integrity}
	if err := lock.WriteLock(dir); err != nil {
		t.Fatal(err)
	}
}

// TestInstallFromLock is the contract of install: the lock file is enough, the
// files appear in node_modules, and a second run works without the registry.
func TestInstallFromLock(t *testing.T) {
	srv, tarball := fixture(t, map[string]string{
		"package.json": `{"name":"foo","version":"1.0.0","main":"index.js"}`,
		"index.js":     "module.exports = 'foo';\n",
	})
	dir := t.TempDir()
	writeLock(t, dir, srv.URL+"/foo/-/foo-1.0.0.tgz", integrityOf(tarball))

	out, errw := streams(t)
	args := []string{"install", "--dir", dir, "--registry", srv.URL, "--store", filepath.Join(dir, "store")}
	if code := Main(args, out, errw); code != 0 {
		t.Fatalf("install exit %d: %s", code, contents(t, errw))
	}
	got, err := os.ReadFile(filepath.Join(dir, "node_modules", "foo", "index.js"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "module.exports = 'foo';\n" {
		t.Fatalf("index.js = %q", got)
	}

	// A second install must work offline: the store has the tarball.
	srv.Close()
	out2, errw2 := streams(t)
	if code := Main(args, out2, errw2); code != 0 {
		t.Fatalf("offline install exit %d: %s", code, contents(t, errw2))
	}
	// The second run takes everything from the store; the summary has to say so.
	if got := contents(t, out2); !strings.Contains(got, "(0 downloaded, 1 from the store)") {
		t.Fatalf("second install reported %q, want 1 from the store", strings.TrimSpace(got))
	}
}

// TestUnknownOptionExitsTwo: an option kpm does not know must stop the run.
// Printing a warning and carrying on runs something the caller did not ask for.
func TestUnknownOptionExitsTwo(t *testing.T) {
	out, errw := streams(t)
	if code := Main([]string{"install", "--nope"}, out, errw); code != 2 {
		t.Fatalf("exit %d, want 2 (stderr %q)", code, contents(t, errw))
	}
	if !strings.Contains(contents(t, errw), "unknown option") {
		t.Fatalf("stderr %q, want an unknown option message", contents(t, errw))
	}
}

// TestBuildDirFlag: "--dir" names the project for every command, build too.
// parseBuild used to hand the option to the parser one argument at a time, so
// the value after --dir was dropped and build looked in the wrong place.
func TestBuildDirFlag(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	src := "export const answer: number = 42;\n"
	if err := os.WriteFile(filepath.Join(dir, "src", "a.ts"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errw := streams(t)
	code := Main([]string{"build", "--dir", dir, "--src", "src", "--out", "out"}, out, errw)
	if code != 0 {
		t.Fatalf("build exit %d: %s", code, contents(t, errw))
	}
	if _, err := os.Stat(filepath.Join(dir, "out", "a.js")); err != nil {
		t.Fatalf("build did not write into --dir: %v (stdout %q)", err, contents(t, out))
	}
}

// TestIntegrityMismatchStops: a tarball that does not match the published
// checksum must never reach node_modules.
func TestIntegrityMismatchStops(t *testing.T) {
	srv, tarball := fixture(t, map[string]string{
		"package.json": `{"name":"foo","version":"1.0.0"}`,
		"index.js":     "module.exports = 'foo';\n",
	})
	dir := t.TempDir()
	writeLock(t, dir, srv.URL+"/foo/-/foo-1.0.0.tgz", integrityOf(append(tarball, 'x')))

	out, errw := streams(t)
	code := Main([]string{"ci", "--dir", dir, "--registry", srv.URL, "--store", filepath.Join(dir, "store")}, out, errw)
	if code == 0 {
		t.Fatalf("install succeeded despite a checksum mismatch: %s", contents(t, out))
	}
	if !strings.Contains(contents(t, errw), "checksum mismatch") {
		t.Fatalf("stderr %q, want a checksum mismatch", contents(t, errw))
	}
	if _, err := os.Stat(filepath.Join(dir, "node_modules", "foo")); !os.IsNotExist(err) {
		t.Fatalf("package landed on disk anyway")
	}
}

// TestExtractRefusesEscapes: "..", absolute paths and links are refused before
// anything is written.
func TestExtractRefusesEscapes(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte("x")
	_ = tw.WriteHeader(&tar.Header{Name: "package/../evil.js", Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
	_, _ = tw.Write(body)
	tw.Close()
	gz.Close()

	err := Extract(buf.Bytes(), t.TempDir())
	if err == nil {
		t.Fatal("extract accepted a path that escapes the package")
	}
	if !strings.Contains(err.Error(), "escapes") {
		t.Fatalf("error %q, want it to mention the escape", err)
	}
}

// TestSymlinkRefused: a tarball entry that is a symlink is refused.
func TestSymlinkRefused(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "package/link", Linkname: "/etc/passwd", Typeflag: tar.TypeSymlink})
	tw.Close()
	gz.Close()
	if err := Extract(buf.Bytes(), t.TempDir()); err == nil {
		t.Fatal("extract accepted a symlink entry")
	}
}

// TestStoreIsShared: two projects with the same version share one copy, which
// is the whole point of the store.
func TestStoreIsShared(t *testing.T) {
	srv, tarball := fixture(t, map[string]string{
		"package.json": `{"name":"foo","version":"1.0.0"}`,
		"index.js":     "module.exports = 1;\n",
	})
	store := filepath.Join(t.TempDir(), "store")
	var dirs []string
	for i := range 2 {
		dir := t.TempDir()
		dirs = append(dirs, dir)
		writeLock(t, dir, srv.URL+"/foo/-/foo-1.0.0.tgz", integrityOf(tarball))
		out, errw := streams(t)
		if code := Main([]string{"install", "--dir", dir, "--registry", srv.URL, "--store", store}, out, errw); code != 0 {
			t.Fatalf("install %d: %s", i, contents(t, errw))
		}
	}
	fa, err := os.Stat(filepath.Join(dirs[0], "node_modules", "foo", "index.js"))
	if err != nil {
		t.Fatal(err)
	}
	fb, err := os.Stat(filepath.Join(dirs[1], "node_modules", "foo", "index.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(fa, fb) {
		t.Fatalf("the two projects do not share the stored file (hard link expected)")
	}
}

// TestSemverMatch is the range table: what resolution may and may not accept.
func TestSemverMatch(t *testing.T) {
	cases := []struct {
		version, spec string
		want          bool
	}{
		{"1.2.3", "^1.0.0", true},
		{"2.0.0", "^1.0.0", false},
		{"0.2.9", "^0.2.3", true},
		{"0.3.0", "^0.2.3", false},
		{"0.0.3", "^0.0.3", true},
		{"0.0.4", "^0.0.3", false},
		{"1.2.9", "~1.2.3", true},
		{"1.3.0", "~1.2.3", false},
		{"1.9.0", "1.x", true},
		{"2.0.0", "1.x", false},
		{"1.2.3", ">=1.0.0 <2.0.0", true},
		{"2.1.0", ">=1.0.0 <2.0.0", false},
		{"1.2.3", "1.2.3", true},
		{"1.2.4", "1.2.3", false},
		{"3.0.0", "^1.0.0 || ^3.0.0", true},
		{"2.0.0", "^1.0.0 || ^3.0.0", false},
		{"1.2.3", "*", true},
		{"1.2.3", "latest", true},
	}
	for _, c := range cases {
		if got := MatchSpec(c.version, c.spec); got != c.want {
			t.Errorf("MatchSpec(%q, %q) = %v, want %v", c.version, c.spec, got, c.want)
		}
	}
}

// TestStorePermissions keeps the two halves of the promise apart: a stored file
// is read-only, so no project can change the bytes another project links to,
// but its directory stays writable, so the version can still be removed or
// replaced. A 0555 directory would make the store permanent.
func TestStorePermissions(t *testing.T) {
	srv, tarball := fixture(t, map[string]string{
		"package.json": `{"name":"foo","version":"1.0.0"}`,
		"index.js":     "module.exports = 1;\n",
	})
	dir := t.TempDir()
	writeLock(t, dir, srv.URL+"/foo/-/foo-1.0.0.tgz", integrityOf(tarball))
	out, errw := streams(t)
	store := filepath.Join(dir, "store")
	if code := Main([]string{"install", "--dir", dir, "--registry", srv.URL, "--store", store}, out, errw); code != 0 {
		t.Fatalf("install: %s", contents(t, errw))
	}
	hexSum, _, err := IntegrityHex(integrityOf(tarball))
	if err != nil {
		t.Fatal(err)
	}
	filesDir := filepath.Join(store, "files", hexSum)
	fi, err := os.Stat(filepath.Join(filesDir, "index.js"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o444 {
		t.Fatalf("stored file mode = %v, want 0444", fi.Mode().Perm())
	}
	di, err := os.Stat(filesDir)
	if err != nil {
		t.Fatal(err)
	}
	if di.Mode().Perm()&0o200 == 0 {
		t.Fatalf("stored directory is not writable (%v): the version could never be removed", di.Mode().Perm())
	}
	// The real proof: the tree can be deleted again.
	if err := os.RemoveAll(filesDir); err != nil {
		t.Fatalf("removing the stored version: %v", err)
	}
}

// TestLockRefusesTraversalName: a package name is a path under node_modules,
// and Materialize removes that path before writing. A lock file that names
// "../../important" must be refused before anything outside the project is
// touched. The tarball is served and its checksum is correct, so the refusal
// can only come from the name check and not from an earlier error.
func TestLockRefusesTraversalName(t *testing.T) {
	srv, tarball := fixture(t, map[string]string{"index.js": "module.exports = 1;\n"})
	defer srv.Close()

	root := t.TempDir()
	proj := filepath.Join(root, "proj")
	outside := filepath.Join(root, "important")
	for _, d := range []string{proj, outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	marker := filepath.Join(outside, "keep.txt")
	if err := os.WriteFile(marker, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	raw := `{"lockfileVersion":1,"packages":{"../../important":{"version":"1.0.0",` +
		`"resolved":"` + srv.URL + `/foo/-/foo-1.0.0.tgz","integrity":"` + integrityOf(tarball) + `"}}}`
	if err := os.WriteFile(filepath.Join(proj, LockName), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errw := streams(t)
	o := &Options{Dir: proj, Registry: srv.URL, Store: filepath.Join(root, "store"), AllowHost: "127.0.0.1:1"}
	o.AllowHost = strings.TrimPrefix(srv.URL, "http://")
	if code := runInstall(o, true, out, errw); code == 0 {
		t.Fatalf("install accepted a lock with a traversal name; stderr: %s", contents(t, errw))
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("a directory outside the project was touched: %v", err)
	}
	if _, err := os.Stat(filepath.Join(proj, "node_modules")); !os.IsNotExist(err) {
		t.Fatalf("node_modules exists although the lock was refused: %v", err)
	}
}

// TestFetchTarballRefusesCrossHostRedirect: the host check must hold across
// HTTP redirects, otherwise a registry can point the download at any host.
func TestFetchTarballRefusesCrossHostRedirect(t *testing.T) {
	var hits int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Write([]byte("payload"))
	}))
	defer other.Close()
	//lint:ignore S1021 reg is read by the handler that is passed to its own
	// constructor, so the declaration and the assignment cannot be merged.
	var reg *httptest.Server
	reg = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".tgz") {
			http.Redirect(w, r, other.URL+"/evil.tgz", http.StatusFound)
			return
		}
		w.Write([]byte("tarball"))
	}))
	defer reg.Close()

	c := NewClient(reg.URL)
	cases := []struct{ name, rawURL string }{
		{"cross-host redirect", reg.URL + "/foo/-/foo-1.0.0.tgz"},
	}
	for _, tc := range cases {
		if _, err := c.FetchTarball(tc.rawURL, hostOf(reg.URL)); err == nil {
			t.Fatalf("%s: followed a redirect to another host", tc.name)
		}
	}
	if n := atomic.LoadInt32(&hits); n != 0 {
		t.Fatalf("the other host received %d request(s)", n)
	}

	// A redirect inside the allowed host stays allowed, and a foreign scheme is
	// refused before any request is sent.
	if _, err := c.FetchTarball(reg.URL+"/same-host", hostOf(reg.URL)); err != nil {
		t.Fatalf("same-host download refused: %v", err)
	}
	if _, err := c.FetchTarball("ftp://"+hostOf(reg.URL)+"/x.tgz", hostOf(reg.URL)); err == nil {
		t.Fatalf("download over ftp was accepted")
	}
}

// TestHelpReturnsInsteadOfExiting: --help is an answer, not an exit. kpm is a
// library in akmesh, so os.Exit here would end the host process.
func TestHelpReturnsInsteadOfExiting(t *testing.T) {
	out, errw := streams(t)
	if code := Main([]string{"install", "--help"}, out, errw); code != 0 {
		t.Fatalf("kpm install --help returned %d, want 0", code)
	}
	if got := contents(t, out); !strings.Contains(got, "Usage: kpm") {
		t.Fatalf("help text missing, got %q", got)
	}
	// The host keeps working after a help request.
	if code := Main([]string{"list", "--help"}, out, errw); code != 0 {
		t.Fatalf("kpm list --help returned %d, want 0", code)
	}
}

// TestExtractAcceptsDotsInNames: ".." is only an escape as a whole path
// segment. A file called foo..bar.js is legal and used to be refused.
func TestExtractAcceptsDotsInNames(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte("x")
	_ = tw.WriteHeader(&tar.Header{Name: "package/foo..bar.js", Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
	_, _ = tw.Write(body)
	_ = tw.WriteHeader(&tar.Header{Name: "package/sub/..hidden/x.js", Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
	_, _ = tw.Write(body)
	tw.Close()
	gz.Close()

	dir := t.TempDir()
	if err := Extract(buf.Bytes(), dir); err != nil {
		t.Fatalf("legal names were refused: %v", err)
	}
	for _, want := range []string{"foo..bar.js", filepath.Join("sub", "..hidden", "x.js")} {
		if _, err := os.Stat(filepath.Join(dir, want)); err != nil {
			t.Errorf("%s missing after extract: %v", want, err)
		}
	}
}

// TestExtractRefusesBackslashEscape: a Windows-built archive can carry
// backslashes, and "..\\evil" is an escape on Windows even though it is a
// harmless file name on Linux.
func TestExtractRefusesBackslashEscape(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte("x")
	_ = tw.WriteHeader(&tar.Header{Name: "package/..\\evil.js", Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
	_, _ = tw.Write(body)
	tw.Close()
	gz.Close()
	if err := Extract(buf.Bytes(), t.TempDir()); err == nil {
		t.Fatal("extract accepted a backslash escape")
	}
}

// TestAddWritesLockAndInstalls is the add path end to end: resolve from the
// registry, write the lock, unpack into node_modules.
func TestAddWritesLockAndInstalls(t *testing.T) {
	srv, tarball := fixture(t, map[string]string{
		"package.json": `{"name":"foo","version":"1.0.0","main":"index.js"}`,
		"index.js":     "module.exports = 'foo';\n",
	})
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"app","version":"0.0.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errw := streams(t)
	args := []string{"add", "foo", "--dir", dir, "--registry", srv.URL, "--store", filepath.Join(dir, "store")}
	if code := Main(args, out, errw); code != 0 {
		t.Fatalf("add exit %d: %s", code, contents(t, errw))
	}
	lock, err := ReadLock(dir)
	if err != nil {
		t.Fatalf("add did not write a lock: %v", err)
	}
	if pkg, ok := lock.Packages["foo"]; !ok || pkg.Version != "1.0.0" {
		t.Fatalf("lock has %v, want foo at 1.0.0 (tarball %d bytes)", lock.Packages, len(tarball))
	}
	if _, err := os.Stat(filepath.Join(dir, "node_modules", "foo", "index.js")); err != nil {
		t.Fatalf("foo is not in node_modules: %v", err)
	}
}

// TestVerifyReportsMissing: verify answers for the disk, not for the lock.
func TestVerifyReportsMissing(t *testing.T) {
	dir := t.TempDir()
	writeLock(t, dir, "https://registry.example/foo/-/foo-1.0.0.tgz", "sha512-AAAA")
	out, errw := streams(t)
	code := Main([]string{"verify", "--dir", dir, "--store", filepath.Join(dir, "store")}, out, errw)
	if code == 0 {
		t.Fatalf("verify accepted a lock whose package is not installed: %s", contents(t, out))
	}
	if !strings.Contains(contents(t, errw), "not in node_modules") {
		t.Fatalf("stderr %q, want a missing-package message", contents(t, errw))
	}
}

// TestListPrintsLock: list is the lock in name@version form, sorted.
func TestListPrintsLock(t *testing.T) {
	dir := t.TempDir()
	lock := NewLock()
	lock.Packages["zeta"] = LockedPackage{Version: "2.0.0"}
	lock.Packages["alpha"] = LockedPackage{Version: "1.0.0"}
	if err := lock.WriteLock(dir); err != nil {
		t.Fatal(err)
	}
	out, errw := streams(t)
	if code := Main([]string{"list", "--dir", dir}, out, errw); code != 0 {
		t.Fatalf("list exit %d: %s", code, contents(t, errw))
	}
	if got, want := contents(t, out), "alpha@1.0.0\nzeta@2.0.0\n"; got != want {
		t.Fatalf("list printed %q, want %q", got, want)
	}
}

// TestInstallRefusesForeignHost: a lock file cannot send a download somewhere
// else; the host in "resolved" must be the registry's.
func TestInstallRefusesForeignHost(t *testing.T) {
	srv, _ := fixture(t, map[string]string{"package.json": `{"name":"foo","version":"1.0.0"}`})
	dir := t.TempDir()
	writeLock(t, dir, "http://elsewhere.invalid/foo/-/foo-1.0.0.tgz", integrityOf([]byte("not the tarball")))
	out, errw := streams(t)
	args := []string{"install", "--dir", dir, "--registry", srv.URL, "--store", filepath.Join(dir, "store")}
	if code := Main(args, out, errw); code == 0 {
		t.Fatalf("install fetched from a host the registry did not name: %s", contents(t, out))
	}
	if !strings.Contains(contents(t, errw), "refusing to download from") {
		t.Fatalf("stderr %q, want the host refusal", contents(t, errw))
	}
}

// TestUnshareBreaksHardLinks: the store is hard-linked into node_modules, so a
// write through the linked path would change the store copy. unshare has to
// give every linked file its own inode first.
func TestUnshareBreaksHardLinks(t *testing.T) {
	root := t.TempDir()
	store := filepath.Join(root, "store")
	proj := filepath.Join(root, "proj")
	if err := os.MkdirAll(store, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	orig := filepath.Join(store, "index.js")
	if err := os.WriteFile(orig, []byte("store"), 0o644); err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(proj, "index.js")
	if err := os.Link(orig, linked); err != nil {
		t.Skipf("hard links are not supported here: %v", err)
	}
	if err := unshare(proj); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(linked, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(orig)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "store" {
		t.Fatalf("writing through the linked file changed the store copy: %q", got)
	}
}

// TestBuildESMCompatAddsRequire: --esm-compat gives an installed ES module a
// CommonJS entry and points the exports map at it, so require() finds it.
func TestBuildESMCompatAddsRequire(t *testing.T) {
	dir := t.TempDir()
	pkgDir := filepath.Join(dir, "node_modules", "mjs")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pkg := `{"name":"mjs","version":"1.0.0","type":"module","main":"index.mjs","exports":"./index.mjs"}`
	if err := os.WriteFile(filepath.Join(pkgDir, "package.json"), []byte(pkg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "index.mjs"), []byte("export const x = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errw := streams(t)
	if code := Main([]string{"build", "--esm-compat", "--dir", dir}, out, errw); code != 0 {
		t.Fatalf("build --esm-compat exit %d: %s", code, contents(t, errw))
	}
	after, err := os.ReadFile(filepath.Join(pkgDir, "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(after), "require") {
		t.Fatalf("package.json has no require condition after --esm-compat: %s (stdout %q)",
			after, contents(t, out))
	}
}

// TestResolveGraphRefusesConflict: two roots that cannot share one version of a
// transitive package must fail with the versions and their origins, never with
// a silent pick.
func TestResolveGraphRefusesConflict(t *testing.T) {
	sum := integrityOf([]byte("x"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/foo":
			io.WriteString(w, `{"name":"foo","dist-tags":{"latest":"2.0.0"},"versions":{`+
				`"1.0.0":{"name":"foo","version":"1.0.0","dist":{"tarball":"`+srvURL(r)+`/foo/-/foo-1.0.0.tgz","integrity":"`+sum+`"}},`+
				`"2.0.0":{"name":"foo","version":"2.0.0","dist":{"tarball":"`+srvURL(r)+`/foo/-/foo-2.0.0.tgz","integrity":"`+sum+`"}}}}`)
		case "/bar":
			io.WriteString(w, `{"name":"bar","dist-tags":{"latest":"1.0.0"},"versions":{`+
				`"1.0.0":{"name":"bar","version":"1.0.0","dependencies":{"foo":"^2.0.0"},`+
				`"dist":{"tarball":"`+srvURL(r)+`/bar/-/bar-1.0.0.tgz","integrity":"`+sum+`"}}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL)
	_, err := resolveGraph(c, map[string]string{"foo": "^1.0.0", "bar": "^1.0.0"})
	if err == nil {
		t.Fatal("two incompatible ranges resolved to one version")
	}
	msg := err.Error()
	if !strings.Contains(msg, "no single version of \"foo\"") {
		t.Fatalf("error %q does not name the conflict", msg)
	}
	for _, want := range []string{"^1.0.0 (package.json)", "^2.0.0 (bar@1.0.0)"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("error %q does not say who asked for %s", msg, want)
		}
	}
}

// srvURL is the scheme and host of a request, so a fixture can name itself.
func srvURL(r *http.Request) string { return "http://" + r.Host }

// slowRegistry serves p0, which depends on p1..p<n-1>, plus their tarballs.
// Every request waits delay(path) and the server records the most requests it
// had in flight at once. Names in missing answer 404.
func slowRegistry(t *testing.T, n int, delay func(path string) time.Duration, missing ...string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	tars := map[string][]byte{}
	for i := range n {
		name := fmt.Sprintf("p%d", i)
		tars[name] = makeTarball(t, map[string]string{"package.json": `{"name":"` + name + `","version":"1.0.0"}`})
	}
	var inflight, peak atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := inflight.Add(1)
		defer inflight.Add(-1)
		for p := peak.Load(); now > p && !peak.CompareAndSwap(p, now); p = peak.Load() {
		}
		time.Sleep(delay(r.URL.Path))
		name := strings.TrimPrefix(r.URL.Path, "/")
		if tgz, ok := strings.CutSuffix(strings.TrimPrefix(name, "t/"), ".tgz"); ok {
			w.Write(tars[tgz])
			return
		}
		if _, ok := tars[name]; !ok || slices.Contains(missing, name) {
			http.NotFound(w, r)
			return
		}
		deps := ""
		if name == "p0" {
			var d []string
			for i := 1; i < n; i++ {
				d = append(d, fmt.Sprintf(`"p%d":"^1.0.0"`, i))
			}
			deps = `"dependencies":{` + strings.Join(d, ",") + `},`
		}
		fmt.Fprintf(w, `{"name":%q,"dist-tags":{"latest":"1.0.0"},"versions":{"1.0.0":{"name":%q,"version":"1.0.0",%s`+
			`"dist":{"tarball":"%s/t/%s.tgz","integrity":%q}}}}`, name, name, deps, srvURL(r), name, integrityOf(tars[name]))
	}))
	t.Cleanup(srv.Close)
	return srv, &peak
}

// TestInstallFetchesInParallel: 21 packages behind 50ms of latency take 2.1s
// one request at a time. Packuments of one level and the tarballs are fetched
// in parallel, and the lock must not depend on which answer came first.
func TestInstallFetchesInParallel(t *testing.T) {
	// lat is the signal, everything the run costs besides waiting is noise. At
	// 50 ms the noise won on the Windows runner (1.07 s against a 1.05 s bar,
	// while the downloads themselves only wait a few hundred ms: process
	// start, store writes and the 15.6 ms timer tick dominate). 100 ms doubles
	// the signal, so the same half-of-sequential bar measures fetching again
	// instead of picking the slower machine.
	const n, lat = 21, 100 * time.Millisecond
	var locks []string
	for _, reverse := range []bool{false, true} {
		// The second run answers in the opposite order: p20 first, p1 last.
		srv, peak := slowRegistry(t, n, func(path string) time.Duration {
			var i int
			fmt.Sscanf(strings.TrimPrefix(strings.TrimPrefix(path, "/t"), "/"), "p%d", &i)
			if reverse {
				i = n - i
			}
			return lat + time.Duration(i)*time.Millisecond
		})
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"dependencies":{"p0":"^1.0.0"}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		out, errw := streams(t)
		start := time.Now()
		if code := Main([]string{"install", "--dir", dir, "--registry", srv.URL, "--store", filepath.Join(dir, "store")}, out, errw); code != 0 {
			t.Fatalf("install exit %d: %s", code, contents(t, errw))
		}
		took := time.Since(start)
		if peak.Load() < 2 {
			t.Fatalf("at most %d request in flight: downloads are sequential", peak.Load())
		}
		if seq := 2 * n * lat; took > seq/2 {
			t.Fatalf("install took %v, sequential would be %v", took, seq)
		}
		if _, err := os.Stat(filepath.Join(dir, "node_modules", fmt.Sprintf("p%d", n-1), "package.json")); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(dir, LockName))
		if err != nil {
			t.Fatal(err)
		}
		locks = append(locks, strings.ReplaceAll(string(b), srv.URL, "REG"))
	}
	if locks[0] != locks[1] {
		t.Fatalf("lock depends on download order:\n%s\n---\n%s", locks[0], locks[1])
	}
}

// TestResolveParallelErrorIsDeterministic: with two missing packages, the one
// a sequential walk meets first is reported, even when the other fails first.
func TestResolveParallelErrorIsDeterministic(t *testing.T) {
	srv, _ := slowRegistry(t, 10, func(path string) time.Duration {
		if path == "/p3" {
			return 100 * time.Millisecond
		}
		return 0
	}, "p3", "p7")
	_, err := resolveGraph(NewClient(srv.URL), map[string]string{"p0": "^1.0.0"})
	if err == nil || !strings.HasPrefix(err.Error(), "p3 (wanted by p0@1.0.0): package \"p3\" does not exist") {
		t.Fatalf("error %v, want the p3 failure", err)
	}
}

// TestFetchTarballIdleNotTotalDeadline: a body that keeps arriving must finish
// however long it takes, and a body that stops must fail after Idle. The
// steady body here takes six idle periods.
func TestFetchTarballIdleNotTotalDeadline(t *testing.T) {
	const idle = 200 * time.Millisecond
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for range 24 {
			w.Write(make([]byte, 1024))
			w.(http.Flusher).Flush()
			if r.URL.Path == "/stall.tgz" {
				select {
				case <-r.Context().Done():
				case <-time.After(10 * idle):
				}
				return
			}
			time.Sleep(idle / 4)
		}
	}))
	defer srv.Close()
	c := NewClient(srv.URL)
	if c.HTTP.Timeout != 0 {
		t.Fatalf("NewClient sets a total deadline of %v; it cuts slow downloads", c.HTTP.Timeout)
	}
	c.Idle = idle

	start := time.Now()
	data, err := c.FetchTarball(srv.URL+"/steady.tgz", "")
	if err != nil || len(data) != 24*1024 {
		t.Fatalf("steady body: %d bytes, %v", len(data), err)
	}
	if took := time.Since(start); took < 4*idle {
		t.Fatalf("steady body took %v, the test needs it longer than the idle limit", took)
	}

	start = time.Now()
	_, err = c.FetchTarball(srv.URL+"/stall.tgz", "")
	if err == nil || !strings.Contains(err.Error(), "no data for") {
		t.Fatalf("stalled body: err %v, want the idle failure", err)
	}
	if took := time.Since(start); took > 5*idle {
		t.Fatalf("stalled body failed after %v, want about %v", took, idle)
	}
}
