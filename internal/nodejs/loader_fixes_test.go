package nodejs_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, dir, rel, content string) string {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// Node resolves the entry script through a symlink, so a relative require in
// node_modules/.bin/svelte-kit finds its own files and __filename is the real
// path.
func TestEntrySymlinkResolvesToRealPath(t *testing.T) {
	dir := t.TempDir()
	main := writeFile(t, dir, "lib/main.js", "console.log(require('./impl.js'));\nconsole.log(require('path').basename(__filename));\n")
	writeFile(t, dir, "lib/impl.js", "module.exports = 'impl';\n")
	linkDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(linkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(linkDir, "tool")
	if err := os.Symlink(main, link); err != nil {
		t.Skipf("symlink not available: %v", err)
	}
	r := run(t, dir, filepath.Join("bin", "tool"))
	if r.code != 0 || r.stdout != "impl\nmain.js\n" {
		t.Fatalf("code %d stdout %q stderr %q", r.code, r.stdout, r.stderr)
	}
}

func TestImportMetaValues(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "meta.mjs", `
import { pathToFileURL } from "node:url";
import path from "node:path";
console.log(import.meta.url.endsWith("/meta.mjs"));
console.log(path.basename(import.meta.filename) === "meta.mjs");
console.log(import.meta.dirname.length > 0);
console.log(new URL("./x.txt", import.meta.url).href === pathToFileURL(path.join(import.meta.dirname, "x.txt")).href);
console.log(new URL("../up.txt", import.meta.url).href.endsWith("/up.txt"));
`)
	r := run(t, dir, "meta.mjs")
	want := "true\ntrue\ntrue\ntrue\ntrue\n"
	if r.code != 0 || r.stdout != want {
		t.Fatalf("code %d stdout %q stderr %q", r.code, r.stdout, r.stderr)
	}
}

func TestDynamicImportResolvesFromCallerWithQueryAndURL(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "sub/target.js", "module.exports = 'target';\n")
	writeFile(t, dir, "sub/mod.js", "module.exports = import('./target.js').then((m) => m.default);\n")
	writeFile(t, dir, "main.js", `
const { pathToFileURL } = require("node:url");
const path = require("node:path");
const target = path.join(__dirname, "sub", "target.js");
const url = pathToFileURL(target).href;
Promise.all([
  require("./sub/mod.js"),
  import("./sub/target.js?ts=1").then((m) => m.default),
  import(url).then((m) => m.default),
  import(url + "?ts=1").then((m) => m.default),
]).then((v) => console.log(v.join(",")));
`)
	r := run(t, dir, "main.js")
	if r.code != 0 || r.stdout != "target,target,target,target\n" {
		t.Fatalf("code %d stdout %q stderr %q", r.code, r.stdout, r.stderr)
	}
}

func TestESMImportTakesImportCondition(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "node_modules/onlyimport/package.json", `{"name":"onlyimport","type":"module","exports":{".":{"import":"./index.js"}}}`)
	writeFile(t, dir, "node_modules/onlyimport/index.js", "export default 42;\n")
	writeFile(t, dir, "main.mjs", "import x from 'onlyimport'; console.log(x);\n")
	r := run(t, dir, "main.mjs")
	if r.code != 0 || r.stdout != "42\n" {
		t.Fatalf("esm import: code %d stdout %q stderr %q", r.code, r.stdout, r.stderr)
	}
	writeFile(t, dir, "main.cjs", "try { require('onlyimport'); } catch (e) { console.log(e.code); }\n")
	r = run(t, dir, "main.cjs")
	if r.code != 0 || r.stdout != "ERR_PACKAGE_PATH_NOT_EXPORTED\n" {
		t.Fatalf("require must refuse: code %d stdout %q stderr %q", r.code, r.stdout, r.stderr)
	}
}

func TestFunctionConstructorRewritesDynamicImport(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "target.js", "module.exports = 'via function';\n")
	writeFile(t, dir, "main.js", `
const { pathToFileURL } = require("node:url");
const path = require("node:path");
const dynamicImport = new Function("file", "return import(file)");
dynamicImport(pathToFileURL(path.join(__dirname, "target.js")).href)
  .then((m) => console.log(m.default));
`)
	r := run(t, dir, "main.js")
	if r.code != 0 || r.stdout != "via function\n" {
		t.Fatalf("code %d stdout %q stderr %q", r.code, r.stdout, r.stderr)
	}
}

func TestAsyncGeneratorPrototypeProbeSurvivesTransform(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "main.mjs", `
const proto = Object.getPrototypeOf(Object.getPrototypeOf(async function* () {}).prototype);
console.log(typeof proto);
console.log(proto === Object.prototype);
`)
	r := run(t, dir, "main.mjs")
	if r.code != 0 || strings.TrimSpace(r.stdout) != "object\ntrue" {
		t.Fatalf("code %d stdout %q stderr %q", r.code, r.stdout, r.stderr)
	}
}

// "type": "module" speaks about .js files; a .json beside them stays JSON.
func TestJSONImportInModulePackage(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "package.json", `{"type":"module"}`)
	writeFile(t, dir, "data.json", `{"a":1}`)
	writeFile(t, dir, "main.js", `import d from "./data.json" with { type: "json" }; console.log(d.a);`)
	if r := run(t, dir, "main.js"); r.code != 0 || r.stdout != "1\n" {
		t.Fatalf("code %d stdout %q stderr %q", r.code, r.stdout, r.stderr)
	}
}

// TestNativeAddonIsNamed: kuhl has no N-API; the error says so, with node's
// code, instead of a SyntaxError about the machine code (rollup 4).
func TestNativeAddonIsNamed(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "addon.node", "\x7fELF\x02\x01")
	main := writeFile(t, dir, "main.js", `try { require("./addon.node"); } catch (e) { console.log(e.code, /native addons/.test(e.message)); }`)
	if r := run(t, dir, main); r.stdout != "ERR_DLOPEN_FAILED true\n" {
		t.Fatalf("exit %d, got %q (stderr %q)", r.code, r.stdout, r.stderr)
	}
}
