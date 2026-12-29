package nodejs_test

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestZlibReallyCompresses: zlib used to be a shape without work. A zip reader
// inflates every entry, so the module has to compress and decompress for real.
func TestZlibReallyCompresses(t *testing.T) {
	dir := t.TempDir()
	r := run(t, dir, "-e", `
var z = require("zlib");
var text = "knoten und drache, immer wieder";
var gz = z.gzipSync(Buffer.from(text));
var raw = z.deflateRawSync(Buffer.from(text));
console.log("gzip:" + (z.gunzipSync(gz).toString() === text));
console.log("raw:" + (z.inflateRawSync(raw).toString() === text));
var s = z.createInflateRaw();
var parts = [];
s.on("data", function (c) { parts.push(Buffer.from(c)); });
s.on("end", function () { console.log("stream:" + (Buffer.concat(parts).toString() === text)); });
s.write(raw);
s.end();
`)
	want := "gzip:true\nraw:true\nstream:true\n"
	if r.stdout != want {
		t.Fatalf("zlib\n  got  %q\n  want %q\n  stderr %q", r.stdout, want, r.stderr)
	}
}

// TestZlibCallbacks: every callback form does its own work. All six used to
// inflate, so a zip writer got an error instead of its entry.
func TestZlibCallbacks(t *testing.T) {
	r := run(t, t.TempDir(), "-e", `
var z = require("zlib");
var text = "knoten und drache, immer wieder";
[["deflateRaw", "inflateRaw"], ["deflate", "inflate"], ["gzip", "gunzip"]].forEach(function (p) {
  z[p[0]](Buffer.from(text), { level: 6 }, function (err, packed) {
    if (err) { console.log(p[0] + ":" + err.message); return; }
    z[p[1]](packed, function (err, plain) { console.log(p[0] + ":" + (err ? err.message : plain.toString() === text)); });
  });
});
z.gunzip(Buffer.from("kein gzip"), function (err, out) { console.log("bad:" + (err instanceof Error) + ":" + out); });
`)
	for _, want := range []string{"deflateRaw:true\n", "deflate:true\n", "gzip:true\n", "bad:true:undefined\n"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("missing %q in %q (stderr %q)", want, r.stdout, r.stderr)
		}
	}
}

// TestURLParseLegacy: playwright's httpRequest starts with url.parse, and the
// old field names are what it reads.
func TestURLParseLegacy(t *testing.T) {
	dir := t.TempDir()
	r := run(t, dir, "-e", `
var url = require("url");
var u = url.parse("https://a:b@host.example:8080/p/q?x=1&y=2#h");
console.log([u.protocol, u.host, u.port, u.auth, u.pathname, u.query, u.hash].join("|"));
console.log(url.format(u));
var q = url.parse("/pfad?a=1&b=2", true);
console.log(JSON.stringify(q.query));
console.log(String(typeof url.URL));
`)
	want := "https:|host.example:8080|8080|a:b|/p/q|x=1&y=2|#h\n" +
		"https://a:b@host.example:8080/p/q?x=1&y=2#h\n" +
		"{\"a\":\"1\",\"b\":\"2\"}\nfunction\n"
	if r.stdout != want {
		t.Fatalf("url\n  got  %q\n  want %q\n  stderr %q", r.stdout, want, r.stderr)
	}
}

// TestFileDescriptors: a writer keeps one descriptor open, and a reader asks for
// a position. Both were wrong: the position was dropped because goja hands whole
// numbers out as int64 and the code only looked at float64.
func TestFileDescriptors(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "daten.txt"), []byte("ABCDEFGH"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := run(t, dir, "-e", `
var fs = require("fs");
var fd = fs.openSync("daten.txt", "r");
var b = Buffer.alloc(3);
fs.readSync === undefined;
fs.read(fd, b, 0, 3, 5, function (e, n) {
  console.log("bei5:" + b.toString() + " n:" + n);
  fs.fstat(fd, function (e2, st) { console.log("size:" + st.size); });
  fs.close(fd, function () {
    var out = fs.openSync("neu.txt", "w");
    fs.writeSync(out, "hallo ");
    fs.writeSync(out, Buffer.from("welt"));
    fs.closeSync(out);
    console.log("inhalt:" + fs.readFileSync("neu.txt", "utf8"));
  });
});
`)
	// inhalt comes before size: the write/close calls are synchronous, the fstat
	// answer arrives on the loop, as it does in node.
	want := "bei5:FGH n:3\ninhalt:hallo welt\nsize:8\n"
	if r.stdout != want {
		t.Fatalf("descriptors\n  got  %q\n  want %q\n  stderr %q", r.stdout, want, r.stderr)
	}
}

// TestHTTPResponseStreams: the answer is a stream now. pipe() has to write the
// body into a file while it arrives - the shape a download needs, and the reason
// a 169 MB archive never sits in memory.
func TestHTTPResponseStreams(t *testing.T) {
	body := strings.Repeat("knotenband-", 20000) // 220 kB, more than one chunk
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", itoa(len(body)))
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	host, port, _ := net.SplitHostPort(u.Host)

	dir := t.TempDir()
	env := []string{"HOST=" + host, "PORT=" + port}
	script := `
var http = require("http");
var fs = require("fs");
var chunks = 0, bytes = 0;
var req = http.get({ hostname: process.env.HOST, port: Number(process.env.PORT), path: "/" }, function (res) {
  var file = fs.createWriteStream("geladen.txt");
  file.on("close", function () {
    console.log("datei:" + fs.statSync("geladen.txt").size);
    console.log("chunks:" + (chunks > 1));
  });
  res.pipe(file);
  res.on("data", function (c) { chunks++; bytes += c.length; });
  res.on("end", function () { console.log("bytes:" + bytes); });
});
`
	r := runEnv(t, dir, env, "-e", script)
	if r.code != 0 {
		t.Fatalf("kuhl exited %d: %s", r.code, r.stderr)
	}
	// The file closes before the response reports its end: the pipe writes the
	// last chunk, the writable finishes, and only then does res finish its own
	// events on the next turn of the loop.
	want := "datei:" + itoa(len(body)) + "\nchunks:true\nbytes:" + itoa(len(body)) + "\n"
	if r.stdout != want {
		t.Fatalf("stream\n  got  %q\n  want %q\n  stderr %q", r.stdout, want, r.stderr)
	}
}

func itoa(n int) string {
	return strings.TrimSpace(strings.Repeat(" ", 0) + intToString(n))
}

func intToString(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

// TestBufferCopy: yauzl copies the extra field of every zip entry with
// Buffer#copy. Without it the first entry that carries one never arrived - no
// error, no entry, a zip reader waiting forever. A small archive with a
// timestamp extra field is the shape that showed it.
func TestBufferCopy(t *testing.T) {
	dir := t.TempDir()
	r := run(t, dir, "-e", `
var b = Buffer.from([1,2,3,4]);
var t = Buffer.alloc(4);
console.log("n:" + b.copy(t, 0, 1, 3));
console.log("hex:" + t.toString("hex"));
var whole = Buffer.alloc(2);
console.log("ganz:" + b.copy(whole));
console.log("hex2:" + whole.toString("hex"));
var slice = Buffer.alloc(2);
console.log("gross:" + b.copy(slice, 0, 2, 99));
`)
	// whole is 2 bytes, so only 2 are copied - node answers the number written.
	want := "n:2\nhex:02030000\nganz:2\nhex2:0102\ngross:2\n"
	if r.stdout != want {
		t.Fatalf("buffer copy\n  got  %q\n  want %q\n  stderr %q", r.stdout, want, r.stderr)
	}
}

// TestCloseOutrunsThreadPoolCallback: the tier rule behind kuhl-4sc, checked
// many rounds in one process instead of once per run. A close written after an
// fstat has to report first, every time - in node it comes from the same turn
// while the fstat waits for the thread pool. Reverting the two tiers brings
// back the flake, and one run in five is not a test.
func TestCloseOutrunsThreadPoolCallback(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "daten.txt"), []byte("ABCDEFGH"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := run(t, dir, "-e", `
var fs = require("fs");
var order = "";
var pending = 0;
var rounds = 0;
function round() {
  var fd = fs.openSync("daten.txt", "r");
  var b = Buffer.alloc(1);
  pending = 0;
  fs.read(fd, b, 0, 1, 0, function () {
    fs.fstat(fd, function () { order += "s"; done(); });
    fs.close(fd, function () { order += "c"; done(); });
  });
}
function done() {
  pending++;
  if (pending < 2) return;
  rounds++;
  if (rounds < 100) { round(); return; }
  console.log(order);
}
round();
`)
	if got := r.stdout; got != strings.Repeat("cs", 100)+"\n" {
		t.Fatalf("close and fstat order\n  got  %q\n  want 100 times cs\n  stderr %q", got, r.stderr)
	}
}
