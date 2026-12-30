package nodejs

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ---- tiny wasm module builder ---------------------------------------------

func wasmULEB(buf *bytes.Buffer, v uint32) {
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		buf.WriteByte(b)
		if v == 0 {
			return
		}
	}
}

func wasmSection(id byte, content []byte) []byte {
	var out, sz bytes.Buffer
	out.WriteByte(id)
	wasmULEB(&sz, uint32(len(content)))
	out.Write(sz.Bytes())
	out.Write(content)
	return out.Bytes()
}

func wasmVec(items [][]byte) []byte {
	var out bytes.Buffer
	wasmULEB(&out, uint32(len(items)))
	for _, it := range items {
		out.Write(it)
	}
	return out.Bytes()
}

func wasmName(s string) []byte {
	var out bytes.Buffer
	wasmULEB(&out, uint32(len(s)))
	out.WriteString(s)
	return out.Bytes()
}

func wasmFuncType(params, results []byte) []byte {
	var out bytes.Buffer
	out.WriteByte(0x60)
	wasmULEB(&out, uint32(len(params)))
	out.Write(params)
	wasmULEB(&out, uint32(len(results)))
	out.Write(results)
	return out.Bytes()
}

// addModuleBytes builds the same small module the engine's own fixture uses:
// imports env.host_offset, exports add (calls the import), addf and memory,
// and writes "hello wasm" at memory offset 0.
func addModuleBytes() []byte {
	const i32, f64 = 0x7f, 0x7c
	var m bytes.Buffer
	m.WriteString("\x00asm")
	_ = binary.Write(&m, binary.LittleEndian, uint32(1))

	types := wasmVec([][]byte{
		wasmFuncType([]byte{i32, i32}, []byte{i32}),
		wasmFuncType([]byte{i32}, []byte{i32}),
		wasmFuncType([]byte{f64, f64}, []byte{f64}),
	})
	m.Write(wasmSection(1, types))

	var importFn bytes.Buffer
	importFn.Write(wasmName("env"))
	importFn.Write(wasmName("host_offset"))
	importFn.WriteByte(0x00)
	wasmULEB(&importFn, 1)
	m.Write(wasmSection(2, wasmVec([][]byte{importFn.Bytes()})))

	m.Write(wasmSection(3, wasmVec([][]byte{{0}, {2}})))

	var mem bytes.Buffer
	mem.WriteByte(0x00)
	wasmULEB(&mem, 1)
	m.Write(wasmSection(5, wasmVec([][]byte{mem.Bytes()})))

	expAdd := append(wasmName("add"), 0x00, 1)
	expAddf := append(wasmName("addf"), 0x00, 2)
	expMem := append(wasmName("memory"), 0x02, 0)
	m.Write(wasmSection(7, wasmVec([][]byte{expAdd, expAddf, expMem})))

	var addCode bytes.Buffer
	addCode.WriteByte(0)
	addCode.Write([]byte{0x20, 0x00, 0x20, 0x01, 0x6a, 0x10, 0x00, 0x0b})
	var addWrapped bytes.Buffer
	wasmULEB(&addWrapped, uint32(addCode.Len()))
	addWrapped.Write(addCode.Bytes())

	var addfCode bytes.Buffer
	addfCode.WriteByte(0)
	addfCode.Write([]byte{0x20, 0x00, 0x20, 0x01, 0xa0, 0x0b})
	var addfWrapped bytes.Buffer
	wasmULEB(&addfWrapped, uint32(addfCode.Len()))
	addfWrapped.Write(addfCode.Bytes())
	m.Write(wasmSection(10, wasmVec([][]byte{addWrapped.Bytes(), addfWrapped.Bytes()})))

	var data bytes.Buffer
	data.WriteByte(0x00)
	data.Write([]byte{0x41, 0x00, 0x0b})
	payload := []byte("hello wasm")
	wasmULEB(&data, uint32(len(payload)))
	data.Write(payload)
	m.Write(wasmSection(11, wasmVec([][]byte{data.Bytes()})))

	return m.Bytes()
}

func jsByteArray(name string, data []byte) string {
	parts := make([]string, len(data))
	for i, b := range data {
		parts[i] = fmt.Sprint(b)
	}
	return "var " + name + " = new Uint8Array([" + strings.Join(parts, ",") + "]);\n"
}

func startExportModuleBytes() []byte {
	return []byte{
		0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00,
		0x01, 0x04, 0x01, 0x60, 0x00, 0x00,
		0x02, 0x0d, 0x01, 0x03, 0x65, 0x6e, 0x76, 0x05, 0x74, 0x6f, 0x75, 0x63, 0x68, 0x00, 0x00,
		0x03, 0x03, 0x02, 0x00, 0x00,
		0x07, 0x10, 0x02, 0x06, 0x5f, 0x73, 0x74, 0x61, 0x72, 0x74, 0x00, 0x01,
		0x03, 0x72, 0x75, 0x6e, 0x00, 0x02,
		0x0a, 0x0b, 0x02, 0x04, 0x00, 0x10, 0x00, 0x0b, 0x04, 0x00, 0x10, 0x00, 0x0b,
	}
}

func loopModuleBytes() []byte {
	return []byte{
		0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00,
		0x01, 0x04, 0x01, 0x60, 0x00, 0x00,
		0x03, 0x02, 0x01, 0x00,
		0x07, 0x07, 0x01, 0x03, 0x72, 0x75, 0x6e, 0x00, 0x00,
		0x0a, 0x09, 0x01, 0x07, 0x00, 0x03, 0x40, 0x0c, 0x00, 0x0b, 0x0b,
	}
}

func runKuhlScript(t *testing.T, src string, timeout time.Duration) string {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s, err := NewSession(SessionOptions{Filename: "[wasm]", Stdout: f, Stderr: f, Timeout: timeout})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.RunBlock("wasm.js", src); err != nil {
		t.Fatalf("block: %v", err)
	}
	out, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// ---- WebAssembly tests ----------------------------------------------------

func TestWebAssemblyRoundTrip(t *testing.T) {
	src := jsByteArray("bytes", addModuleBytes()) + `
(async function () {
  var result = await WebAssembly.instantiate(bytes, { env: { host_offset: function (x) { return x + 1000; } } });
  var inst = result.instance;
  console.log("module=" + (result.module instanceof WebAssembly.Module));
  console.log("instance=" + (inst instanceof WebAssembly.Instance));
  console.log("add=" + inst.exports.add(2, 3));
  console.log("addf=" + inst.exports.addf(1.5, 2.25));
  var mem = inst.exports.memory;
  console.log("memClass=" + (mem instanceof WebAssembly.Memory));
  var view = new Uint8Array(mem.buffer, 0, 10);
  var s = "";
  for (var i = 0; i < 10; i++) s += String.fromCharCode(view[i]);
  console.log("mem=" + s);
})();
`
	out := runKuhlScript(t, src, 10*time.Second)
	for _, want := range []string{"module=true", "instance=true", "add=1005", "addf=3.75", "memClass=true", "mem=hello wasm"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
}

func TestWebAssemblyValidateCompileAndSyncConstructors(t *testing.T) {
	src := jsByteArray("bytes", addModuleBytes()) + jsByteArray("bad", []byte{9, 9, 9, 9}) + `
(async function () {
  console.log("valid=" + WebAssembly.validate(bytes));
  console.log("invalid=" + WebAssembly.validate(bad));
  var mod = await WebAssembly.compile(bytes);
  console.log("compiled=" + (mod instanceof WebAssembly.Module));
  var inst = await WebAssembly.instantiate(mod, { env: { host_offset: function (x) { return x; } } });
  console.log("twoStep=" + (inst instanceof WebAssembly.Instance) + " add=" + inst.exports.add(10, 20));

  var syncMod = new WebAssembly.Module(bytes);
  console.log("syncMod=" + (syncMod instanceof WebAssembly.Module));
  var syncInst = new WebAssembly.Instance(syncMod, { env: { host_offset: function (x) { return x + 1; } } });
  console.log("syncInst=" + (syncInst instanceof WebAssembly.Instance) + " add=" + syncInst.exports.add(1, 2));

  try {
    WebAssembly.compile(bad).then(function () { console.log("bad=resolved"); }, function (e) {
      console.log("badRejected=" + e.name + " instanceof=" + (e instanceof WebAssembly.CompileError));
    });
    await WebAssembly.instantiate(bytes, {});
  } catch (e) {
    console.log("missingImport=" + e.name + " instanceof=" + (e instanceof WebAssembly.LinkError));
  }
})();
`
	out := runKuhlScript(t, src, 10*time.Second)
	for _, want := range []string{
		"valid=true", "invalid=false", "compiled=true", "twoStep=true add=30",
		"syncMod=true", "syncInst=true add=4",
		"badRejected=CompileError instanceof=true",
		"missingImport=LinkError instanceof=true",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
}

func TestWebAssemblyMemory(t *testing.T) {
	src := `
var m = new WebAssembly.Memory({ initial: 1, maximum: 2 });
console.log("class=" + (m instanceof WebAssembly.Memory));
console.log("size=" + m.buffer.byteLength);
console.log("grow=" + m.grow(1));
console.log("grown=" + m.buffer.byteLength);
try { m.grow(2); console.log("over=no-throw"); } catch (e) { console.log("over=" + e.name); }
try { new WebAssembly.Memory({ initial: 1, shared: true, maximum: 2 }); } catch (e) { console.log("shared=" + e.name); }
`
	out := runKuhlScript(t, src, 10*time.Second)
	for _, want := range []string{"class=true", "size=65536", "grow=1", "grown=131072", "over=RangeError", "shared=TypeError"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
}

func growModuleBytes() []byte {
	const i32 = 0x7f
	var m bytes.Buffer
	m.WriteString("\x00asm")
	_ = binary.Write(&m, binary.LittleEndian, uint32(1))

	m.Write(wasmSection(1, wasmVec([][]byte{wasmFuncType([]byte{i32}, []byte{i32})})))
	m.Write(wasmSection(3, wasmVec([][]byte{{0}})))

	var mem bytes.Buffer
	mem.WriteByte(0x00)
	wasmULEB(&mem, 1)
	m.Write(wasmSection(5, wasmVec([][]byte{mem.Bytes()})))

	expMem := append(wasmName("memory"), 0x02, 0)
	expGrow := append(wasmName("grow"), 0x00, 0)
	m.Write(wasmSection(7, wasmVec([][]byte{expMem, expGrow})))

	var body bytes.Buffer
	body.WriteByte(0)
	body.Write([]byte{0x20, 0x00, 0x40, 0x00, 0x0b})
	var wrapped bytes.Buffer
	wasmULEB(&wrapped, uint32(body.Len()))
	wrapped.Write(body.Bytes())
	m.Write(wasmSection(10, wasmVec([][]byte{wrapped.Bytes()})))

	return m.Bytes()
}

func TestWebAssemblyModuleMemoryLimit(t *testing.T) {
	src := jsByteArray("bytes", growModuleBytes()) + `
WebAssembly.instantiate(bytes).then(function (r) {
  var ex = r.instance.exports;
  console.log("grow1=" + ex.grow(1));
  try {
    console.log("over=" + ex.grow(4096));
  } catch (e) {
    console.log("over=" + e.name);
  }
});
`
	out := runKuhlScript(t, src, 10*time.Second)
	if !strings.Contains(out, "grow1=1") {
		t.Errorf("module memory did not grow by one page:\n%s", out)
	}
	if !strings.Contains(out, "over=-1") {
		t.Errorf("module memory grew past 256 MiB instead of returning -1:\n%s", out)
	}
}

func TestWebAssemblyHostImportExceptionAndStart(t *testing.T) {
	src := jsByteArray("startBytes", startExportModuleBytes()) + `
function Boom(code) { this.code = code; }
(async function () {
  var touched = 0;
  var r = await WebAssembly.instantiate(startBytes, { env: {
    touch: function () { touched++; },
  } });
  console.log("afterInstantiate=" + touched);
  r.instance.exports.run();
  console.log("afterCall=" + touched);

  var bytes = new Uint8Array([` + byteList(addModuleBytes()) + `]);
  var r2 = await WebAssembly.instantiate(bytes, { env: { host_offset: function () { throw new Boom(42); } } });
  try {
    r2.instance.exports.add(1, 2);
    console.log("host=no-throw");
  } catch (e) {
    console.log("host=" + (e instanceof Boom) + " code=" + e.code);
  }
})();
`
	out := runKuhlScript(t, src, 10*time.Second)
	for _, want := range []string{"afterInstantiate=0", "afterCall=1", "host=true code=42"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
}

func byteList(data []byte) string {
	parts := make([]string, len(data))
	for i, b := range data {
		parts[i] = fmt.Sprint(b)
	}
	return strings.Join(parts, ",")
}

func TestWebAssemblyStreamingFromFetch(t *testing.T) {
	wasm := addModuleBytes()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/wasm")
		_, _ = w.Write(wasm)
	}))
	defer srv.Close()

	script := fmt.Sprintf(`
(async function () {
  var res = await fetch(%q);
  var r = await WebAssembly.instantiateStreaming(res, { env: { host_offset: function (x) { return x + 5; } } });
  console.log("inst=" + (r.instance instanceof WebAssembly.Instance) + " add=" + r.instance.exports.add(1, 2));

  var mod = await WebAssembly.compileStreaming(fetch(%q));
  console.log("compiled=" + (mod instanceof WebAssembly.Module));
})();
`, srv.URL+"/add.wasm", srv.URL+"/add.wasm")
	out := runKuhlScript(t, script, 10*time.Second)
	for _, want := range []string{"inst=true add=8", "compiled=true"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
}

func TestWebAssemblyTimeoutStopsLoop(t *testing.T) {
	src := jsByteArray("bytes", loopModuleBytes()) + `
WebAssembly.instantiate(bytes).then(function (r) {
  r.instance.exports.run();
  console.log("returned");
});
`
	f, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	start := time.Now()
	code := Run(Options{Source: src, Filename: "[wasm-timeout]", Stdout: f, Stderr: f, Timeout: 300 * time.Millisecond})
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("run took %v; timeout did not stop the wasm loop", took)
	}
	if code == 0 {
		t.Fatalf("a timed-out run must not report success")
	}
	out, _ := os.ReadFile(f.Name())
	if strings.Contains(string(out), "returned") {
		t.Fatalf("the wasm loop returned:\n%s", out)
	}
}

// ---- TLS fingerprint tests ------------------------------------------------

// captureClientHello starts a TCP listener that records the first TLS record
// (the ClientHello) of each connection and closes it.
func captureClientHello(t *testing.T) (string, <-chan []byte) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	ch := make(chan []byte, 4)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c interface {
				Read([]byte) (int, error)
				Close() error
				SetReadDeadline(time.Time) error
			}) {
				defer c.Close()
				_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
				head := make([]byte, 5)
				if _, err := io.ReadFull(c, head); err != nil {
					return
				}
				if head[0] != 0x16 {
					return
				}
				n := int(binary.BigEndian.Uint16(head[3:5]))
				body := make([]byte, n)
				if _, err := io.ReadFull(c, body); err != nil {
					return
				}
				select {
				case ch <- append(head, body...):
				default:
				}
			}(conn)
		}
	}()
	return ln.Addr().String(), ch
}

func hasGreaseCipher(hello []byte) bool {
	// TLS record 5, handshake header 4, version 2, random 32.
	i := 5 + 4 + 2 + 32
	if len(hello) < i+1 {
		return false
	}
	sidLen := int(hello[i])
	i += 1 + sidLen
	if len(hello) < i+2 {
		return false
	}
	suitesLen := int(binary.BigEndian.Uint16(hello[i : i+2]))
	i += 2
	if suitesLen%2 != 0 || len(hello) < i+suitesLen {
		return false
	}
	for j := i; j < i+suitesLen; j += 2 {
		v := binary.BigEndian.Uint16(hello[j : j+2])
		if v&0x0f0f == 0x0a0a && v>>8 == v&0xff {
			return true
		}
	}
	return false
}

// TestFetchSendsChromeClientHello proves fetch goes through browserhttp (uTLS
// Chrome preset) rather than Go's default TLS stack: Chrome's ClientHello
// carries a GREASE cipher suite, Go's does not.
func TestFetchSendsChromeClientHello(t *testing.T) {
	addr, hellos := captureClientHello(t)
	script := fmt.Sprintf(`fetch("https://%s/probe").then(function(){ console.log("ok"); }, function(e){ console.log("failed=" + e.name); });`, addr)
	runKuhlScript(t, script, 10*time.Second)
	select {
	case hello := <-hellos:
		if !hasGreaseCipher(hello) {
			t.Fatalf("fetch ClientHello has no GREASE cipher (not a Chrome fingerprint), %d bytes", len(hello))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no ClientHello captured for fetch")
	}
}

// TestHTTPSRequestSendsChromeClientHello is the same proof for the https
// module (transportFor in http.go).
func TestHTTPSRequestSendsChromeClientHello(t *testing.T) {
	addr, hellos := captureClientHello(t)
	script := fmt.Sprintf(`
var https = require("https");
var req = https.get("https://%s/probe", { rejectUnauthorized: false }, function (res) { res.resume(); });
req.on("error", function (e) { console.log("failed=" + e.code); });
`, addr)
	runKuhlScript(t, script, 10*time.Second)
	select {
	case hello := <-hellos:
		if !hasGreaseCipher(hello) {
			t.Fatalf("https.get ClientHello has no GREASE cipher (not a Chrome fingerprint), %d bytes", len(hello))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no ClientHello captured for https.get")
	}
}

// TestHTTPSStillWorksWithChromeTLS exercises a real TLS exchange through the
// swapped transport with rejectUnauthorized:false (the option http.go passes
// to browserhttp's InsecureSkipVerify).
func TestHTTPSStillWorksWithChromeTLS(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"hello": "tls"})
	}))
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "https://")
	script := fmt.Sprintf(`
var https = require("https");
var req = https.get("https://%s/", { rejectUnauthorized: false }, function (res) {
  var body = "";
  res.setEncoding("utf8");
  res.on("data", function (c) { body += c; });
  res.on("end", function () { console.log("status=" + res.statusCode + " body=" + body.trim()); });
});
req.on("error", function (e) { console.log("error=" + e.message); });
`, addr)
	out := runKuhlScript(t, script, 10*time.Second)
	if !strings.Contains(out, `status=200 body={"hello":"tls"}`) {
		t.Fatalf("https exchange through Chrome TLS failed:\n%s", out)
	}
}

// memoryOnlyModuleBytes is a module with one unexported memory of minPages
// pages and nothing else.
func memoryOnlyModuleBytes(minPages uint32) []byte {
	var mem bytes.Buffer
	mem.WriteByte(0x00)
	wasmULEB(&mem, minPages)
	return append([]byte("\x00asm\x01\x00\x00\x00"), wasmSection(5, wasmVec([][]byte{mem.Bytes()}))...)
}

// Instances are only released when the session ends, so their memories are
// counted against one budget per session instead of growing without bound.
func TestWebAssemblySessionMemoryBudget(t *testing.T) {
	src := jsByteArray("bytes", memoryOnlyModuleBytes(64)) + `
var mod = new WebAssembly.Module(bytes);
var made = 0, err = null;
try { for (; made < 100; made++) new WebAssembly.Instance(mod, {}); } catch (e) { err = e; }
console.log("made=" + made);
console.log("err=" + (err && err.name) + " range=" + (err instanceof RangeError));
WebAssembly.instantiate(mod).then(function () { console.log("async=resolved"); }, function (e) { console.log("async=" + e.name); });
`
	out := runKuhlScript(t, src, 30*time.Second)
	for _, want := range []string{"made=64\n", "err=RangeError range=true\n", "async=RangeError\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
}

// The budget covers growth too: two instances together cannot pass it, even
// though each stays below the per-memory cap.
func TestWebAssemblySessionBudgetCoversGrowth(t *testing.T) {
	src := jsByteArray("bytes", growModuleBytes()) + `
var mod = new WebAssembly.Module(bytes);
var a = new WebAssembly.Instance(mod, {}).exports, b = new WebAssembly.Instance(mod, {}).exports;
console.log("a=" + a.grow(3199));
console.log("b=" + b.grow(1600));
try { b.memory.grow(1600); console.log("jsgrow=no-throw"); } catch (e) { console.log("jsgrow=" + e.name + " " + (e instanceof RangeError)); }
console.log("small=" + b.grow(1));
`
	out := runKuhlScript(t, src, 30*time.Second)
	for _, want := range []string{"a=1\n", "b=-1\n", "jsgrow=RangeError true\n", "small=1\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
}

// Answers measured with node v22.20.0: an out-of-range delta or descriptor is
// a TypeError, growing past the maximum a real RangeError, and grow detaches
// the old buffer.
func TestWebAssemblyMemoryArgumentsLikeNode(t *testing.T) {
	src := `
var m = new WebAssembly.Memory({ initial: 1, maximum: 10 });
[2 ** 48, 2 ** 32, -1, NaN].forEach(function (d) {
  try { m.grow(d); console.log("grow(" + d + ")=no-throw " + m.buffer.byteLength); } catch (e) { console.log("grow(" + d + ")=" + e.name); }
});
try { m.grow(4294967295); } catch (e) { console.log("max=" + e.name + " " + (e instanceof RangeError)); }
var old = m.buffer;
console.log("grow1=" + m.grow(1));
console.log("detached=" + old.byteLength + " new=" + m.buffer.byteLength + " stable=" + (m.buffer === m.buffer));
try { new WebAssembly.Memory({ initial: 2 ** 32 }); } catch (e) { console.log("initial=" + e.name); }
try { new WebAssembly.Memory({ initial: -1 }); } catch (e) { console.log("negative=" + e.name); }
try { new WebAssembly.Memory({ initial: 1, maximum: 2 ** 32 }); } catch (e) { console.log("maximum=" + e.name); }
WebAssembly.instantiate(42).catch(function (e) { console.log("nonbuffer=" + e.name + " " + (e instanceof TypeError)); });
`
	out := runKuhlScript(t, src, 10*time.Second)
	for _, want := range []string{
		"grow(281474976710656)=TypeError\n", "grow(4294967296)=TypeError\n", "grow(-1)=TypeError\n", "grow(NaN)=TypeError\n",
		"max=RangeError true\n", "grow1=1\n", "detached=0 new=131072 stable=true\n",
		"initial=TypeError\n", "negative=TypeError\n", "maximum=TypeError\n", "nonbuffer=TypeError true\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
}

// An exported memory's buffer views the instance's memory; after grow the old
// buffer is detached instead of aliasing memory the instance no longer uses.
func TestWebAssemblyExportedGlobals(t *testing.T) {
	globals := []byte{
		0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00,
		0x06, 0x0b, 0x02, 0x7f, 0x00, 0x41, 0x2a, 0x0b, 0x7f, 0x01, 0x41, 0x07, 0x0b,
		0x07, 0x19, 0x02, 0x0b, 0x5f, 0x5f, 0x68, 0x65, 0x61, 0x70, 0x5f, 0x62, 0x61, 0x73, 0x65, 0x03, 0x00, 0x07, 0x63, 0x6f, 0x75, 0x6e, 0x74, 0x65, 0x72, 0x03, 0x01,
	}
	src := jsByteArray("bytes", globals) + `
WebAssembly.instantiate(bytes).then(function (r) {
  var ex = r.instance.exports;
  console.log(Object.keys(ex).sort().join(","));
  console.log(ex.__heap_base.value, ex.counter.value);
  ex.counter.value = 9;
  console.log(ex.counter.value);
});
`
	out := runKuhlScript(t, src, 10*time.Second)
	for _, want := range []string{"__heap_base,counter\n", "42 7\n", "9\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
}

// An exported memory's buffer views the instance's memory; after grow the old
// buffer is detached instead of aliasing memory the instance no longer uses.
func TestWebAssemblyExportedMemoryGrowDetaches(t *testing.T) {
	src := jsByteArray("bytes", growModuleBytes()) + `
WebAssembly.instantiate(bytes).then(function (r) {
  var ex = r.instance.exports, mem = ex.memory;
  var old = mem.buffer;
  ex.grow(1);
  console.log("old=" + old.byteLength + " new=" + mem.buffer.byteLength + " stable=" + (mem.buffer === mem.buffer));
  new Uint8Array(mem.buffer)[0] = 7;
  console.log("shared=" + new Uint8Array(mem.buffer)[0]);
});
`
	out := runKuhlScript(t, src, 10*time.Second)
	for _, want := range []string{"old=0 new=131072 stable=true\n", "shared=7\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
}
