# Planner-Empfehlungen: Was kuhl von go-webengine/engine (suntoad) lernen kann

Stand: 2026-12-14. Umsetzungsstand 2026-12-15: K1 bis K7 sind umgesetzt und als
Tickets kuhl-a3c.1 bis kuhl-a3c.7 geschlossen, K8 (Intl) bleibt zurueckgestellt.
Korrekturen am Bericht: wazero ist auf beiden Seiten v1.12.0, und die Engine
waehlt wie kuhl den Interpreter (`js/wasm.go:189`), keinen JIT-Compiler (A5
damit erledigt).

Bezugspunkte:
- `kuhl`: Commit `571c4d2`, Go `1.27.5` (laut `README.md:601`), `goja` Stand `2026-12-03` (`go.mod:6`), `esbuild v0.28.2` (`go.mod:8`), `wazero v1.12.0` (`go.mod:10`), `browserhttp v0.2.0` (`go.mod:9`), BSD-3-Clause (`README.md:1022`).
- `suntoad`: Commit `91fcef7`, bindet `github.com/go-webengine/engine v0.51.0` (`go.mod:7`), BSD-3-Clause.
- `engine`: `github.com/go-webengine/engine@v0.51.0`, `goja` Stand `2026-11-21` (`go.mod:8`), `esbuild v0.28.2`, `wazero v1.12.0`, BSD-3-Clause.
- `esbuildsandbox`: `github.com/go-webengine/esbuildsandbox@v0.1.0`, BSD-3-Clause.
- Gewicht-Referenz (`kuhl/README.md:601-602,920-922`): `kuhl` Binary 38,6 MB ungestrippt / 27,2 MB gestrippt (`-s -w`); `kpm` 11,7 MB gestrippt.

Hinweis zu den `goja`-Versionen: Die Engine pinnt eine 12 Tage ältere `goja`-Fassung (`2026-11-21`) als `kuhl` (`2026-12-03`, plus `goja_nodejs`). Abweichungen bei Syntax-Unterstützung oder Builtin-Verhalten können teilweise aus diesem Versionsabstand stammen; alle Empfehlungen unten sind am tatsächlich gelesenen Code beider Stände geprüft.

---

## 1. Direkte Antwort

### 1.1 Übernahmeliste für kuhl (geordnet nach Nutzen-Aufwand-Verhältnis)

Alle 8 Kandidaten bringen **null neue Abhängigkeiten**, **kein cgo**, **keine neuen Lizenzpflichten** und vernachlässigbaren Binary-Zuwachs (< 50 KB gesamt):

1. **K1: `fetch.go` - Harte Ablehnung statt stiller Truncation + wiederverwendeter `http.Client`** (Bugfix + Ressourcen)
   - Problem in `kuhl`: `internal/nodejs/fetch.go:165` nutzt `io.ReadAll(io.LimitReader(resp.Body, fetchMaxBody))`. Antworten über 64 MiB werden still ohne Fehler abgeschnitten (korruptes JSON/Binary). Zudem baut `fetch.go:124` bei jedem Request einen neuen `http.Client{Transport: browserhttp.NewTransport()}` (kein Keep-Alive/Connection-Pooling).
   - Vorbild Engine: `js/net.go:125-131` liest `limit+1` Bytes und bricht bei Überschreitung mit explizitem Fehler ab; `js/net.go:83-84` teilt den `http.Client` über Requests hinweg.
   - Kosten: ~25 LOC, 0 KB Binary, 0 neue Deps, minimale Wartungslast.

2. **K2: `wasm.go` - Konfiguriertes 256-MiB-Speicherlimit tatsächlich an wazero durchreichen** (Security-/DoS-Bugfix)
   - Problem in `kuhl`: `internal/nodejs/wasm.go:21,39` dokumentiert und definiert `defaultMaxWasmMemoryBytes = 256 << 20` (256 MiB), aber `wasmRT()` (`wasm.go:93`) übergibt `WithMemoryLimitPages(maxWasmMemoryPages)` (= 65536 Pages = **4 GiB**). Ein WASM-Modul kann über `memory.grow` 4 GiB belegen; nur `new WebAssembly.Memory(...)` prüft 256 MiB (`wasm.go:478,509`).
   - Vorbild Engine: `js/wasm.go` leitet `WithMemoryLimitPages` direkt aus dem konfigurierten `MaxWasmMemoryBytes / wasmPageSize` ab.
   - Kosten: ~5 LOC, 0 KB Binary, 0 neue Deps.

3. **K3: `web-api.js` - `TextEncoder.prototype.encodeInto` korrigieren (UTF-8-Grenzen + UTF-16-Code-Units)** (Spec-Bugfix)
   - Problem in `kuhl`: `internal/nodejs/js/web-api.js:28-33` schneidet `bytes` blind bei `dest.length` ab (zerstört Multi-Byte-UTF-8-Sequenzen am Pufferende) und meldet immer `read: String(input).length` selbst wenn `dest` zu klein war.
   - Vorbild Engine: `js/encoding.go:27-57` (30 Zeilen Go) kodiert runenweise, stoppt vor abgeschnittenen Sequenzen und zählt UTF-16-Code-Units (`r > 0xFFFF` -> `+2`, sonst `+1`).
   - Kosten: ~30 LOC (JS oder kleiner Go-Helper), ~1 KB Binary, 0 neue Deps.

4. **K4: `modules.go` - Lazy-esbuild-Compile-Fallback bei `goja.Compile`-Fehler** (hoher Praxisnutzen, 0 neue Deps)
   - Problem in `kuhl`: `internal/nodejs/modules.go:456` bricht ab, wenn eine CJS-Datei ES2018+-Syntax wie `async function*` enthält (`README.md:208-211`, z. B. `playwright-core 1.65.2`), obwohl `github.com/evanw/esbuild/pkg/api` über `internal/nodejs/esm.go:16` **bereits im `kuhl`-Binary gelinkt** ist. Nutzer müssen heute vorab `kpm transpile` fahren.
   - Vorbild Engine: `js/js.go:570-585` + `js/transpile.go` versuchen zuerst `goja.Compile` (Zero-Overhead im Normalfall) und rufen `api.Transform(..., Target: api.ES2017)` nur im Fehlerfall als Fallback auf.
   - Kosten: ~25-35 LOC, ~2 KB Binary, **0 neue Deps** (esbuild ist bereits drin). Wartung gering; klarer Gewinn für Out-of-the-box-Kompatibilität.
   - Hinweis Node-Semantik: `api.Transform` (kein Bundling) erhält Zeilen/CJS-Struktur und erfordert kein Dateisystem-Scanning.

5. **K5: `events-web.js` - `EventTarget` um `{ once: true }`, Listener-Deduplizierung und `stopImmediatePropagation()` ergänzen** (Spec-Lücke)
   - Problem in `kuhl`: `internal/nodejs/js/events-web.js:28,47-51` ignoriert das dritte Argument (`options`/`once`), registriert denselben Listener mehrfach und hat ein leeres No-Op für `stopImmediatePropagation()`.
   - Vorbild Engine: `js/events.go:35-65` modelliert `eventListenerEntry{handler, once}` mit Deduplizierung und sauberem Abbruch.
   - Kosten: ~35 LOC in `events-web.js`, ~1 KB Binary, 0 neue Deps.

6. **K6: `web-api.js` - Tiefen- und Knotengrenze in `structuredClone` (analog Engine-Regel: native/rekursive Operationen intern begrenzen)** (DoS-/Stack-Schutz)
   - Problem in `kuhl`: `internal/nodejs/js/web-api.js:1271-1336` erkennt zwar Zyklen (`seen`), hat aber keine Tiefen- oder Knotenanzahl-Grenze.
   - Vorbild Engine: `js/clone.go:14-15,131-132` (`cloneMaxDepth = 64`, `cloneMaxValues = 20000`, expliziter `DataCloneError` statt Stack-Overflow/OOM).
   - Kosten: ~15 LOC in `web-api.js`, < 1 KB Binary, 0 neue Deps.

7. **K7: `session.go` / `runtime.go` - Optionaler `MaxJSHeapBytes`-Heap-Watchdog (Opt-in, Default 0 = aus für CLI, konfigurierbar für Embedding)** (Ressourcenschutz)
   - Problem in `kuhl`: `SessionOptions` (`internal/nodejs/session.go:41-56`) und `Options` (`runtime.go`) haben `Timeout`, aber keinen Speicherschutz gegen allokierende Endlosschleifen in eingebetteten Skripten (z. B. Bruno-Runner / fremde Pakete).
   - Vorbild Engine: `engine.go:126-134,708-748` (`heapGuardedContext` pollt `runtime.ReadMemStats` leichtgewichtig und ruft `vm.Interrupt` bei Überschreitung von `start + MaxJSHeapBytes`). Wichtig dabei die Engine-Erkenntnis (`FIDELITY.md:1169`, `js/dom.go:1903`): `vm.Interrupt` greift erst beim nächsten JS-Bytecode, ersetzt also keine internen Caps in Go-Bindings.
   - Kosten: ~50 LOC, ~2 KB Binary, 0 neue Deps. Für CLI default aus (`0`), für Embedding/Session opt-in konfigurierbar, damit normale CLI-Skripte nicht überraschend abbrechen.

8. **K8 (Bedingt / auf Bedarf): Schlankes, CLDR-freies `Intl`-Grundgerüst (Pure Go)**
   - Problem in `kuhl`: `Intl` fehlt komplett (`README.md:914`). Pakete, die `Intl.DateTimeFormat`, `Intl.NumberFormat`, `Intl.Collator` oder `Intl.Segmenter` beim Import initialisieren, stürzen sofort ab.
   - Vorbild Engine: `js/intl.go` (522 Zeilen Pure Go, 0 Deps, kein CLDR-Datenballast) deckt alle 9 `Intl`-Konstruktoren pragmatisch ab.
   - Kosten: ~300-500 LOC Go, ~30-50 KB Binary, 0 neue Deps.
   - **Abwägung**: `kuhl/README.md:914-915` dokumentiert bewusst, dass fehlendes `Intl` einen Fehler statt falscher Sortierung liefern soll. Daher nur übernehmen, wenn konkrete Zielpakete an `Intl` scheitern - oder als eng geschnittener Opt-in/Subset (z. B. `DateTimeFormat`/`NumberFormat`/`Locale` mit ehrlicher Beschränkung, ohne stille Falschsortierung bei `Collator`).

---

### 1.2 Ablehnungsliste für kuhl (bewusst NICHT übernehmen)

1. **A1: DOM, CSS, Layout, Paint, Paginate, PDF-Canvas, Office-Canvas, Fonts, WebGPU (`dom/`, `css/`, `layout/`, `paint/`, `paginate/`, `pdfcanvas/`, `officecanvas/`, `wgslmsl/`, `js/dom.go`, `js/gpu.go`)**
   - Grund: Das ist eine vollständige Browser-/PDF-Rendering-Engine. `kuhl` ist eine Node-kompatible Skript-Laufzeit. Übernahme würde dutzende MB Binary, `purego`-Systembibliothek-Bindungen und fremde Browser-Semantik einschleppen.

2. **A2: Multi-VM `worker_threads.Worker` + `SharedArrayBuffer` + `Atomics` (`js/worker.go`, `js/atomics.go`, `js/clone.go`)**
   - Grund: Die Engine braucht ~1.580 LOC Go (`worker.go` 657 + `atomics.go` 572 + `clone.go` 351) für eine browser-spezifische Multi-VM-Architektur mit Mutex-emuliertem `SharedArrayBuffer` und `waiters`-Map. In Node müsste ein `Worker` zudem das komplette `moduleSystem`, `process`, `fs`, `liveHost`, `MessagePort`-Transfer und `workerData` je VM initialisieren. `kuhl/internal/nodejs/jsmodules/worker_threads.js:1-33` und `README.md:775` treffen bewusst die ehrliche Entscheidung: Single-Thread, klare Ablehnung statt halb-funktionierender Threads. Aufwand und Wartungslast (Thread-Safety aller Node-Module) sind für `kuhl` unverhältnismäßig.

3. **A3: `esbuildsandbox` als neue Modul-Abhängigkeit (`github.com/go-webengine/esbuildsandbox`)**
   - Grund: `kuhl` nutzt in `internal/nodejs/esm.go:58` nur `api.Transform` (kein Bundling, kein Filesystem-Resolve - der Glob-Import-Leak in `esbuild` betrifft laut `esbuildsandbox/README.md` ausschließlich `api.Build` mit `Bundle: true`). In `kpm/build.go:243` und `kpm/bundle.go:102` läuft `api.Build` bewusst auf dem echten lokalen Projektverzeichnis, wo lokale Dateien aufgelöst werden *sollen* (und `kpm/bundle.go:125-138` lehnt dynamische `require()` bereits explizit ab). Sollte `kuhl` jemals untrusted Remote-Code über `api.Build` bündeln, lässt sich das Muster (einmaliges leeres `os.MkdirTemp`) in 15 Zeilen selbst schreiben, ohne ein weiteres Modul einzubinden.

4. **A4: `modules.go` / `require.go` Online-ES-Module-Bundler der Engine**
   - Grund: Die Engine bündelt `<script type="module">` über HTTP mit esbuild (`modules.go:395 LOC`) und biegt `import(expr)` via `Supported: {"dynamic-import": false}` auf eine HTTP-fetch-`require()`-Bridge um (`js/require.go:198 LOC`). `kuhl` hat bereits eine deutlich präzisere Node-kompatible Lösung für lokale Dateien (`modules.go`, `esm.go`, `importfix.go` mit `rewriteDynamicImport`, `esmNamespaces`, Live-Getter-Accessors für `export let` und exakten Node-Fehlercodes `ERR_MODULE_NOT_FOUND` / `ERR_PACKAGE_PATH_NOT_EXPORTED`).

5. **A5 (korrigiert 2026-12-14): wazero-Engine - kein Unterschied, beide nutzen den Interpreter**
   - Frühere Behauptung des Plans war falsch: Sie stützte sich auf den Kommentar `js/wasm.go:36-41`, der wazeros Compiler-Engine allgemein beschreibt. Der Code der Engine wählt in `js/wasm.go:189` ausdrücklich `wazero.NewRuntimeConfigInterpreter()`, genau wie `kuhl/internal/nodejs/wasm.go:91`. Ein Compiler/JIT ist in der Engine nicht im Einsatz; ein Umstellungsthema besteht daher nicht.

6. **A6: `OPFS` (`js/opfs.go`), Service Worker, `localStorage`/`sessionStorage`, `IndexedDB`**
   - Grund: Browser-Storage-APIs. `kuhl` hat echtes `node:fs` und `node:sqlite` (`README.md:604`).

7. **A7: Engine `js/crypto.go` statt kuhls `crypto.go`**
   - Grund: `kuhl` ist hier bereits **deutlich** weiter als die Engine (`crypto.go` 508 LOC + `cipher.go`, `sign.go`, `scrypt.go`, `keyobj.go`, `jwk`, `webcrypto` vs. Engine 324 LOC mit nur SHA/HMAC/randomValues/randomUUID).

8. **A8: `awaitBounded[T]` Goroutine-Wrapper für `api.Transform`**
   - Grund: `awaitBounded[T]` (`engine/modules.go:257-278`) existiert für langlaufende HTTP-gestützte `api.Build`-Läufe. Ein einzelnes lokales `api.Transform` im Speicher dauert Millisekunden; ein Goroutine-Wrapper, der bei Abbruch eine hängende Goroutine zurücklässt, lohnt sich nur bei Netzwerk-Bundling.

---

## 2. Rangfolge nach Aufwand und Nutzen (Ausführungsplan für Executor)

Reihenfolge: Zuerst echte stille Bugs (K1-K3), dann der größte Funktionsgewinn bei 0 neuen Deps (K4), dann Spec-Härtung (K5-K6), zuletzt opt-in Ressourcenschutz (K7). K8 bleibt zurückgestellt, bis ein reales Paket daran scheitert.

### Schritt 1 (K1): `fetch.go` - Reject statt Silent Truncation + geteilter `http.Client`
- Dateien: `internal/nodejs/fetch.go:115-185`, `internal/nodejs/fetch_test.go` (neu oder erweitern).
- Änderung:
  1. Einen gemeinsamen Basis-`browserhttp.Transport` (oder geteilten `http.Client`-Pool, pro Redirect-/Timeout-Policy nur leichtgewichtige `http.Client`-Kopie mit demselben `Transport`) wiederverwenden, statt in `fetch.go:124` pro Request `browserhttp.NewTransport()` neu anzulegen.
  2. In `fetch.go:165` `io.ReadAll(io.LimitReader(resp.Body, fetchMaxBody+1))` lesen; wenn `len(data) > fetchMaxBody`, Fehler zurückgeben (`"fetch: response body exceeds 64 MiB limit"`), niemals abgeschnittene Daten liefern.
- Abnahmekriterium:
  - Test mit `httptest.Server`, der `fetchMaxBody+1` Bytes liefert (oder über eine testbare Konstante/Variable `fetchMaxBody` auf 1024 Bytes reduziert): `fetch()` muss mit Fehler/Reject enden, nicht mit abgeschnittenem Body.
  - Zweiter Test: zwei `fetch()`-Aufrufe gegen denselben `httptest.Server` nutzen dieselbe TCP-Verbindung (Connection-Reuse prüfbar über `Server.ConnState`).
- Prüfkommando: `go test -run TestFetch ./internal/nodejs/...`

### Schritt 2 (K2): `wasm.go` - 256-MiB-Limit wirklich in `wazero` durchsetzen
- Dateien: `internal/nodejs/wasm.go:37-42,87-98`, `internal/nodejs/wasm_test.go`.
- Änderung:
  - In `wasm.go:93` `WithMemoryLimitPages(uint32(defaultMaxWasmMemoryBytes / wasmPageSize))` (= 4096 Pages = 256 MiB) statt `maxWasmMemoryPages` (65536 Pages = 4 GiB) setzen.
- Abnahmekriterium:
  - Test mit minimalem WASM-Modul, das `memory.grow` auf > 4096 Pages (z. B. 4097 Pages) anfordert: `memory.grow` liefert `-1` (Fehlschlag) statt 256+ MiB zu allozieren.
- Prüfkommando: `go test -run TestWasm ./internal/nodejs/...`

### Schritt 3 (K3): `web-api.js` - `TextEncoder.prototype.encodeInto` korrigieren
- Dateien: `internal/nodejs/js/web-api.js:28-33`, dazugehöriger JS/Go-Test in `internal/nodejs/`.
- Änderung:
  - Runen-/Codepoint-weise UTF-8-Kodierung in `dest` (entweder sauber in JS über `codePointAt` mit `cp > 0xFFFF ? 2 : 1` UTF-16-Step und 1/2/3/4-Byte-Prüfung gegen `dest.length`, oder über einen kleinen Go-Helper analog `engine/js/encoding.go:27-57`).
  - Bei zu kleinem `dest` vor dem nächsten Zeichen stoppen, keine halben Multi-Byte-Sequenzen schreiben, exaktes `{ read, written }` zurückgeben.
- Abnahmekriterium:
  - Test mit ASCII, Umlaut (`"ä"`, 2 UTF-8-Bytes, 1 UTF-16-Unit) und Emoji (`"😀"`, 4 UTF-8-Bytes, 2 UTF-16-Units) in Puffer der Größen 1, 2, 3, 4, 5 Bytes: `dest` enthält nur gültiges UTF-8, `read` zählt UTF-16-Code-Units, `written` zählt geschriebene Bytes.
- Prüfkommando: `go test -run TestTextEncoder ./internal/nodejs/...`

### Schritt 4 (K4): `modules.go` - Lazy-esbuild-Fallback bei `goja.Compile`-Fehler
- Dateien: `internal/nodejs/modules.go:449-461`, `internal/nodejs/esm.go`, `internal/nodejs/modules_test.go`.
- Änderung:
  - Wenn `goja.Compile` in `compileModule` (und optional in `session.go:133` / `runtime.go`) für Nicht-Embedded-Code einen `*goja.CompilerSyntaxError` liefert, einmalig `api.Transform(string(src), api.TransformOptions{Loader: api.LoaderJS, Target: api.ES2017, Format: api.FormatDefault, Sourcefile: filename})` ausführen und `goja.Compile` auf dem Ergebnis wiederholen.
  - Wichtig: Nur bei Compile-Fehler (kein Performance-Verlust für 99 % normaler CJS-Dateien); wenn `api.Transform` ebenfalls fehlschlägt, den ursprünglichen Fehler oder den klaren Syntax-Fehler melden.
- Abnahmekriterium:
  - Test mit einer `.cjs`-Datei, die `async function* gen() { yield 1; yield 2; }` enthält: `require("./gen.cjs")` funktioniert ohne `kpm transpile` und liefert die erwarteten Werte.
  - Test mit normaler ES5/ES2017-Datei: `api.Transform` wird nicht aufgerufen (Zero-Overhead).
- Prüfkommando: `go test -run TestCompileFallback ./internal/nodejs/...`

### Schritt 5 (K5): `events-web.js` - `EventTarget` (`once`, Deduplizierung, `stopImmediatePropagation`)
- Dateien: `internal/nodejs/js/events-web.js:12-75`, Test in `internal/nodejs/`.
- Änderung:
  - `Event`: internes Flag `_immediateStopped = false`, in `stopImmediatePropagation()` auf `true` setzen, in `dispatchEvent`-Schleife abbrechen.
  - `addEventListener(type, listener, options)`: Duplikate (selber `listener` für selben `type`) ignorieren; `options && options.once` speichern und vor Aufruf entfernen.
- Abnahmekriterium:
  - Test: Doppeltes `addEventListener("x", fn)` ruft `fn` nur einmal auf; `{ once: true }` feuert exakt einmal; `stopImmediatePropagation()` verhindert den zweiten Listener.
- Prüfkommando: `go test -run TestEventTarget ./internal/nodejs/...`

### Schritt 6 (K6): `web-api.js` - Tiefen- und Knotenlimit in `structuredClone`
- Dateien: `internal/nodejs/js/web-api.js:1271-1336`, Test in `internal/nodejs/`.
- Änderung:
  - Zähler `{ count: 0 }` (Limit z. B. `20000` oder `100000`, passend zu Node-Scripts) und `depth`-Parameter (Limit `64` oder `128`) durch `cloneValue` reichen; bei Überschreitung `throw dataCloneError(...)`.
- Abnahmekriterium:
  - Test: Tief verschachteltes Objekt (Tiefe 200) wirft kontrolliert `DataCloneError` statt goja-Stack-Overflow.
- Prüfkommando: `go test -run TestStructuredClone ./internal/nodejs/...`

### Schritt 7 (K7): `session.go` / `runtime.go` - Opt-in `MaxJSHeapBytes`
- Dateien: `internal/nodejs/session.go:41-56,141-172`, `internal/nodejs/runtime.go`, Test in `internal/nodejs/`.
- Änderung:
  - Neues Feld `MaxJSHeapBytes int64` (Default `0` = aus) in `SessionOptions` / `Options`.
  - Wenn `> 0`, leichten Watchdog (wie `engine.go:708-748`, z. B. 25 ms Intervall, `runtime.ReadMemStats`) starten, der bei `HeapAlloc - start > MaxJSHeapBytes` `s.live.fail(errHeapLimit)` + `vm.Interrupt(...)` auslöst und per `defer` sauber gestoppt wird.
- Abnahmekriterium:
  - Test mit `MaxJSHeapBytes: 16 << 20` und einem Skript `const a = []; while (true) a.push("x".repeat(1024));`: bricht kontrolliert mit `errHeapLimit` ab.
- Prüfkommando: `go test -run TestSessionHeapLimit ./internal/nodejs/...`

---

## 3. Rückrichtung: Was Engine oder suntoad von kuhl übernehmen sollten

Lizenzlage: `kuhl` (`README.md:1022`), `suntoad` (`go.mod`) und `go-webengine/engine` (`README.md`) stehen alle unter **BSD-3-Clause**. Übernahmen in beide Richtungen sind lizenzrechtlich kompatibel (Copyright-/Notice-Zeile wahren, wie `kuhl/internal/nodejs/wasm.go:3-4` bereits vorbildlich macht).

### 3.1 Geteilte CDP-Dateien zwischen `kuhl` und `suntoad`
- Beleg: `internal/browser/cdp/COPIES.txt:1-15` und `suntoad/internal/render/cdp/COPIES.txt:1-15` sind aktuell **exakt synchron**:
  - `ws.go`: `25166c3cdca0a7506d0b28980764bd80a4756c8d932e11b015192cf012bd5d70`
  - `client.go`: `57852d001ee74185352d4a129de3ac4f7d89c76d0d84ae03f0b7268a573d6b67`
- Bewertung: Das Muster (bewusste Kopie ohne gemeinsames Modul, abgesichert durch `TestCopiesAreMarked` + `scripts/cdp-sync.sh`) ist für `kuhl`s Schlankheitsziel genau richtig, weil es `tcell`/`pdfkit` aus `kuhl`s Modulgraph heraushält. Kein Umbau nötig.

### 3.2 Konkrete Kandidaten für `go-webengine/engine` (aus `kuhl`)

1. **R1: Synchrone `WebAssembly.Module`/`Instance`-Konstruktoren + echte Error-Klassen (`kuhl/internal/nodejs/wasm.go:202-266`)**
   - In `engine@v0.51.0/js/wasm.go:88-90` fehlen die synchronen Konstruktoren `new WebAssembly.Module(bytes)` und `new WebAssembly.Instance(mod, imports)` noch. `kuhl` hat sie bereits sauber über `wazero` gebaut (~65 LOC), inklusive `instanceof`-Prototypen und `CompileError`/`LinkError`/`RuntimeError` auf `Error.prototype`.
   - Kosten für Engine: ~70 LOC, 0 Deps, keine Risiko-Änderung an bestehenden Async-Pfaden.

2. **R2: Deterministischer Min-Heap-Timer-Scheduler (`kuhl/internal/nodejs/timers.go:21-242`)**
   - `kuhl` löst goja_nodejs-Timer-Races (gleiche Deadline in zufälliger Goroutine-Reihenfolge, verschluckte Callback-Exceptions) sauber über einen `(when, id)`-Min-Heap (`container/heap`) mit genauem deterministischem Dispatch. Falls die Engine in `js/timers.go` noch einfache Slices/Sortierungen oder Goroutine-Timer nutzt, ist `kuhl/internal/nodejs/timers.go` eine sehr kompakte Vorlage (~240 LOC, 0 Deps). (Hinweis: `engine/js/timers.go` wurde nicht im Detail gelesen - siehe Abschnitt 5.)

3. **R3: Prozessweiter `*goja.Program`-Cache für statische Bootstrap-/Shim-Skripte (`kuhl/internal/nodejs/modules.go:442-460`)**
   - `kuhl` cached kompilierte `*goja.Program` in `embeddedPrograms sync.Map` (ein `*goja.Program` ist in goja goroutine- und runtime-übergreifend wiederverwendbar; spart laut `modules.go:444` ~50 ms pro Session). Für `suntoad`/Engine, die pro geladener Webseite eine neue `goja.Runtime` hochfahren, lohnt sich dieses Muster für alle internen JS-Shims.
   - Kosten: ~15 LOC, 0 Deps.

4. **R4: Erweiterte `crypto.subtle`-Algorithmen aus `kuhl/internal/nodejs/crypto.go` (+ `cipher.go` / `sign.go`)**
   - Die Engine unterstützt in `js/crypto.go:69-140` bisher nur `digest` (SHA-*) und `HMAC` (`importKey`/`sign`/`verify`). Wenn Webseiten in `suntoad` AES-GCM, PBKDF2, HKDF oder RSA/ECDSA über `crypto.subtle` nutzen, liegen reine Stdlib-Go-Implementierungen in `kuhl` bereit (0 neue Deps, pure Go).

5. **R5: `suntoad/fetch/fetch.go:29` - Silent-Truncation-Check gegenprüfen**
   - `suntoad/fetch/fetch.go:29` definiert `maxBodyBytes = 32 << 20`. (Die eigentliche `ReadAll`-Stelle in `fetch.go` ab Zeile 151 wurde nicht mehr gelesen; sollte analog K1 auf `LimitReader(..., maxBodyBytes+1)` statt stiller Abschneidung geprüft werden.)

---

## 4. Belege nach Themengebieten

| Thema | Engine (`engine@v0.51.0`) | kuhl (`571c4d2`) | Bewertung |
|---|---|---|---|
| **Transpilation / ES2017** | Lazy-Fallback bei `goja.Compile`-Fehler (`js/js.go:570-585`, `js/transpile.go`); `Supported: {"dynamic-import": false}` für HTTP-`require` (`js/require.go:198 LOC`). | `api.Transform` nur für ESM-Dateien (`esm.go:58`, `modules.go:395-401`); CJS ohne Fallback (`modules.go:456`); eigener Scanner `rewriteDynamicImport` (`importfix.go:148-286`). | **Übernehmen (K4)**: Lazy-Fallback in `modules.go:456` kostet 0 Deps, da esbuild schon gelinkt ist. |
| **esbuild Sandbox** | `esbuildsandbox.ResolveDir()` gegen Glob-Dynamic-Import-Leak bei `api.Build` (`esbuildsandbox.go:1-91`). | `esm.go:58` nutzt nur `api.Transform`; `kpm/build.go:243` & `kpm/bundle.go:102` bündeln lokale Projekte und verbieten dynamisches `require` (`bundle.go:125-138`). | **Ablehnen (A3)**: Kein akutes Risiko im aktuellen kuhl-Pfad; bei Bedarf 15-LOC-Eigenbau. |
| **WebAssembly** | `wazero v1.12.0`, Interpreter (`js/wasm.go:189`), kein sync `new Module/Instance` (`js/wasm.go:88-90`), `MaxWasmMemoryBytes` durchgereicht. | Adaptiert von Engine (`wasm.go:3-4`), `wazero v1.12.0`, Interpreter (`wasm.go:91`), hat sync `Module`/`Instance` + Error-Klassen (`wasm.go:202-266`). **Bug**: `wasm.go:93` setzt `maxWasmMemoryPages` (4 GiB) statt `defaultMaxWasmMemoryBytes` (256 MiB). | **Bugfix übernehmen (K2)**; sync Konstruktoren rückspiegeln (**R1**). |
| **Netz / `fetch`** | Gemeinsamer `http.Client`, `defaultMaxRequests=100`, `defaultMaxResponseBytes=8<<20`, Reject bei Überschreitung (`js/net.go:83-84,125-131`). | `fetch.go:124` neuer `http.Client`+`browserhttp.NewTransport()` pro Request; `fetch.go:165` `io.LimitReader(resp.Body, fetchMaxBody)` schneidet still ab. | **Übernehmen (K1)**: Beide Fehler direkt beheben. |
| **Encoding** | Pure-Go `TextEncoder`/`TextDecoder` (`js/encoding.go:1-117`); `encodeInto` runen- und UTF-16-korrekt (`encoding.go:27-57`). | `web-api.js:20-55` über `Buffer`; `encodeInto` (`web-api.js:28-33`) schneidet UTF-8-Bytes ab und meldet falsches `read`. | **Übernehmen (K3)**: `encodeInto` fixen. |
| **Events** | `js/events.go:35-65`: Deduplizierung, `once`, `setOnHandler`, `stopImmediatePropagation`. | `events-web.js:28,47-51`: kein `once`, keine Deduplizierung, `stopImmediatePropagation` ist No-Op. | **Übernehmen (K5)**: ~35 LOC in `events-web.js`. |
| **Structured Clone** | `js/clone.go:1-351`: VM-agnostisch, `cloneMaxDepth=64`, `cloneMaxValues=20000`, `cloneNull`. | `web-api.js:1271-1336`: In-VM JS-Clone mit Zyklenerkennung und Stream-Transfer, aber ohne Tiefen-/Knoten-Cap. | **Übernehmen (K6)**: Tiefen-/Knoten-Cap ergänzen. |
| **Worker / SAB / Atomics** | Multi-VM `js/worker.go` (657 LOC), `js/atomics.go` (572 LOC), `workerInboxCap=64`. | Bewusst Single-Thread (`worker_threads.js:1-33`, `README.md:775`). | **Ablehnen (A2)**: Zu schwer und wartungsintensiv für Node-Semantik. |
| **Ressourcen-Guards** | `engine.go:708-748` (`heapGuardedContext`, Default 768 MiB); interne Caps in jedem nativen Binding (`FIDELITY.md:1169`). | `Timeout` in `session.go:48-55,142-150`, kein Heap-Guard. | **Übernehmen (K7)**: Opt-in `MaxJSHeapBytes`. |
| **Crypto** | `js/crypto.go` (324 LOC): `getRandomValues` (64-KiB-Quota), `randomUUID`, `subtle` (SHA, HMAC). | `crypto.go` (508 LOC) + Zusatzdateien: vollständiges Node-`crypto` + `webcrypto` (AES-GCM, RSA, PBKDF2, HKDF, Scrypt, JWK). | **Ablehnen (A7)**; stattdessen Rückrichtung (**R4**). |
| **Intl** | `js/intl.go` (522 LOC): 9 Konstruktoren, CLDR-frei, pure Go. | Fehlt bewusst (`README.md:914`). | **Bedingt (K8)**: Erst bei konkretem Paketbedarf. |

---

## 5. Was nicht gelesen wurde und warum es wichtig sein könnte

- `engine@v0.51.0/transport.go`: Enthält laut `README.md` die `browserhttp`-Einbindung, Per-Host-Concurrency und `Retry-After`-Logik. Könnte für `kuhl/internal/nodejs/fetch.go` (Rate-Limit-/Header-Details) weitere Anregungen liefern, ändert aber nichts an K1.
- `engine@v0.51.0/js/timers.go` (falls vorhanden) und `engine@v0.51.0/js/opfs.go`: Nicht im Volltext gelesen; deshalb ist R2 (Timer-Scheduler für die Engine) als Vorlage unter Vorbehalt formuliert.
- `suntoad/fetch/fetch.go` ab Zeile 151: Nicht gelesen; deshalb ist R5 als Prüfhinweis markiert.
- `kuhl/internal/nodejs/cipher.go`, `sign.go`, `scrypt.go`, `keyobj.go`, `jwk*.go` und der Rest von `kuhl/internal/nodejs/crypto.go` ab Zeile 201: Nur die Registrierung in `crypto.go:192-199` geprüft; die genaue Abdeckung von `webcrypto.subtle` (z. B. ob `getRandomValues` die 65536-Byte-Quota prüft) wurde nicht Zeile für Zeile verifiziert.
- `kuhl/internal/nodejs/js/bootstrap.js` und `kuhl/internal/nodejs/js/web-api.js` (Zeilen 70-1219: `Blob`, `FormData`, `Headers`, `Request`, `Response`, `Streams`): Nicht vollständig gelesen; dort könnten noch kleinere Abweichungen gegenüber `engine/js/net.go` (z. B. `Headers`-Iteratoren) liegen.
- `go test` wurde weisungsgemäß nicht ausgeführt; nur `go build ./...` im Projektordner wurde zur Stand-Verifikation geprüft.
