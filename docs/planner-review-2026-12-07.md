# Planner-Review kuhl, 07.12.2026

Lauf: planner-Profil (gemini-4-neon), Commit 7a099e4, Dauer rund 11 Minuten.
Der Planner hat gelesen, geprüft und geschrieben - kein Code wurde von ihm geändert.
Prüfungen im Lauf: gofmt ohne Fund, go build ./... fuer 6 Pakete, go vet ./... ohne Meldung,
go test -count=1 -v ./...: 39 Top-Level-Tests, 0 Fehlschlag, 0 Skip.

## Tickets zu den Befunden (Reihenfolge = Rangfolge nach Kosten)

1. kuhl-rg6, K2-1: Pfadausbruch über Paketnamen in kuhl.lock bei kpm install
2. kuhl-sae, K2-2: Redirect-Bypass der Host-Prüfung in kpm FetchTarball
3. kuhl-afs, K1-1: process.exit und exitCode aus Timern und Promises
4. kuhl-5rm, K1-2: platform liefert windows statt win32
5. kuhl-r62, K1-3: crypto digest ohne Argument
6. kuhl-7s4, K1-4: events.once und newListener
7. kuhl-9rc, K1-5: path.format-Panic und posix.relative
8. kuhl-cnu, K2-5: activeProcess Race und os.Exit in kpm --help
9. kuhl-1xh, K2-3: Fehlende Ressourcen- und Laufzeitgrenzen
10. kuhl-9xd, K1-6: fs-Semantik: realpath, unlink, mtime
11. kuhl-ely, K1-7: require: NODE_PATH, exports-Fallback, Shebang, Global-Scope
12. kuhl-ea5, K2-4: tarball-Pfadprüfung und exports-Traversal
13. kuhl-zwg, K1-8: createReadStream-Fehler und Transform flush
14. kuhl-53c, K1-9: assert.throws, AssertionError, utf16le
15. kuhl-ijc, K1-10: kuhl -p mit mehreren Statements
16. kuhl-fp0, K3-2: Stille Skips und fehlende kpm-Tests
17. kuhl-tc1, K3-3: kpm: WriteLock-Fehler, Zähler, --dir
18. kuhl-jxo, K4-2: CI: race, Cross-OS-vet, stille Skips
19. kuhl-iea, K3-1: Doppelter Code

Jeder Befund unten nennt Belegstelle, Soll, Aufwand und die Prüfung, die den Fix beweist.

---
# Code-Review und Empfehlungen für kuhl

Stand: 2026-12-07
Projektwurzel: `/root/kuhl`
Geprüfter Commit-Stand: `7a099e4` (Branch `master`, sauberer Arbeitsbaum laut `git status -s`)
Go-Version auf diesem Host: `go1.27.4 linux/amd64`

---

## 1. Ausgeführte Prüfungen (Ist-Zustand)

Alle freigegebenen Prüfkommandos wurden am 2026-12-07 in `/root/kuhl` ausgeführt:

- `git status -s`: Exit 0, keine Änderungen.
- `gofmt -l .`: Exit 0, 0 unformatierte Dateien.
- `go build ./...`: Exit 0, alle 6 Pakete bauen fehlerfrei.
- `go vet ./...`: Exit 0, 0 Meldungen.
- `go list ./...`: 6 Pakete im Modul:
  - `github.com/gurucoyote/kuhl` (`[no test files]`)
  - `github.com/gurucoyote/kuhl/cmd/kpm` (`[no test files]`)
  - `github.com/gurucoyote/kuhl/cmd/kuhl` (`[no test files]`)
  - `github.com/gurucoyote/kuhl/internal/browser/cdp`
  - `github.com/gurucoyote/kuhl/internal/nodejs`
  - `github.com/gurucoyote/kuhl/kpm`
- `go test -count=1 -v ./...`: Exit 0, 0 Fehlschläge, 0 Skips auf diesem Linux-Host:
  - `internal/browser/cdp`: 1 Test (`TestCopiesAreMarked`), PASS (0.005s)
  - `internal/nodejs`: 31 Top-Level-Tests (davon `TestSameAsRealNode` mit 16 Subtests = 46 Testläufe), alle PASS (6.431s), inklusive `TestBrowserAgainstRealChromium` und `TestStreamPackages`
  - `kpm`: 7 Top-Level-Tests, alle PASS (0.135s)
  - Gesamt: 6 Pakete (3 mit Tests, 3 ohne Testdateien), 39 Top-Level-Tests (55 inkl. Subtests), 0 Fehlschläge, 0 Skips.

Hinweis: Trotz grüner Suite deckt das Review mehrere echte Bugs der Klasse 1 und 2 auf, weil entscheidende Pfade (async `process.exit`, `crypto.digest()` ohne Argument, `events.once`, `path.format({})`, Windows-`platform`, `kpm`-Lock-Pfadausbruch, `kpm`-Redirect-Bypass) heute nicht oder nur hohl getestet sind.

---

## 2. Rangfolge nach Kosten

Sortiert nach: was bricht, was kostet der Fix, was kostet es, es zu lassen.

| Rang | ID | Klasse | Befund (Kurz) | Was bricht / Risiko | Aufwand | Kosten des Lassens |
|---|---|---|---|---|---|---|
| 1 | K2-1 | 2 | Pfadausbruch über Paketname in `kuhl.lock` (`kpm/install.go:71`) | `os.RemoveAll` + Datei-Write außerhalb des Projekts | klein | Hoch: feindliches `kuhl.lock` löscht/überschreibt beliebige Verzeichnisse |
| 2 | K2-2 | 2 | HTTP-Redirect-Bypass in `kpm.FetchTarball` (`kpm/registry.go:127`) | `allowHost`-Sperre durch 302-Redirect umgehbar (SSRF) | klein | Hoch: dokumentierte Sicherheitsgarantie ("nur erlaubter Host") gebrochen |
| 3 | K1-1 | 1 | `process.exit()` / `process.exitCode` aus Timern & Promises kaputt (`runtime.go:67,140`) | `setTimeout(() => process.exit(0))` endet mit Exit 1; async `exitCode` wird ignoriert | klein | Hoch: jedes asynchrone Node-CLI-Skript liefert falschen Exitcode |
| 4 | K1-2 | 1 | `process.platform` & `os.platform()` liefern `"windows"` statt `"win32"` (`process.go:48`, `osmod.go:34`) | Jede Windows-Weiche in npm-Paketen (`=== 'win32'`) greift nicht | klein | Hoch auf Windows: Plattform-Verhalten bricht still, von hohlem Test verdeckt |
| 5 | K1-3 | 1 | `hash.digest()` / `hmac.digest()` ohne Argument wirft `Unknown encoding: undefined` (`crypto.go:48,92`) | Standard-Node-Aufruf für binäre Digests crasht immer | klein | Hoch: verbreitetes Idiom in Krypto-/Auth-Paketen |
| 6 | K1-4 | 1 | `events.once()` wirft immer `ReferenceError`; `newListener` wirft `TypeError` (`events.js:35,132`) | `events.once(ee, 'x')` ist komplett unbrauchbar | klein | Mittel-Hoch: sofortiger Absturz bei Nutzung von `events.once` |
| 7 | K1-5 | 1 | `path.format({})` Go-Nil-Panic; `path.posix.relative` nutzt OS-`filepath.Abs` (`path.go:76,113`) | Ungefangene Go-Panic bei partiellen Objekten; Windows-Backslashes in `path/posix` | klein | Mittel: Go-Panic statt sauberem Ergebnis |
| 8 | K2-5 | 2 | Globaler `activeProcess` Data Race (`process.go:33`) + `os.Exit(0)` in `kpm/flags.go:41` | Cross-Run-Stream-Leak bei parallelem `kuhl.Run`; Host-Kill bei `kpm --help` | klein | Hoch für Einbetter (`akmesh` / Multicall-Host) |
| 9 | K2-3 | 2 | Fehlende Ressourcen-Limits (`http.go:342`, `crypto.go:113`, `cdp/ws.go:222`, kein Timeout in `Options`) | OOM / Endlosschleife durch fehlerhaftes oder feindliches Skript | mittel | Hoch in Multi-Tenant-/Agenten-Harness (DoS des Hosts) |
| 10 | K1-6 | 1 | `fs.realpathSync` verschluckt `ENOENT`; `unlink`/`rmdir` ohne Typprüfung; `stats.mtime` kein `Date` (`fs.go:108,120,434,454`) | Existenzprüfung und Dateityp-Semantik weichen von Node ab; `mtime.getTime()` crasht | klein-mittel | Mittel: subtile Abweichungen bei FS-Werkzeugen und Bundlern |
| 11 | K1-7 | 1 | `require`: `NODE_PATH` auf Windows (`:`), `exports`-Fallback, Shebang, Global-Scope für Hauptskript (`modules.go:53,239`, `exports.go:174`, `runtime.go:113`) | Windows-`NODE_PATH` kaputt; unexportierte Pfade werden geladen; `#!/usr/bin/env node` und Top-Level-`return` crashen | mittel | Mittel: echte CLI-Skripte und moderne Pakete scheitern |
| 12 | K2-4 | 2 | `tarball.go:89` Pfadprüfung (`\evil` auf Windows / `foo..bar.js` False-Positive) & `exports.go:176` Traversal | Pakete mit `..` im Dateinamen scheitern; Windows-Relativpfad-Lücke; `exports`-Traversal | klein | Mittel: Sicherheit + Kompatibilität |
| 13 | K1-8 | 1 | `createReadStream` wirft synchron bei fehlender Datei; `Transform` ignoriert `options.flush` (`stream.js:513,533,554`) | `.on('error', ...)` nach `createReadStream` greift nie; Flush-Daten fehlen | klein | Mittel: bricht Standard-Stream-Muster |
| 14 | K1-9 | 1 | `AssertionError` `instanceof` false; `assert.throws` ignoriert Matcher; `utf16le` kaputt (`assert.js:11,122`, `encoding.go:13`, `string_decoder.go:86`) | `assert.throws(fn, /re/)` grün bei falschem Fehler; `utf16le` liefert Müll | klein-mittel | Mittel: falsche grüne Tests in Nutzer-Skripten |
| 15 | K1-10 | 1 | `kuhl -p "<statements>"` bricht bei Statements (`kuhl.go:150`) | `kuhl -p "const x = 1; x + 2"` wirft SyntaxError | klein | Gering-Mittel: nervig für Agenten-Einzeiler |
| 16 | K3-2 | 3 | Stiller Skip von `http_error.js` ohne `node` (`node_test.go:504-527`) + fehlende `kpm`-Tests (`kpm_test.go`) | CI prüft `ECONNREFUSED` nicht ohne `node`; `kpm add/verify/list/build` ungetestet | mittel | Mittel: Regressionen bleiben unbemerkt |
| 17 | K3-3 | 3 | Ignorierter `WriteLock`-Fehler, falscher `cached`-Zähler, `kpm build --dir` kaputt (`kpm/install.go:40,106`, `kpm/flags.go:48,93`) | Stille Fehler und ignorierte Optionen in `kpm` | klein | Gering-Mittel: verwirrende CLI-Fehler |
| 18 | K4-2 | 4 | CI ohne `-race`, kein Cross-OS-`vet`/`staticcheck`, `TestStreamPackages` & Chromium skippen in CI (`ci.yml`) | Plattform-Dateien nicht gelintet; Races unentdeckt | klein | Mittel: Drift auf Windows/macOS |
| 19 | K3-1 | 3 | Doppelter Code (`hasRequireCondition`, `readPackageJSON`, `encodeString`/`bytesToString`, `isTTY`, `absPath`, `createHash`/`createHmac`) | Änderungen driften (wie `state.done` in `crypto.go`) | mittel | Gering: steigende Wartungskosten |

---

## 3. Klasse 1: Korrektheit gegen Node-Semantik

### K1-1: `process.exit()` und `process.exitCode` aus Timern, Callbacks und Promises funktionieren nicht

- **Beleg:** `internal/nodejs/runtime.go:67-80`, `internal/nodejs/runtime.go:119-145`, `internal/nodejs/process.go:73-79`
- **Was heute passiert:**
  1. `execute()` liest `process.exitCode` nur in Zeilen 140-144, direkt nach dem synchronen Top-Level-Lauf, noch bevor `loop.Run()` anstehende Timer und Callbacks ausführt. Ein `setTimeout(() => { process.exitCode = 5; }, 0)` endet mit Exit-Code `0`.
  2. Wenn ein Timer-Callback (`setTimeout`), ein `fs`-Callback oder ein `Promise.then`-Handler `process.exit(0)` oder `process.exit(42)` aufruft, wirft `process.go:78` `panic(exitSignal{code: code})`. Dieser Panic entkommt `loop.Run(...)` und landet im äußeren `defer recover()` in `runtime.go:67-72`, der `exitSignal` nicht erkennt, `report()` aufruft und hart `code = 1` setzt. Selbst `setTimeout(() => process.exit(0), 0)` beendet `kuhl` mit Exit-Code **1**.
  3. `process.exit()` ohne Argument setzt in `process.go:74` immer `code := 0` und ignoriert ein zuvor gesetztes `process.exitCode`.
- **Was passieren sollte:**
  - `exitSignal` muss auch im äußeren `recover()` von `Run()` abgefangen werden und `code = sig.code` setzen (ohne Fehlerausgabe).
  - Nach Rückkehr von `loop.Run(...)` (wenn alle Timer/Callbacks fertig sind und weder Panic noch `exitSignal` auftrat) muss `process.exitCode` ausgelesen werden.
  - `process.exit()` ohne Argument (oder `undefined`) muss `process.exitCode` als Standard verwenden.
- **Erwartete Wirkung:** Asynchrone Skripte, HTTP-Callbacks und API-Runner-Skripte mit `process.exit(...)` oder `process.exitCode` liefern denselben Exit-Code wie Node.
- **Aufwand:** klein
- **Konkreter Fix (Code-Skizze):**

In `internal/nodejs/runtime.go` (`Run` und `execute`):

```go
func Run(opts Options) (code int) {
	if opts.NodeVersion == "" {
		opts.NodeVersion = DefaultNodeVersion
	}
	if opts.ToolVersion == "" {
		opts.ToolVersion = ToolVersion
	}
	if opts.Filename == "" {
		opts.Filename = "[stdin]"
	}
	if opts.Stdin == nil {
		opts.Stdin = os.Stdin
	}
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}

	registry := require.NewRegistry()
	loop := eventloop.NewEventLoop(eventloop.WithRegistry(registry))

	var proc *processState
	exited := false

	defer func() {
		if r := recover(); r != nil {
			if sig, ok := r.(exitSignal); ok {
				code = sig.code
				exited = true
				loop.Terminate()
				return
			}
			report(opts.Stderr, nil, r)
			code = 1
			exited = true
			loop.Terminate()
		}
	}()

	loop.Run(func(vm *goja.Runtime) {
		var didExit bool
		proc, code, didExit = execute(vm, loop, opts)
		exited = didExit
	})
	// Read exitCode after the event loop drained, unless process.exit or an error ended the run.
	if !exited && code == 0 && proc != nil {
		if v := proc.obj.Get("exitCode"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			code = int(v.ToInteger())
		}
	}
	loop.Terminate()
	return code
}
```

In `internal/nodejs/process.go:73-79`:

```go
	_ = obj.Set("exit", func(call goja.FunctionCall) goja.Value {
		code := 0
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) {
			code = int(call.Arguments[0].ToInteger())
		} else if v := obj.Get("exitCode"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			code = int(v.ToInteger())
		}
		panic(exitSignal{code: code})
	})
```

- **Prüfung:** Neuer Test `TestAsyncExitAndExitCode` in `internal/nodejs/node_test.go` (mit 4 Fällen: `setTimeout(() => process.exit(0), 10)` -> Exit 0; `setTimeout(() => process.exit(7), 10)` -> Exit 7; `setTimeout(() => { process.exitCode = 5; }, 10)` -> Exit 5; `process.exitCode = 6; process.exit()` -> Exit 6) plus Vergleich gegen `node` in `TestSameAsRealNode`. Kommando: `go test -count=1 -run 'TestAsyncExitAndExitCode|TestSameAsRealNode' ./internal/nodejs`.

---

### K1-2: `process.platform` und `os.platform()` liefern auf Windows `"windows"` statt `"win32"`

- **Beleg:** `internal/nodejs/process.go:48`, `internal/nodejs/process.go:156`, `internal/nodejs/osmod.go:31-35`, `internal/nodejs/testdata/os_shape.js:3`
- **Was heute passiert:** `process.platform` und `os.platform()` geben `runtime.GOOS` unverändert zurück. Auf Windows ist das `"windows"`. Node.js liefert immer `"win32"` (auch auf 64-Bit-Windows). Sogar der Kommentar in `osmod.go:32` nennt `os.platform() === "win32"`, was aktuell auf Windows `false` ergibt. `os_shape.js:3` testet nur `os.platform().length > 0`, daher blieb der Bug in Windows-CI unbemerkt.
- **Was passieren sollte:** Eine Hilfsfunktion `nodePlatform()` mappt `"windows"` auf `"win32"` (analog zu `nodeArch()` in `osmod.go:139-151`) und wird in `process.go:48`, `process.go:156` und `osmod.go:34` verwendet.
- **Erwartete Wirkung:** Alle npm-Pakete und Skripte mit `process.platform === "win32"` oder `os.platform() === "win32"` wählen auf Windows den richtigen Codepfad.
- **Aufwand:** klein
- **Konkreter Fix (Code-Skizze):**

In `internal/nodejs/osmod.go`:

```go
// nodePlatform maps Go's GOOS to Node's process.platform / os.platform().
func nodePlatform() string {
	if runtime.GOOS == "windows" {
		return "win32"
	}
	return runtime.GOOS
}
```

In `internal/nodejs/osmod.go:33-35`:

```go
	exports.Set("platform", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(nodePlatform())
	})
```

In `internal/nodejs/process.go:48` und `process.go:156`:

```go
	_ = obj.Set("platform", nodePlatform())
```

Und in `internal/nodejs/testdata/os_shape.js:3` den echten Wert drucken (`console.log(typeof os.platform, os.platform(), process.platform === os.platform());`), damit `TestSameAsRealNode/os_shape.js` auf Windows gegen echtes `node` vergleicht.
- **Prüfung:** `go test -count=1 -run 'TestOSShape|TestSameAsRealNode/os_shape.js' ./internal/nodejs` (insbesondere in Windows-CI).

---

### K1-3: `crypto.createHash().digest()` und `createHmac().digest()` ohne Argument werfen TypeError; `createHmac().update()` prüft `state.done` nicht

- **Beleg:** `internal/nodejs/crypto.go:42-60`, `internal/nodejs/crypto.go:82-104`
- **Was heute passiert:**
  1. In `crypto.go:48` und `crypto.go:92` steht `enc := arg(call, 0).String()`. Wird `digest()` ohne Argument aufgerufen (in Node der Standard für `Buffer`-Rückgabe), liefert `arg(call, 0)` `goja.Undefined()`. Dessen `.String()` ist `"undefined"`, nicht `""`. `if enc == ""` ist `false`, `encodeString(sum, "undefined")` liefert `false`, und kuhl wirft `TypeError: Unknown encoding: undefined`.
  2. In `createHmac` (`crypto.go:82-85`) fehlt die Prüfung `if state.done { panic(...) }`, die `createHash` in Zeilen 36-38 hat.
- **Was passieren sollte:** `digest()` prüft `if v := arg(call, 0); v == nil || goja.IsUndefined(v) || goja.IsNull(v)` und gibt dann `buffer.WrapBytes(rt, sum)` zurück. `createHmac`'s `update` wirft `ERR_CRYPTO_HASH_FINALIZED` nach `digest()`. Beide teilen sich eine gemeinsame Helferfunktion `hashObject(rt, h)`.
- **Erwartete Wirkung:** Binäre Hash-/HMAC-Aufrufe wie `crypto.createHash('sha256').update(buf).digest()` liefern einen `Buffer` statt abzustürzen.
- **Aufwand:** klein
- **Konkreter Fix (Code-Skizze):**

In `internal/nodejs/crypto.go`:

```go
func hashObject(rt *goja.Runtime, h hash.Hash) *goja.Object {
	state := &hashState{}
	o := rt.NewObject()
	_ = o.Set("update", func(call goja.FunctionCall) goja.Value {
		if state.done {
			panic(newJSError(rt, "Digest already called", map[string]any{"code": "ERR_CRYPTO_HASH_FINALIZED"}))
		}
		h.Write(argBytes(rt, arg(call, 0)))
		return o
	})
	_ = o.Set("digest", func(call goja.FunctionCall) goja.Value {
		if state.done {
			panic(newJSError(rt, "Digest already called", map[string]any{"code": "ERR_CRYPTO_HASH_FINALIZED"}))
		}
		state.done = true
		sum := h.Sum(nil)
		v := arg(call, 0)
		if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
			return buffer.WrapBytes(rt, sum)
		}
		enc := v.String()
		if enc == "" || enc == "buffer" {
			return buffer.WrapBytes(rt, sum)
		}
		if enc == "hex" {
			return rt.ToValue(hex.EncodeToString(sum))
		}
		s, ok := encodeString(sum, enc)
		if !ok {
			panic(rt.NewTypeError("Unknown encoding: " + enc))
		}
		return rt.ToValue(s)
	})
	return o
}
```

Und in `createHash` sowie `createHmac` jeweils `return hashObject(rt, h)`.
- **Prüfung:** Neuer Test `TestCryptoDigestBuffer` (prüft `Buffer.isBuffer(crypto.createHash('sha256').update('a').digest())`, `digest().length === 32`, gleiches für `createHmac`, sowie `ERR_CRYPTO_HASH_FINALIZED` bei `hmac.update()` nach `hmac.digest()`), verglichen mit `node`. Kommando: `go test -count=1 -run TestCrypto ./internal/nodejs`.

---

### K1-4: `events.once(emitter, name)` wirft immer `ReferenceError` und `newListener` wirft `TypeError`

- **Beleg:** `internal/nodejs/jsmodules/events.js:35`, `internal/nodejs/jsmodules/events.js:129-144`
- **Was heute passiert:**
  1. In `events.js:132` ruft `done()` `emitter.removeListener(name, handler);` auf. Die Variable `handler` existiert nicht (die Funktion heißt `done`). Jeder Aufruf von `events.once(emitter, name)` wirft beim Auslösen des Events `ReferenceError: handler is not defined`.
  2. In `events.js:35` steht `ev.newListener && ev.newListener.call(self, name, fn);`. `ev.newListener` ist aber das Listener-Array `[{fn, once}, ...]`, keine Funktion. Sobald ein Listener für `'newListener'` registriert wird, wirft jedes weitere `.on()`/`once()` `TypeError: ev.newListener.call is not a function`.
- **Was passieren sollte:**
  1. In `once()` `done` entfernen (`emitter.removeListener(name, done)`).
  2. In `addListener()` `if (ev.newListener && name !== 'newListener') self.emit('newListener', name, fn);` aufrufen (vor dem Anhängen an `ev[name]`, wie in Node).
- **Erwartete Wirkung:** `events.once()` und `'newListener'`-Hooks funktionieren nach Node-Semantik.
- **Aufwand:** klein
- **Konkreter Fix (Code-Skizze):**

In `internal/nodejs/jsmodules/events.js:31-37`:

```js
  var ev = store(self);
  if (ev.newListener && name !== 'newListener') {
    self.emit('newListener', name, fn);
  }
  var list = ev[name] || (ev[name] = []);
  var entry = { fn: fn, once: !!once };
  if (prepend) list.unshift(entry); else list.push(entry);
  return self;
```

In `internal/nodejs/jsmodules/events.js:129-144`:

```js
function once(emitter, name) {
  return new Promise(function (resolve, reject) {
    function done() {
      emitter.removeListener(name, done);
      emitter.removeListener('error', onError);
      resolve(Array.prototype.slice.call(arguments));
    }
    function onError(err) {
      emitter.removeListener(name, done);
      emitter.removeListener('error', onError);
      reject(err);
    }
    emitter.once(name, done);
    if (name !== 'error') emitter.once('error', onError);
  });
}
```

- **Prüfung:** `internal/nodejs/testdata/events.js` um `events.once(e, 'ready')` und `e.on('newListener', ...)` erweitern und mit `go test -count=1 -run 'TestNewCoreModules|TestSameAsRealNode/events.js' ./internal/nodejs` gegen `node` prüfen.

---

### K1-5: `path.format` löst bei fehlenden Feldern Go-Nil-Pointer-Panic aus; `path.posix.relative` nutzt OS-`filepath.Abs`

- **Beleg:** `internal/nodejs/path.go:75-83`, `internal/nodejs/path.go:108-122`, `internal/nodejs/path_windows.go:127-141`
- **Was heute passiert:**
  1. `path.format({ name: 'a', ext: '.js' })`: `o.Get("dir")` gibt in goja `nil` zurück, wenn die Property nicht gesetzt ist. `o.Get("dir").String()` in `path.go:113` (und `path_windows.go:132`) dereferenziert `nil` und löst eine Go-Runtime-Panic aus (`runtime error: invalid memory address or nil pointer dereference`). Gleiches gilt für `base`, `name`, `ext` und `root`. Außerdem wird `o.Get("root")` komplett ignoriert (`path.format({ root: '/', base: 'a.txt' })` liefert `"a.txt"` statt `"/a.txt"`).
  2. `path.go:76-77`: `fillPosix` ruft in `relative` `absPath(...)` auf, das `filepath.Abs` nutzt. Auf Windows produziert das `C:\...`-Pfade mit Backslashes und übergibt sie an `relPath`, das auf `/` splittet.
- **Was passieren sollte:**
  1. Eine Hilfsfunktion `objString(o, key)` prüft `v == nil || goja.IsUndefined(v) || goja.IsNull(v)` und gibt `""` zurück; `dir` fällt auf `root` zurück wie in Node.
  2. `fillPosix`'s `relative` nutzt `resolvePath([]string{...})` statt `absPath(...)` (und wandelt `cwd()` mit `filepath.ToSlash` um, wenn nötig).
- **Erwartete Wirkung:** Keine Go-Panics in `path.format`; `path/posix` bleibt auf Windows rein POSIX.
- **Aufwand:** klein
- **Konkreter Fix (Code-Skizze):**

In `internal/nodejs/path.go`:

```go
func objString(o *goja.Object, key string) string {
	v := o.Get(key)
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return ""
	}
	return v.String()
}
```

In `internal/nodejs/path.go:75-83`:

```go
	exports.Set("relative", func(call goja.FunctionCall) goja.Value {
		from := resolvePath([]string{arg(call, 0).String()})
		to := resolvePath([]string{arg(call, 1).String()})
		rel, err := relPath(from, to)
		if err != nil {
			return rt.ToValue("")
		}
		return rt.ToValue(rel)
	})
```

In `internal/nodejs/path.go:108-122` (und analog mit `filepath.Join` in `path_windows.go:127-141`):

```go
	exports.Set("format", func(call goja.FunctionCall) goja.Value {
		o := argObject(rt, arg(call, 0))
		if o == nil {
			panic(rt.NewTypeError("Path must be an object"))
		}
		dir := objString(o, "dir")
		if dir == "" {
			dir = objString(o, "root")
		}
		base := objString(o, "base")
		if base == "" {
			base = objString(o, "name") + objString(o, "ext")
		}
		if dir != "" && base != "" {
			return rt.ToValue(path.Join(dir, base))
		}
		return rt.ToValue(dir + base)
	})
```

- **Prüfung:** Neuer Test `TestPathFormatAndPosixRelative` in `internal/nodejs/node_test.go` (`path.format({name:'a', ext:'.js'}) === 'a.js'`, `path.format({root:'/', base:'a'}) === '/a'`, `path.posix.relative('/a/b', '/a/c') === '../c'`), verglichen mit `node`. Kommando: `go test -count=1 -run TestPath ./internal/nodejs`.

---

### K1-6: `fs.realpathSync` verschluckt `ENOENT`; `unlinkSync`/`rmdirSync` prüfen Dateityp nicht; `stats.mtime` ist kein JS-`Date`

- **Beleg:** `internal/nodejs/fs.go:106-126`, `internal/nodejs/fs.go:430-444`, `internal/nodejs/fs.go:451-460`
- **Was heute passiert:**
  1. `realPath(p)` (`fs.go:454-460`) fängt jeden Fehler von `filepath.EvalSymlinks(abs)` ab und gibt `filepath.Clean(abs), nil` zurück. `fs.realpathSync('/does/not/exist')` wirft daher nie `ENOENT` (anders als Node).
  2. `unlinkSync` (`fs.go:108`) ruft `os.Remove(p)` auf, was auf Unix auch leere Verzeichnisse löscht (Node wirft `EISDIR`/`EPERM`). `rmdirSync` (`fs.go:120`) ruft ebenfalls `os.Remove(p)` auf, was auch reguläre Dateien löscht (Node wirft `ENOTDIR`).
  3. `stats()` (`fs.go:434, 436-438`) schreibt `rt.ToValue(fi.ModTime())`. In goja erzeugt das ein Go-Struct-Wrapper-Objekt, kein JS-`Date`: `st.mtime instanceof Date` ist `false` und `st.mtime.getTime()` wirft `TypeError`.
- **Was passieren sollte:**
  1. `realPath(p)` gibt den Fehler von `filepath.EvalSymlinks(abs)` zurück, sodass `realpathSync` `ENOENT` wirft.
  2. `unlinkSync` prüft per `os.Lstat`, ob `p` ein Verzeichnis ist und wirft `syscall.EISDIR` (`"unlink"`); `rmdirSync` prüft per `os.Lstat`, ob `p` kein Verzeichnis ist und wirft `syscall.ENOTDIR` (`"rmdir"`).
  3. `stats()` erzeugt echte JS-`Date`-Objekte per `rt.New(rt.Get("Date"), rt.ToValue(t.UnixMilli()))`.
- **Erwartete Wirkung:** Skripte, die `realpathSync` zur Pfadvalidierung, `stat.mtime.getTime()` zum Caching oder `unlink`/`rmdir`-Fehlercodes nutzen, verhalten sich wie unter Node.
- **Aufwand:** klein
- **Konkreter Fix (Code-Skizze):**

In `internal/nodejs/fs.go`:

```go
func jsDate(rt *goja.Runtime, t time.Time) goja.Value {
	ctor := rt.Get("Date")
	if obj, err := rt.New(ctor, rt.ToValue(t.UnixMilli())); err == nil {
		return obj
	}
	return rt.ToValue(t.UnixMilli())
}
```

In `stats(rt, fi)` (`fs.go:434-438`):

```go
	mod := fi.ModTime()
	_ = o.Set("mtime", jsDate(rt, mod))
	_ = o.Set("mtimeMs", float64(mod.UnixNano())/1e6)
	_ = o.Set("atime", jsDate(rt, time.Now()))
	_ = o.Set("ctime", jsDate(rt, mod))
	_ = o.Set("birthtime", jsDate(rt, mod))
```

In `realPath(p)` (`fs.go:454-460`):

```go
func realPath(p string) (string, error) {
	return filepath.EvalSymlinks(absPath(p))
}
```

In `unlinkSync` (`fs.go:106-112`):

```go
	exports.Set("unlinkSync", func(call goja.FunctionCall) goja.Value {
		p := arg(call, 0).String()
		if fi, err := os.Lstat(p); err == nil && fi.IsDir() {
			throw(rt, syscall.EISDIR, "unlink", p)
		}
		if err := os.Remove(p); err != nil {
			throw(rt, err, "unlink", p)
		}
		return goja.Undefined()
	})
```

In `rmdirSync` (`fs.go:114-126`):

```go
	exports.Set("rmdirSync", func(call goja.FunctionCall) goja.Value {
		p := arg(call, 0).String()
		if fi, err := os.Lstat(p); err == nil && !fi.IsDir() {
			throw(rt, syscall.ENOTDIR, "rmdir", p)
		}
		var err error
		if argOptionBool(rt, arg(call, 1), "recursive") {
			err = os.RemoveAll(p)
		} else {
			err = os.Remove(p)
		}
		if err != nil {
			throw(rt, err, "rmdir", p)
		}
		return goja.Undefined()
	})
```

- **Prüfung:** Neuer Test `TestFSRealpathUnlinkStatDate` in `internal/nodejs/node_test.go`, der `realpathSync` auf fehlenden Pfad (`ENOENT`), `unlinkSync` auf Verzeichnis (`EISDIR`), `rmdirSync` auf Datei (`ENOTDIR`) und `statSync(...).mtime instanceof Date && typeof statSync(...).mtime.getTime() === 'number'` prüft. Kommando: `go test -count=1 -run TestFS ./internal/nodejs`.

---

### K1-7: `require()` und Modulausführung: `NODE_PATH` auf Windows, `exports`-Fallback, Shebang, Hauptskript im Global-Scope

- **Beleg:** `internal/nodejs/modules.go:53`, `internal/nodejs/modules.go:239-240`, `internal/nodejs/exports.go:172-186`, `internal/nodejs/runtime.go:113-138`, `kuhl.go:122`
- **Was heute passiert:**
  1. `modules.go:53`: `strings.SplitSeq(os.Getenv("NODE_PATH"), ":")` nutzt fest `:` statt `filepath.SplitList`. Auf Windows zerreißt das `C:\foo;D:\bar` an den Laufwerks-Doppelpunkten.
  2. `exports.go:172-186`: Hat eine `package.json` ein `"exports"`-Feld, und `resolveExports(pkg.Exports, sub)` scheitert (z. B. weil `sub` nicht exportiert ist oder das Paket nur `"import"` anbietet), fallen Zeilen 182-185 trotzdem auf `resolveAsFileOrDirectory` zurück! Damit kann ein ESM-only-Paket mit `index.js` als CJS geladen werden (SyntaxError statt `ERR_PACKAGE_PATH_NOT_EXPORTED`), und interne unexportierte Subpfade sind entgegen der Node-Spec erreichbar.
  3. `modules.go:239` & `runtime.go:113`: Eine führende Shebang-Zeile (`#!/usr/bin/env node\n`) wird nicht entfernt; in `runModule` landet `#!` innerhalb `(function (...) {#!/usr/bin/env node...` und wirft `SyntaxError`.
  4. `runtime.go:113, 132`: Das Hauptskript wird direkt im globalen Scope ausgeführt statt in einem CommonJS-Wrapper. Top-Level-`return` ist daher ein `SyntaxError`, `var x = 1` landet auf `globalThis`, und `this` ist `globalThis` statt `module.exports`. (Außerdem fehlen `require.resolve`, `require.cache` und `require.main`.)
- **Was passieren sollte:**
  1. `filepath.SplitList(os.Getenv("NODE_PATH"))` in `modules.go:53` nutzen.
  2. In `resolvePackageDir` sofort `return "", false` zurückgeben, wenn `pkg.Exports != nil` und `resolveExports` nicht erfolgreich war (kein Fallback auf das Dateisystem).
  3. Führende `#!...`-Zeile durch `stripShebang(src)` entfernen (mit Erhalt des `\n`, damit Zeilennummern im Stacktrace stimmen!).
  4. Hauptskript in `execute()` ebenfalls mit `(function (exports, require, module, __filename, __dirname) { ... \n})` ausführen (außer bei `-p`, wo das Ergebnis von `vm.RunProgram` direkt ausgegeben wird).
- **Erwartete Wirkung:** Windows-`NODE_PATH`, strikte `exports`-Kapselung, CLI-Skripte mit Shebang und Top-Level-`return` verhalten sich wie unter Node.
- **Aufwand:** mittel
- **Konkreter Fix (Code-Skizze):**

In `internal/nodejs/modules.go:53`:

```go
	for _, p := range filepath.SplitList(os.Getenv("NODE_PATH")) {
		if p != "" {
			ms.global = append(ms.global, p)
		}
	}
```

In `internal/nodejs/exports.go:172-186`:

```go
func resolvePackageDir(root string, sub string) (string, bool) {
	pkg, ok := readPackageJSON(filepath.Join(root, "package.json"))
	if ok && pkg.Exports != nil {
		target, ok := resolveExports(pkg.Exports, sub)
		if !ok {
			return "", false
		}
		if !strings.HasPrefix(target, "./") {
			return "", false
		}
		p := filepath.Join(root, filepath.FromSlash(target))
		rel, err := filepath.Rel(root, p)
		if err != nil || strings.HasPrefix(rel, "..") {
			return "", false
		}
		return resolveAsFileOrDirectory(p)
	}
	if sub == "." {
		return resolveAsFileOrDirectory(root)
	}
	return resolveAsFileOrDirectory(filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(sub, "./"))))
}
```

Shebang-Hilfsfunktion in `internal/nodejs/modules.go`:

```go
func stripShebang(src string) string {
	if !strings.HasPrefix(src, "#!") {
		return src
	}
	if i := strings.IndexByte(src, '\n'); i >= 0 {
		return src[i:] // keep leading '\n' so line numbers stay unchanged
	}
	return ""
}
```

- **Prüfung:** Tests für (a) Shebang-Skript mit Zeilennummer-Prüfung, (b) unexportierter Subpfad in `exp` wirft `MODULE_NOT_FOUND`/`ERR_PACKAGE_PATH_NOT_EXPORTED`, (c) `NODE_PATH` mit `filepath.ListSeparator`, (d) Top-Level-`return` im Hauptskript. Kommando: `go test -count=1 -run 'TestRequire|TestESMOnly|TestNewCoreModules' ./internal/nodejs`.

---

### K1-8: `fs.createReadStream` wirft synchron bei fehlender Datei; `Transform` ignoriert `options.flush`

- **Beleg:** `internal/nodejs/jsmodules/stream.js:513`, `internal/nodejs/jsmodules/stream.js:533-538`, `internal/nodejs/jsmodules/stream.js:550-558`
- **Was heute passiert:**
  1. `createReadStream` ruft in Zeile 554 synchron `fs.readFileSync(path)` auf. Fehlt die Datei, wirft der Konstruktor sofort, sodass `fs.createReadStream('/nope').on('error', cb)` nie den `'error'`-Handler erreicht.
  2. `Transform` speichert `options.flush` in `this._flushFn` (Zeile 513), ruft `_flushFn` aber nirgends auf. `Transform.prototype.end` ruft nur `this.push(null)` auf.
- **Was passieren sollte:**
  1. `createReadStream` liest die Datei in `try/catch`; bei Fehler wird der Fehler auf `process.nextTick` als `'error'` (gefolgt von `'close'`) emittiert.
  2. `Transform.prototype.end` ruft `_flushFn` (falls gesetzt) auf, bevor `this.push(null)` gesendet wird.
- **Erwartete Wirkung:** Fehlerbehandlung auf `createReadStream` und `Transform`-Streams mit `flush` (z. B. Zeilen-Splitter, Kompression, Parser) verhalten sich wie in Node.
- **Aufwand:** klein
- **Konkreter Fix (Code-Skizze):**

In `internal/nodejs/jsmodules/stream.js:533-538`:

```js
Transform.prototype.end = function (chunk, encoding, cb) {
  var self = this;
  var result = Writable.prototype.end.call(this, chunk, encoding, cb);
  function finishReadable() {
    var state = self._readableState;
    if (state && !state.ended) self.push(null);
  }
  if (typeof this._flushFn === 'function') {
    this._flushFn(function (err, data) {
      if (err) {
        self.emit('error', err);
        return;
      }
      if (data !== null && data !== undefined) self.push(data);
      finishReadable();
    });
  } else {
    finishReadable();
  }
  return result;
};
```

In `internal/nodejs/jsmodules/stream.js:550-566`:

```js
function createReadStream(path, options) {
  options = options || {};
  var hwm = options.highWaterMark || 64 * 1024;
  var fs = require('fs');
  var data, readErr;
  try {
    data = fs.readFileSync(path);
    var start = options.start || 0;
    var end = options.end === undefined ? data.length : options.end + 1;
    data = data.subarray(start, end);
  } catch (e) {
    readErr = e;
  }

  var pos = 0;
  var stream = new Readable({
    highWaterMark: hwm,
    encoding: options.encoding || null,
    read: function () { if (!readErr) pump(); }
  });
  stream.path = path;
  if (readErr) {
    process.nextTick(function () {
      stream.emit('error', readErr);
      stream.emit('close');
    });
    return stream;
  }
```

- **Prüfung:** `internal/nodejs/testdata/stream.js` um `createReadStream('/nonexistent').on('error', ...)` und `new Transform({ transform, flush })` erweitern; `go test -count=1 -run 'TestStreams|TestSameAsRealNode/stream.js' ./internal/nodejs`.

---

### K1-9: `assert.AssertionError` bricht `instanceof`, `assert.throws` ignoriert Matcher; `utf16le` fehlerhaft

- **Beleg:** `internal/nodejs/jsmodules/assert.js:8-20, 122-129`, `internal/nodejs/encoding.go:13-20`, `internal/nodejs/string_decoder.go:86-92`
- **Was heute passiert:**
  1. `AssertionError` (`assert.js:11-17`) erstellt `new Error(message)` und gibt ihn direkt zurück, sodass `err instanceof assert.AssertionError` immer `false` ist.
  2. `assert.throws(fn, errorOrMsg)` (`assert.js:122-129`) wertet das 2. Argument nie als RegExp, Konstruktor oder Validator-Funktion aus. `assert.throws(() => { throw new Error('a'); }, /b/)` läuft grün durch!
  3. `utf16leEncode(b []byte)` (`encoding.go:13-20`) interpretiert `b` als UTF-8-String und kodiert ihn nach UTF-16LE-Bytes zurück in einen Go-String - genau die umgekehrte Richtung von `bytes -> UTF-8 string`. Und `string_decoder.go:86-92` schiebt ein ungerades Byte in `st.pending`, liest `st.pending` beim nächsten `write()` aber nie wieder aus.
- **Was passieren sollte:**
  1. `Object.setPrototypeOf(err, AssertionError.prototype)` in `AssertionError`.
  2. `assert.throws(fn, expected, message)` prüft `RegExp`, Konstruktor (`caught instanceof expected`), Objekt-Matcher (Properties) und Prädikat-Funktion (`expected(caught) === true`).
  3. `utf16leDecode(b []byte)` dekodiert Little-Endian-uint16-Codeunits via `utf16.Decode` nach UTF-8, und `string_decoder.go` fügt `st.pending` vor `b` an.
- **Erwartete Wirkung:** Tests mit `assert.throws(fn, /pattern/)` erkennen falsche Fehlermeldungen; UTF-16LE-Dekodierung liefert gültiges UTF-8.
- **Aufwand:** klein
- **Konkreter Fix (Code-Skizze):**

In `internal/nodejs/jsmodules/assert.js:11-18`:

```js
  var err = new Error(message);
  Object.setPrototypeOf(err, AssertionError.prototype);
  err.name = 'AssertionError';
  err.code = 'ERR_ASSERTION';
  err.actual = opts.actual;
  err.expected = opts.expected;
  err.operator = opts.operator;
  return err;
```

In `internal/nodejs/jsmodules/assert.js:122-129`:

```js
assert.throws = function (fn, expected, message) {
  var threw = false, caught;
  try { fn(); } catch (e) { threw = true; caught = e; }
  if (!threw) {
    throw AssertionError({ message: message || (typeof expected === 'string' ? expected : 'Missing expected exception'), operator: 'throws' });
  }
  if (expected instanceof RegExp) {
    if (!expected.test(String(caught && caught.message !== undefined ? caught.message : caught))) {
      throw AssertionError({ message: message || 'Error did not match ' + expected, actual: caught, expected: expected, operator: 'throws' });
    }
  } else if (typeof expected === 'function') {
    if (!(caught instanceof expected) && expected(caught) !== true) {
      throw AssertionError({ message: message || 'Error failed validation', actual: caught, expected: expected, operator: 'throws' });
    }
  } else if (expected && typeof expected === 'object') {
    var keys = Object.keys(expected);
    for (var i = 0; i < keys.length; i++) {
      if (caught[keys[i]] !== expected[keys[i]]) {
        throw AssertionError({ message: message || 'Error property ' + keys[i] + ' mismatch', actual: caught[keys[i]], expected: expected[keys[i]], operator: 'throws' });
      }
    }
  }
  return caught;
};
```

In `internal/nodejs/encoding.go:13-20`:

```go
func utf16leDecode(b []byte) string {
	n := len(b) / 2
	u := make([]uint16, n)
	for i := range n {
		u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	return string(utf16.Decode(u))
}
```

In `internal/nodejs/string_decoder.go:86-92`:

```go
	case "utf16le":
		buf := append(st.pending, b...)
		st.pending = nil
		if len(buf)%2 == 1 {
			st.pending = append(st.pending, buf[len(buf)-1])
			buf = buf[:len(buf)-1]
		}
		return utf16leDecode(buf)
```

- **Prüfung:** Erweiterung von `testdata/asserts.js` und `testdata/decoder.js` (UTF-16LE über zwei Chunks aufgeteilt), geprüft gegen `node`: `go test -count=1 -run 'TestNewCoreModules|TestSameAsRealNode/(asserts|decoder).js' ./internal/nodejs`.

---

### K1-10: `kuhl -p "<statements>"` scheitert bei Statements

- **Beleg:** `kuhl.go:150-159`
- **Was heute passiert:** `printWrapper` klammert den Code in `var v = (<expr>\n);`. Ausdrücke wie `1+2` funktionieren, aber gültige Node-`-p`-Aufrufe wie `kuhl -p "const a = 1; a + 2"` werfen `SyntaxError`.
- **Was passieren sollte:** `-p` übergibt ein Flag `PrintResult: true` in `nodejs.Options`; `execute()` gibt den Rückgabewert von `vm.RunProgram(prog)` direkt aus (wie Node's `-p` den Completion-Value des Skripts ausgibt).
- **Erwartete Wirkung:** `kuhl -p "const a = 1; a + 2"` druckt `3`, identisch zu `node -p`.
- **Aufwand:** klein
- **Konkreter Fix (Code-Skizze):**
  In `nodejs.Options` Feld `PrintResult bool` ergänzen; in `runtime.go:132` bei `opts.PrintResult && runErr == nil` den Rückgabewert `val` formatieren (String nackt, `undefined` als `"undefined"`, sonst `JSON.stringify` mit Fallback `val.String()`) und nach `opts.Stdout` schreiben. `printWrapper` in `kuhl.go:150-159` entfällt.
- **Prüfung:** `TestPrint` in `internal/nodejs/node_test.go` um `run(t, testdata, "-p", "const a = 1; a + 2")` -> `"3\n"` ergänzen; `go test -count=1 -run TestPrint ./internal/nodejs`.

---

## 4. Klasse 2: Grenzen der Sandbox

### K2-1: Pfadausbruch (Directory Traversal + `os.RemoveAll`) in `kpm install` über Paketnamen in `kuhl.lock`

- **Beleg:** `kpm/install.go:71-74`, `kpm/install.go:134`, `kpm/store.go:88-95`
- **Was heute passiert:** `installLock` bildet den Zielpfad mit `dest := filepath.Join(o.Dir, "node_modules", filepath.FromSlash(name))` (`kpm/install.go:71`), wobei `name` ungeprüft aus den Map-Schlüsseln von `kuhl.lock` kommt. Danach ruft `store.Materialize(hexSum, dest)` sofort `os.RemoveAll(dest)` (`kpm/store.go:90`) auf und verlinkt Dateien dorthin. Ein manipuliertes `kuhl.lock` mit Paketname `"../../wichtig"` löscht das Verzeichnis `<o.Dir>/../wichtig` und schreibt Dateien außerhalb des Projekts.
- **Was passieren sollte:** Paketnamen beim Lesen des Locks (`ReadLock`) und vor `Materialize` gegen strenge npm-Regeln validieren (kein `..`, kein führender/abschließender Slash, kein Backslash, maximal ein `/` bei `@scope/pkg`, und zusätzlich prüfen, dass `dest` strikt unterhalb `<o.Dir>/node_modules` liegt).
- **Erwartete Wirkung:** Ein feindliches `kuhl.lock` kann `node_modules` nicht verlassen.
- **Aufwand:** klein
- **Konkreter Fix (Code-Skizze):**

Neue Funktion in `kpm/lock.go`:

```go
// ValidPackageName checks that name is a safe npm package name ("foo" or
// "@scope/foo") and cannot escape node_modules.
func ValidPackageName(name string) bool {
	if name == "" || strings.Contains(name, "\\") || strings.Contains(name, "\x00") {
		return false
	}
	parts := strings.Split(name, "/")
	if strings.HasPrefix(name, "@") {
		if len(parts) != 2 || len(parts[0]) < 2 || parts[1] == "" {
			return false
		}
	} else if len(parts) != 1 {
		return false
	}
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") {
			return false
		}
	}
	return true
}
```

In `kpm/lock.go` (`ReadLock`, vor `return &l, nil`):

```go
	for name := range l.Packages {
		if !ValidPackageName(name) {
			return nil, fmt.Errorf("kuhl.lock contains invalid package name %q", name)
		}
	}
```

Zusätzlich Defense-in-Depth in `kpm/install.go:71`:

```go
		nmRoot := filepath.Join(o.Dir, "node_modules")
		dest := filepath.Join(nmRoot, filepath.FromSlash(name))
		rel, err := filepath.Rel(nmRoot, dest)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			return fail(stderr, fmt.Errorf("%s: invalid package path", name))
		}
```

- **Prüfung:** Neuer Test `TestLockRefusesTraversalName` in `kpm/kpm_test.go` (schreibt `kuhl.lock` mit `"../../escape"`, prüft dass `kpm ci` mit Exit != 0 abbricht und außerhalb `node_modules` nichts gelöscht oder angelegt wird). Kommando: `go test -count=1 -run TestLockRefusesTraversalName ./kpm`.

---

### K2-2: SSRF / Host-Bypass in `kpm.Client.FetchTarball` über HTTP-Redirects

- **Beleg:** `kpm/registry.go:24-26`, `kpm/registry.go:127-152`
- **Was heute passiert:** `FetchTarball` prüft `if allowHost != "" && u.Host != allowHost` (Zeile 132), sendet den Request aber über `c.HTTP` (`&http.Client{Timeout: 60 * time.Second}`, Zeile 25). Go's `http.Client` folgt Redirects (301/302/307/308) automatisch auf **beliebige** Ziel-Hosts und Schemes (z. B. `http://169.254.169.254/...` oder einen fremden Server). Außerdem wird `u.Scheme` nicht auf `http`/`https` eingeschränkt.
- **Was passieren sollte:** `FetchTarball` nutzt einen `CheckRedirect`-Hook, der bei jedem Redirect erneut `req.URL.Host == allowHost` (und `http`/`https`) erzwingt - oder Redirects auf fremde Hosts ablehnt.
- **Erwartete Wirkung:** Die dokumentierte Host-Pinning-Garantie (`README.md:250`) gilt auch über HTTP-Redirects hinweg.
- **Aufwand:** klein
- **Konkreter Fix (Code-Skizze):**

In `kpm/registry.go:127-152`:

```go
func (c *Client) FetchTarball(rawURL, allowHost string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("refusing unsupported scheme %q", u.Scheme)
	}
	if allowHost != "" && u.Host != allowHost {
		return nil, fmt.Errorf("refusing to download from %q: only %q is allowed", u.Host, allowHost)
	}
	client := *c.HTTP
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("too many redirects")
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return fmt.Errorf("refusing redirect to unsupported scheme %q", req.URL.Scheme)
		}
		if allowHost != "" && req.URL.Host != allowHost {
			return fmt.Errorf("refusing redirect to %q: only %q is allowed", req.URL.Host, allowHost)
		}
		return nil
	}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	// ... rest unchanged
```

- **Prüfung:** Neuer Test `TestFetchTarballRefusesCrossHostRedirect` in `kpm/kpm_test.go` mit zwei `httptest.NewServer` (Server A leitet per 302 auf Server B um; `FetchTarball` muss mit `"refusing redirect"` abbrechen und Server B darf 0 Requests erhalten). Kommando: `go test -count=1 -run TestFetchTarballRefusesCrossHostRedirect ./kpm`.

---

### K2-3: Fehlende Ressourcen- und Laufzeitgrenzen (CPU, RAM, HTTP-Body, WS-Frame) sowie ungefilterter Host-Zugriff außerhalb von Landlock

- **Beleg:**
  - Keine Ausführungszeitgrenze: `internal/nodejs/runtime.go:30-81`
  - Unbegrenzter HTTP-Response-Body & fehlender Default-Timeout: `internal/nodejs/http.go:309-314`, `internal/nodejs/http.go:341-344`
  - Unbegrenzte Allokation in `crypto.randomBytes(n)`: `internal/nodejs/crypto.go:108-118`
  - Unbegrenzte Frame-Allokation in `cdp/ws.go`: `internal/browser/cdp/ws.go:201-225`
  - Kein Pfad-/Netz-/Env-Filter in `fs.go`, `http.go`, `browser.go`, `process.go:66,162` (bewusst auf Landlock in `akmesh` gestützt laut `README.md:474`, aber auf macOS/Windows und im Standalone-Betrieb völlig offen)
- **Was heute passiert:**
  1. Ein fehlerhaftes oder feindliches Skript mit `while (true) {}` läuft endlos und blockiert den Host-Thread/Prozess; `nodejs.Options` hat kein `Timeout` oder `Context` für `vm.Interrupt(...)`.
  2. `http.go:342` liest mit `io.Copy(&buf, resp.Body)` beliebig viele Gigabyte in den RAM; ohne `opts.timeout` gibt es keinen Standard-Timeout.
  3. `crypto.randomBytes(1e10)` ruft `make([]byte, 10000000000)` auf und bringt den gesamten Go-Prozess per OOM zum Absturz.
  4. `cdp/ws.go:222` allokiert `make([]byte, n)` direkt mit dem 64-Bit-Wert aus dem WebSocket-Frame-Header (kein Max-Limit, kein Check auf `n < 0`). Hinweis: `ws.go` ist eine geteilte Kopie mit `suntoad` (`COPIES.txt`), Änderungen müssen über `scripts/cdp-sync.sh push` synchronisiert werden.
  5. Außerhalb von Linux/Landlock: jedes Skript kann beliebige Dateien lesen/schreiben/löschen (inkl. `page.screenshot`), über `process.chdir()` das CWD des Host-Prozesses mutieren, alle Host-`process.env`-Geheimnisse lesen, beliebige interne/externe HTTP-Endpunkte abfragen und sich per `browser.attach` an fremde Hosts hängen (obwohl `ws.go:64` "loopback only" kommentiert).
- **Was passieren sollte:**
  - Sofort (hart und günstig, schützt auch mit Landlock):
    1. `Timeout time.Duration` (und optional `Ctx context.Context`) in `nodejs.Options`, verdrahtet mit `time.AfterFunc` -> `vm.Interrupt("execution timed out")` und `loop.Terminate()`.
    2. Default-Timeout (z. B. 30s) und Max-Response-Limit (z. B. 64 MiB via `io.LimitReader`) in `http.go:309-344`.
    3. Obergrenze in `crypto.randomBytes` (z. B. 64 MiB, sonst `ERR_OUT_OF_RANGE` - Node selbst begrenzt auf 2^31-1, für einen Agenten-Shim ist 64 MiB sicherer).
    4. Max-Frame-Size (z. B. 64 MiB) und `n < 0`-Prüfung in `cdp/ws.go:222` (plus Sync nach `suntoad`).
  - Optional als Host-Policy (Architekturentscheidung für `Options`): `RootDir string` (für `fs` + `browser.screenshot`), `AllowNet bool` / `AllowEnv []string`, falls `kuhl` auch ohne Landlock als Sandbox dienen soll.
- **Erwartete Wirkung:** Fehlerhafte/feindliche Skripte können den Host-Prozess nicht mehr per Endlosschleife oder OOM lahmlegen.
- **Aufwand:** mittel
- **Konkreter Fix (Code-Skizze):**

In `internal/nodejs/runtime.go` (`Options` und `execute`):

```go
type Options struct {
	// ... existing fields ...
	Timeout time.Duration // 0 = no limit
}
```

In `execute()` (vor `vm.RunProgram(prog)`):

```go
	var timer *time.Timer
	if opts.Timeout > 0 {
		timer = time.AfterFunc(opts.Timeout, func() {
			vm.Interrupt("execution timed out")
			loop.StopNoWait()
		})
		defer timer.Stop()
	}
```

In `internal/nodejs/http.go:309-344`:

```go
	const defaultHTTPTimeout = 30 * time.Second
	const maxHTTPBodyBytes = 64 << 20
	timeout := cr.opts.timeout
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	// ...
	var buf bytes.Buffer
	n, err := io.Copy(&buf, io.LimitReader(resp.Body, maxHTTPBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if n > maxHTTPBodyBytes {
		return nil, fmt.Errorf("response body exceeds %d bytes", maxHTTPBodyBytes)
	}
```

In `internal/nodejs/crypto.go:108-118`:

```go
	const maxRandomBytes = 64 << 20
	exports.Set("randomBytes", func(call goja.FunctionCall) goja.Value {
		n := int(arg(call, 0).ToInteger())
		if n < 0 || n > maxRandomBytes {
			panic(newJSError(rt, "The value of \"size\" is out of range.", map[string]any{"code": "ERR_OUT_OF_RANGE"}))
		}
		b := make([]byte, n)
		// ...
```

In `internal/browser/cdp/ws.go:215-225` (danach `scripts/cdp-sync.sh push`):

```go
	const maxWSFrameBytes = 64 << 20
	if n < 0 || n > maxWSFrameBytes {
		return false, 0, nil, fmt.Errorf("websocket frame too large: %d bytes", n)
	}
	payload := make([]byte, n)
```

- **Prüfung:** Tests `TestRunTimeoutStopsInfiniteLoop`, `TestCryptoRandomBytesRejectsHugeSize`, `TestHTTPBodyLimit` in `internal/nodejs/embed_test.go` / `node_test.go` + `go test -count=1 ./...`.

---

### K2-4: `kpm/tarball.go` Pfadprüfung (`strings.Contains(name, "..")`) hat Windows-Lücke und False-Positives

- **Beleg:** `kpm/tarball.go:78-105`
- **Was heute passiert:**
  1. `strings.Contains(name, "..")` lehnt legale Dateinamen wie `foo..bar.js` fälschlich ab.
  2. Auf Windows wird `hdr.Name` mit Backslashes (z. B. `package\..\..\evil.js` oder `\evil.js`) nicht sauber über `TrimPrefix("package/")` behandelt, und `filepath.IsAbs(`\evil.js`)` ist unter Windows in Go `false` (root-relativer Pfad auf dem aktuellen Laufwerk!).
  3. Es gibt keine abschließende Containment-Prüfung (`filepath.Rel(dir, dest)`).
- **Was passieren sollte:** Slashes vereinheitlichen (`strings.ReplaceAll(hdr.Name, "\\", "/")`), `path.Clean` anwenden, führendes `/`, Laufwerksbuchstaben (`filepath.VolumeName`) und `..`-Segmente ablehnen, und zusätzlich `filepath.Rel(dir, dest)` prüfen.
- **Erwartete Wirkung:** Sichere Tarball-Entpackung auf allen drei OS ohne False-Positives bei `foo..bar.js`.
- **Aufwand:** klein
- **Konkreter Fix (Code-Skizze):**

In `kpm/tarball.go:78-106`:

```go
		rawName := strings.ReplaceAll(hdr.Name, "\\", "/")
		name := strings.TrimPrefix(rawName, "./")
		name = strings.TrimPrefix(name, "package/")
		if name == "" || name == "package" {
			continue
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		if hdr.Typeflag != tar.TypeReg {
			return fmt.Errorf("tarball entry %q is not a regular file: links are refused", hdr.Name)
		}
		if strings.HasPrefix(rawName, "/") || strings.HasPrefix(name, "/") || filepath.VolumeName(name) != "" {
			return fmt.Errorf("tarball entry %q escapes the package directory", hdr.Name)
		}
		clean := path.Clean(name)
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
			return fmt.Errorf("tarball entry %q escapes the package directory", hdr.Name)
		}
		dest := filepath.Join(dir, filepath.FromSlash(clean))
		rel, err := filepath.Rel(dir, dest)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			return fmt.Errorf("tarball entry %q escapes the package directory", hdr.Name)
		}
```

- **Prüfung:** `TestExtractRefusesEscapes` in `kpm/kpm_test.go` erweitern um `\evil.js`, `C:\evil.js`, `package/foo..bar.js` (muss erlaubt sein!). Kommando: `go test -count=1 -run TestExtractRefusesEscapes ./kpm`.

---

### K2-5: Data Race auf globalem `activeProcess` und `os.Exit(0)` in `kpm/flags.go`

- **Beleg:** `internal/nodejs/process.go:33, 142, 150`, `internal/nodejs/tty.go:52`, `kpm/flags.go:39-41`
- **Was heute passiert:**
  1. `var activeProcess *processState` (`process.go:33`) ist paketglobal und ungeschützt. Laufen zwei `kuhl.Run(...)`-Aufrufe parallel in einem einbettenden Go-Prozess, entsteht ein Data Race; zudem sieht Lauf A plötzlich nicht mehr sein eigenes `activeProcess` in `require("process")` (`process.go:150`) und `require("tty")` (`tty.go:52`) und fällt auf `os.Stdout`/`os.Stdin` des Hosts zurück.
  2. `kpm/flags.go:40-41` ruft bei `kpm install --help` `usage(os.Stdout); os.Exit(0)` auf. Das ignoriert den `stdout`-Parameter von `kpm.Main` und beendet einen einbettenden Multicall-Prozess hart.
- **Was passieren sollte:**
  1. `processState` in einer `sync.Map` keyed by `*goja.Runtime` speichern (beim Start von `execute` eintragen, per `defer` am Ende von `Run` löschen) statt in einer einzelnen globalen Variable.
  2. `flags.parse` gibt ein `([]string, error)` zurück (mit `errHelpRequested`); `kpm.Main` schreibt `usage(stdout)` und liefert `0` zurück, ohne `os.Exit`.
- **Erwartete Wirkung:** `kuhl.Run` ist nebenläufigkeitsfest (clean unter `go test -race`), und `kpm.Main` beendet den Host-Prozess nie.
- **Aufwand:** klein
- **Konkreter Fix (Code-Skizze):**

In `internal/nodejs/process.go`:

```go
var activeProcesses sync.Map // map[*goja.Runtime]*processState

func lookupProcess(rt *goja.Runtime) *processState {
	if v, ok := activeProcesses.Load(rt); ok {
		return v.(*processState)
	}
	return nil
}

func unregisterProcess(rt *goja.Runtime) {
	activeProcesses.Delete(rt)
}
```

In `installProcess(...)`: `activeProcesses.Store(rt, p)` (statt `activeProcess = p`), und in `Run()` nach `loop.Terminate()` `unregisterProcess(vm)`. In `requireProcess` (`process.go:150`) und `stdFile` (`tty.go:52`) `lookupProcess(rt)` verwenden.

In `kpm/flags.go:20-55`:

```go
var errHelpRequested = errors.New("help")

func (f *flags) parse(o *Options, args []string) ([]string, error) {
	var rest []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		// ... --dir, --registry, --store with check i+1 >= len(args) -> error ...
		case a == "--help" || a == "-h":
			return nil, errHelpRequested
		case strings.HasPrefix(a, "-"):
			return nil, fmt.Errorf("unknown option %q for %s", a, f.cmd)
		default:
			rest = append(rest, a)
		}
	}
	return rest, nil
}
```

- **Prüfung:** Neuer Test `TestRunConcurrentInOneProcess` in `internal/nodejs/embed_test.go` (2 parallele Goroutinen mit getrennten Streams) unter `go test -race -count=1 ./internal/nodejs`, sowie `TestMainHelpDoesNotExit` in `kpm/kpm_test.go`.

---

## 5. Klasse 3: Wartbarkeit

### K3-1: Doppelter Code zwischen `kuhl` und `kpm` sowie innerhalb `internal/nodejs`

- **Beleg:**
  - `hasRequireCondition`: identisch in `internal/nodejs/modules.go:146-163` und `kpm/resolve.go:58-72` (Hinweis: `kpm` ist bewusst vom `nodejs`-Paket entkoppelt, um esbuild/goja getrennt zu halten; ein kleines gemeinsames `internal/pkgmeta`-Paket ohne externe Abhängigkeiten löst das ohne Kopplung).
  - `readPackageJSON`: doppelt in `internal/nodejs/exports.go:19-29` und `kpm/resolve.go:26-36`.
  - `encodeString` (`internal/nodejs/helpers.go:96-108`) und `bytesToString` (`internal/nodejs/string_decoder.go:68-82`): 100 Prozent doppelte Encoding-Weiche.
  - `isTerminal` / `isTTY`: dreifach in `kuhl.go:161-167`, `internal/nodejs/process.go:187-193` und `internal/nodejs/tty.go:73-83`.
  - `absPath`: doppelt in `kuhl.go:169-174` und `internal/nodejs/helpers.go:212-217`.
  - `createHash` / `createHmac` in `internal/nodejs/crypto.go:27-106` (bereits gedriftet bei `state.done`).
- **Was heute passiert:** Identische Hilfsfunktionen werden an mehreren Stellen gepflegt und driften bei Bugfixes (wie bei `crypto.go` und `utf16le` bereits passiert).
- **Was passieren sollte:** Innerhalb `internal/nodejs` `bytesToString` durch `encodeString` ersetzen, `isTTY` zentralisieren, `hashObject` für `createHash`/`createHmac` nutzen. Zwischen `internal/nodejs` und `kpm` optional ein winziges stdlib-only Paket `internal/pkgmeta` für `readPackageJSON` + `hasRequireCondition` einführen (zieht weder goja noch esbuild).
- **Erwartete Wirkung:** Weniger Drift, kleinere Angriffsfläche bei Fixes.
- **Aufwand:** mittel
- **Prüfung:** `go test -count=1 ./...` und `go list -deps ./cmd/kpm | grep goja` (muss leer bleiben) sowie `go list -deps ./cmd/kuhl | grep esbuild` (muss leer bleiben).

---

### K3-2: Hohle Tests und große Testlücken

- **Beleg:**
  - `internal/nodejs/node_test.go:504-527`: In `TestHTTPClient` steht `if err != nil { return }` wenn `node` fehlt - und **erst danach** (Zeilen 525-527) läuft `http_error.js` (der einzige `ECONNREFUSED`-Test für `kuhl`!). Fehlt `node`, wird `http_error.js` still übersprungen, nicht einmal per `t.Skip` gemeldet.
  - `internal/nodejs/testdata/os_shape.js:3-5`: Prüft nur `.length > 0` statt Wertgleichheit - maskierte den Windows-`"windows"` vs `"win32"`-Bug.
  - `internal/nodejs/testdata/async.js:6-7`: Ruft `process.nextTick` vor `Promise.resolve().then` auf; da `nextTick` intern `Promise.resolve().then` nutzt (`process.go:107`), beweist der Test nicht, dass `nextTick` vor Promises läuft.
  - `kpm/kpm_test.go`: Nur 7 Tests. Komplett ungetestet: `kpm add`, `kpm verify`, `kpm list`, `kpm build`, `kpm build --esm-compat`, `unshare()`, `resolveGraph()` inkl. Versionskonflikten, `AllowHost`-Ablehnung, `Extract`-Größen-/Dateizahl-Limits, Flag-Parser (`kpm/flags.go`).
- **Was heute passiert:** Große Teile von `kpm` und wichtige Fehlerpfade von `kuhl` laufen nur manuell, nicht in `go test ./...`.
- **Was passieren sollte:** `http_error.js` in `TestHTTPClient` vor den `LookPath("node")`-Check ziehen; `os_shape.js` echte Werte prüfen lassen; `kpm_test.go` um Offline-Tests (mit `httptest.Server`) für `add`, `verify`, `list`, `build`, `--esm-compat` + `unshare`-Schutz und `AllowHost`-Ablehnung erweitern.
- **Erwartete Wirkung:** Regressionen in `kpm` und im HTTP-Fehlerpfad schlagen sofort in CI an.
- **Aufwand:** mittel
- **Prüfung:** `go test -count=1 -v ./kpm ./internal/nodejs` zeigt neue Tests für alle genannten Kommandos; `http_error.js` läuft auch ohne `node` im `PATH`.

---

### K3-3: Ignorierte Fehler, fehlerhafter Flag-Parser in `kpm` und toter Code

- **Beleg:**
  - `kpm/install.go:106`: `resolved.WriteLock(o.Dir)` - Rückgabefehler wird ignoriert.
  - `kpm/install.go:40, 47-70`: `cached` wird nur erhöht, wenn `!store.Has(hexSum)` und `LoadTarball` klappt. Ist das Paket schon entpackt im Store (`store.Has(hexSum) == true`), bleibt `cached == 0`, und die Ausgabe meldet `kpm: 2 packages (0 downloaded, 0 from the store)`.
  - `kpm/flags.go:48-49`: Unbekannte Optionen drucken eine Warnung und führen den Befehl trotzdem aus (statt Exit 2).
  - `kpm/flags.go:93`: `parseBuild` ruft `f.parse(o, []string{a})` mit nur einem Element auf - damit verliert `kpm build --dir foo` das Argument `foo` (weil `i+1 < len(args)` immer `false` ist!).
  - `internal/nodejs/http.go:327-331`: Pro Request wird ein neuer `http.Transport` erzeugt und nie geschlossen (`defer transport.CloseIdleConnections()` fehlt -> Socket-/Goroutine-Leak bei vielen Requests).
  - `internal/nodejs/http.go:444`: `serveLate` für `"data"` verschluckt Fehler aus dem JS-Callback (`_, _ = fn(...)`), anders als `"end"` und `"close"`.
  - `internal/nodejs/http.go:151-192`: `o.Get(...)` prüft nur `!goja.IsUndefined(v)`, nicht `!goja.IsNull(v)` (z. B. `{ port: null }` wird zu Port `"null"`).
  - `internal/nodejs/jsmodules/util.js:82, 149`: Unerreichbarer Zweig `Array.isArray(v) ? '[Array]'` (nach `!Array.isArray(v)`) und totes `if (fn[promisify.custom])` nach frühem `return` in Zeile 138.
  - `internal/nodejs/node_test.go:136-137, 578-579`: Unbenutzte Variable `want` (`_ = want`) und leerer `if err != nil {}`-Block.
  - `kpm/build.go:231-235`: `raw, err := os.ReadFile(src); _ = raw` liest unnötig die ganze Datei ein, obwohl `os.Stat(src)` reicht.
- **Was passieren sollte:** Alle genannten Stellen bereinigen; in `kpm/flags.go` `parseBuild` und `parse` sauber zusammenführen, sodass `--dir foo` bei `kpm build` funktioniert und unbekannte Optionen mit Exit 2 abbrechen.
- **Erwartete Wirkung:** Keine stillen Schreibfehler, korrekte CLI-Rückmeldungen, keine geleakten HTTP-Transports.
- **Aufwand:** klein
- **Prüfung:** Unit-Tests in `kpm/kpm_test.go` für `kpm build --dir <tmp> --src <src>`, unbekannte Option -> Exit 2, zweiter `kpm install` meldet `from the store`. Kommando: `go test -count=1 ./kpm ./internal/nodejs`.

---

## 6. Klasse 4: Plattformen und CI

### K4-1: Plattform-Abweichungen auf Windows und macOS

- **Beleg:**
  - `internal/nodejs/process.go:48, 156` & `internal/nodejs/osmod.go:34`: `"windows"` statt `"win32"` (siehe K1-2).
  - `internal/nodejs/modules.go:53`: `NODE_PATH`-Trennzeichen `:` statt `filepath.SplitList` (siehe K1-7).
  - `internal/nodejs/path.go:76-77`: `path/posix.relative` nutzt `filepath.Abs` (siehe K1-5).
  - `kpm/tarball.go:89`: `\evil` auf Windows nicht abgefangen (siehe K2-4).
  - `internal/nodejs/osmod.go:60-70, 92-106, 153-169` & `internal/nodejs/process.go:195-206`: `os.release()`, `os.uptime()`, `os.cpus()[i].model` und `process.memoryUsage().rss` lesen `/proc/...` und liefern auf macOS und Windows `""` bzw. `0`. Das ist für `release`/`uptime` in `osmod.go:62` kommentiert, für `cpus().model` und `memoryUsage().rss` aber nirgends dokumentiert.
  - `internal/nodejs/osmem_*.go`: Build-Tags nur für `linux`, `darwin`, `windows` (kein Fallback-File für andere Unix-Systeme wie FreeBSD; bei Bedarf einfach nachrüstbar, aktuell kein CI-Ziel).
- **Was passieren sollte:** K1-2, K1-5, K1-7, K2-4 beheben; die `/proc`-Einschränkungen für `cpus().model` und `memoryUsage().rss` auf macOS/Windows entweder dokumentieren (`README.md`) oder über Plattform-Dateien nachziehen.
- **Aufwand:** klein
- **Prüfung:** Matrix-Lauf in GitHub Actions (`ubuntu-latest`, `macos-latest`, `windows-latest`) nach Fix der Tests.

---

### K4-2: CI-Lücken und stille Test-Skips

- **Beleg:** `.github/workflows/ci.yml:17-78`, `internal/nodejs/node_test.go:160, 394, 418, 504, 600-666, 738-756`
- **Was heute passiert:**
  1. `TestStreamPackages` (`node_test.go:749-756`) ruft `npm install --offline` auf. Auf einem frischen GitHub-Runner ist der npm-Cache leer, der Test springt in CI immer per `t.Skip` aus.
  2. `TestBrowserAgainstRealChromium` (`node_test.go:600-666`) springt auf Ubuntu (Snap-Chromium), macOS und Windows (kein `chromium` im PATH) per `t.Skip` aus - in CI läuft der Browser-Test faktisch auf **keiner** Plattform.
  3. `TestHTTPClient` (`node_test.go:504-527`) überspringt `http_error.js` still ohne `t.Skip`, falls `node` fehlt.
  4. `TestFSErrorShape` und `TestSameAsRealNode/fs_error.js` überspringen auf Windows komplett, sodass Windows-FS-Fehlercodes (`ENOENT`, `syscall`, `path`) keinen eigenen Test haben.
  5. `ci.yml:39` läuft ohne `-race` (`go test -race -count=1 ./...` zumindest auf Linux würde K2-5 sofort finden).
  6. `ci.yml:67, 75` führt `go vet` und `staticcheck` nur auf Linux aus; Windows- und macOS-spezifische Dateien (`path_windows.go`, `errno_windows.go`, `osmem_windows.go`, `osmem_darwin.go`) werden im Lint-Job nie geprüft.
- **Was passieren sollte:**
  - In `ci.yml`: auf `ubuntu-latest` `go test -race -count=1 ./...` ausführen; im `lint`-Job `GOOS=windows go vet ./...` und `GOOS=darwin go vet ./...` ergänzen.
  - Für Windows einen eigenen plattformneutralen FS-Fehler-Test (`fs.readFileSync(path.join(os.tmpdir(), 'kuhl-nonexistent-xyz'))` -> prüft `e instanceof Error`, `e.code === 'ENOENT'`, `e.syscall === 'open'`, ohne hartkodiertes `-2` und POSIX-Pfad), sodass `ENOENT` auch auf Windows getestet wird.
  - In `README.md:334-340` ehrlich nennen, dass auch `TestStreamPackages` in CI mangels Offline-npm-Cache überspringt (und `TestBrowserAgainstRealChromium` auf allen drei Runnern).
- **Erwartete Wirkung:** Die CI prüft tatsächlich die behauptete Plattform- und Race-Qualität.
- **Aufwand:** klein
- **Prüfung:** `GOOS=windows go vet ./...`, `GOOS=darwin go vet ./...`, `go test -race -count=1 ./...` lokal grün, danach CI-Matrix-Run.

---

## 7. Was am Code belegbar ist vs. was nur ein Lauf auf dem Zielsystem zeigen kann

### Am Code (und lokal unter Linux/amd64) direkt belegbar

- Alle Befunde K1-1 bis K1-10 (Semantikfehler in `runtime.go`, `process.go`, `osmod.go`, `crypto.go`, `events.js`, `path.go`, `fs.go`, `modules.go`, `exports.go`, `stream.js`, `assert.js`, `encoding.go`, `string_decoder.go`, `kuhl.go`).
- Alle Befunde K2-1 bis K2-5 (Lock-Traversal in `kpm/install.go`, Redirect-Bypass in `kpm/registry.go`, fehlende Limits in `http.go`/`crypto.go`/`cdp/ws.go`/`runtime.go`, Tarball-Check in `kpm/tarball.go`, Data Race auf `activeProcess`, `os.Exit` in `kpm/flags.go`).
- Alle Wartbarkeits- und Testlücken-Befunde K3-1 bis K3-3.
- Die statischen Plattformfehler (`"windows"` statt `"win32"`, `:` in `NODE_PATH`, `filepath.Abs` in `path.posix.relative`, fehlendes `GOOS`-`vet` in `ci.yml`).
- Der vollständige lokale Testlauf unter `linux/amd64` (39 Top-Level-Tests / 55 inkl. Subtests, 0 Fehlschläge, 0 Skips).

### Nur durch einen Lauf auf dem Zielsystem (Windows / macOS / CI-Runner / akmesh) prüfbar

- Ob `osmem_darwin.go` (`unix.SysctlUint64`/`SysctlUint32`) auf realem macOS sinnvolle Werte > 0 liefert und `osmem_windows.go` (`GlobalMemoryStatusEx`) auf realem Windows keine Struct-Alignment-Abweichung hat (hier nur am Code gelesen, nicht auf macOS/Windows ausgeführt).
- Ob `errno_windows.go` alle relevanten WSA-Fehlercodes auf realem Windows trifft (insbesondere weil `TestHTTPClient` auf Runnern ohne `node` `http_error.js` bisher übersprang).
- Ob `kpm` Hard-Link-Sharing (`TestStoreIsShared`) und `0444`-Permissions (`TestStorePermissions`, insbesondere `os.RemoveAll` auf read-only Dateien unter Windows!) auf NTFS unter Windows stabil bleiben.
- Welche Tests auf den konkreten GitHub-Actions-Runnern tatsächlich laufen vs. skippen (ob `node`/`npm`/Chromium vorhanden sind).
- Das Zusammenspiel von `kuhl` mit Landlock (`AKMESH_POLICY`) und `makebb`/Vendoring im Nachbar-Repo `akmesh`.
- Synchronität von `internal/browser/cdp/{ws.go,client.go}` mit dem Nachbar-Repo `suntoad` (`scripts/cdp-sync.sh check`).

---

## 8. Was ich nicht gelesen habe und warum es zählen könnte

- **`scripts/npm-probes/*.js`** (`probe_func.js`, `probe_func3.js`, `probe_glob.js`, `probe_load.js`, `probe_semver.js`, `probe_yaml.js`, `bruno_like.js`, `README.md`): Nicht Teil von Build oder `go test`, könnten aber zusätzliche reale npm-Paket-Abweichungen oder Workarounds zeigen.
- **`examples/browser-demo.js`, `examples/agent-task.js`, `examples/api-demo.json`**: Demoskripte; `api-demo.json` wird indirekt durch `TestAPIRunner` geprüft, die anderen beiden sind nicht in Tests eingebunden und könnten veraltete API-Aufrufe enthalten.
- **Einige `internal/nodejs/testdata/*.js`-Fixtures** (`argv.js`, `fs_roundtrip.js`, `timers.js`, `stream.js`, `stream_pkgs.js`, `browser.js`, `http_client.js`, `tty_fd.js`, `exit.js`, `exitcode.js`, `throw.js`, `syntax.js`, `nomodule.js`, sowie die Unterordner `mod/`, `gyp/`, `nested/`, `exp/node_modules/`, `esmonly/node_modules/`, `globfix/`): Alle diese Skripte liefen im lokalen `go test -v ./...` grün (auch gegen echtes `node`), ihr genauer Quelltext wurde aber nicht auf weitere hohle Assertions geprüft (außer den gelesenen `fs_error.js`, `os_shape.js`, `async.js`, `events.js`, `http_error.js`, `asserts.js`, `decoder.js`, `core_modules.js`, `esmonly/app.js`, `exp/main.js`).
- **Lizenz-/Meta-Dateien** (`LICENSE`, `NOTICE`, `THIRD_PARTY_NOTICES.md`, `.gitignore`): Nicht geprüft, ob alle aktuellen Abhängigkeiten aus `go.mod` in `THIRD_PARTY_NOTICES.md` aktuell sind.
- **Upstream-Quelltext von `goja` und `goja_nodejs`** (liegt im `GOMODCACHE` außerhalb von `/root/kuhl`): Details zur internen Microtask-/Eventloop-Reihenfolge (`eventloop.Run` / `StopNoWait` / `Terminate`) und `buffer.Bytes` wurden aus dem kuhl-Code und dem lokalen Testlauf erschlossen, nicht im Upstream-Quelltext verifiziert.
- **Nachbar-Repos `suntoad` und `akmesh`** (außerhalb von `/root/kuhl`): `scripts/cdp-sync.sh check` wurde nicht gegen `suntoad` gefahren; die Einbettung in `akmesh` wurde nicht geprüft.

---

## 9. Reihenfolge der Umsetzung (für den Executor)

Jeder Schritt folgt TDD (erst roten Test schreiben und scheitern sehen, dann Fix, dann grün) und endet mit einem eigenen Commit.

| Schritt | Befunde | Aufgabe | Abnahmekriterium | Beweisendes Kommando |
|---|---|---|---|---|
| 1 | K2-1, K2-2, K2-4 | `kpm`-Sandbox härten: `ValidPackageName` + Containment in `lock.go`/`install.go`, Redirect-Host-Check in `registry.go`, saubere Tarball-Pfadprüfung in `tarball.go` | Lock-Traversal, Cross-Host-Redirect und Windows-`\evil` werden abgelehnt; `foo..bar.js` wird entpackt | `go test -count=1 -v ./kpm` |
| 2 | K1-1 | `runtime.go` & `process.go`: `exitSignal` in `Run()` abfangen, `process.exitCode` nach `loop.Run()` lesen, `process.exit()` ohne Arg übernimmt `exitCode` | `setTimeout(() => process.exit(0))` -> Exit 0, `setTimeout(() => process.exit(7))` -> Exit 7, async `exitCode = 5` -> Exit 5, identisch zu `node` | `go test -count=1 -run 'TestAsyncExit|TestProcessExit|TestExitCode|TestSameAsRealNode' ./internal/nodejs` |
| 3 | K1-2, K1-5, K1-7 (Teil Windows) | `nodePlatform()` (`"win32"` auf Windows), `os_shape.js` auf echten Wert umstellen, `path.format` nil-sicher + `root`, `path.posix.relative` ohne `filepath.Abs`, `NODE_PATH` mit `filepath.SplitList` | `os_shape.js` vergleicht echte Werte mit `node`; `path.format({})` panict nicht; `GOOS=windows go vet ./...` grün | `go test -count=1 -run 'TestOS|TestPath|TestSameAsRealNode' ./internal/nodejs && GOOS=windows go vet ./...` |
| 4 | K1-3, K1-4 | `crypto.go`: gemeinsames `hashObject` mit `Undefined`-Check für `digest()` und `state.done`-Check in `createHmac.update`; `events.js`: `done` statt `handler` in `once()`, `emit('newListener')` in `addListener()` | `digest()` ohne Argument liefert `Buffer`; `events.once()` und `'newListener'` laufen gegen `node` identisch | `go test -count=1 -run 'TestCrypto|TestNewCoreModules|TestSameAsRealNode/(events|asserts)' ./internal/nodejs` |
| 5 | K1-6, K1-8, K1-9 | `fs.go`: `realPath` wirft `ENOENT`, `unlinkSync`/`rmdirSync` prüfen Dateityp, `stats()` liefert echte JS-`Date`s; `stream.js`: `createReadStream` emittiert `'error'` asynchron, `Transform.end` ruft `_flushFn`; `assert.js` + `encoding.go`/`string_decoder.go` reparieren | Alle neuen und bestehenden FS-, Stream-, Assert- und Decoder-Tests gegen `node` grün | `go test -count=1 -run 'TestFS|TestStreams|TestNewCoreModules|TestSameAsRealNode' ./internal/nodejs` |
| 6 | K1-7 (Rest), K1-10 | `exports.go`: strikte `exports`-Kapselung ohne FS-Fallback + Traversal-Prüfung; `modules.go`: `stripShebang`; `runtime.go`/`kuhl.go`: Hauptskript im CommonJS-Wrapper + `PrintResult` für `-p` mit Statements | Shebang-Skript, Top-Level-`return`, unexportierter Subpfad und `kuhl -p "const a=1; a+2"` funktionieren wie unter `node` | `go test -count=1 -run 'TestPrint|TestRequire|TestESMOnly|TestSameAsRealNode' ./internal/nodejs` |
| 7 | K2-5, K2-3 | `activeProcesses` als `sync.Map`, `kpm/flags.go` ohne `os.Exit` + korrekter Fehler bei unbekannter Option und `kpm build --dir`; Ressourcen-Limits (`Options.Timeout`, HTTP-Default-Timeout + 64-MiB-Limit + `CloseIdleConnections`, `randomBytes`-Limit, `cdp/ws.go`-Frame-Limit + `cdp-sync.sh push` nach `suntoad`) | `go test -race -count=1 ./...` grün inkl. parallelem `kuhl.Run`, Timeout-Test, HTTP-/Crypto-Limit-Tests; `TestCopiesAreMarked` grün | `go test -race -count=1 ./...` |
| 8 | K3-2, K3-3, K3-1 | `TestHTTPClient` (`http_error.js` vor `LookPath("node")`), `kpm/install.go` (`WriteLock`-Fehler + `cached`-Zähler), `kpm`-Tests für `add`/`verify`/`list`/`build`/`--esm-compat`/`AllowHost`, tote Code-Stellen und Duplikate (`bytesToString`, `isTTY`, `util.js`, `node_test.go`) bereinigen | Alle `kpm`-Befehle getestet; `go list -deps ./cmd/kpm` frei von `goja`, `cmd/kuhl` frei von `esbuild` | `go test -race -count=1 ./... && go vet ./...` |
| 9 | K4-2 | `.github/workflows/ci.yml`: `-race` auf `ubuntu-latest`, `GOOS=windows` und `GOOS=darwin` in `go vet`; plattformneutraler Windows-`ENOENT`-Test; `README.md` aktualisieren (CI-Skips, `/proc`-Limits) | Alle lokalen Checks grün; bereit zum Push für Matrix-Prüfung auf ubuntu/macos/windows | `gofmt -l . && go vet ./... && GOOS=windows go vet ./... && GOOS=darwin go vet ./... && go test -race -count=1 ./...` |
