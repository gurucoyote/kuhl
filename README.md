# kuhl

Ein `node`-Lookalike, das JavaScript mit goja ausführt und die Node-APIs in Go
nachliefert, die ein Agent beim Start erwartet. Prototyp, Kandidat für akmesh.

Die Idee: ein Agent, der node-Code ausführt, bekommt einen Lauf, der sich wie
node verhält (argv, require, ENOENT, Promises, Exit-Codes), aber kein echtes
Node ist und keine Shell mitbringt. Genau das ist die Akmesh-Richtung: dem
Agenten ein Werkzeug geben, das er kennt, ohne ihm das System zu geben.
Zweiter Anwendungsfall ist API-Testen in der Art von Bruno, ohne dessen
vollständige Kompatibilität anzustreben.

## Name

Kuhl ist ein Seedrache Enneas aus der grünen Gruppe, "Knotenbinder und Wächter
des Ostens" (DrachenNamen.txt, Zeile 32; Kanon: Seelenbindungen und
Inkarnationen nennt Atilio↔Kuhl). Der Knoten trägt hier doppelt: er bindet
Fremdcode an Go, und das Wortspiel zu "cool" ist gewollt.

## Bauen und prüfen

    go build -o bin/kuhl ./cmd/kuhl
    go test ./...

Die Tests bauen das Binary selbst, führen es aus und prüfen Ausgabe, Fehlerstrom
und Exit-Code. Fünfzehn der Skripte laufen zusätzlich mit dem echten `node` auf
dieser Maschine; stdout und Exit-Code müssen gleich sein.

## Was es kann

Kommandozeile:

- `node script.js [args...]`
- `node -e "<code>"`, `node -p "<code>"`, `node --version`, `node --help`
- `node -` oder ohne Skript: liest das Programm von stdin
- `--` beendet die Optionsauswertung
- unbekannte Option: `node: bad option: --x`, Usage, Exit 9 (wie node)

Laufzeit:

- `process`: argv, argv0, execPath, env, cwd, chdir, exit, exitCode, version,
  versions, platform, arch, pid, ppid, nextTick, stdout, stderr, uptime, hrtime,
  memoryUsage
- `console`: log, info, debug, warn, error, dir, trace, assert, time, timeEnd;
  log nach stdout, warn/error nach stderr, eine Zeile je Aufruf
- Timers (`setTimeout`, `setInterval`, `setImmediate`, clear*), Promises und
  async/await über den Event-Loop von goja_nodejs
- `require`: CommonJS, relativ zur anfordernden Datei, node_modules-Suche nach
  oben, NODE_PATH, `package.json` main **und `exports`** (Bedingungsmap,
  Subpfade wie `pkg/sync`, Sternchen-Muster wie `./features/*`), `index.js`,
  `.json`; Zyklen sehen die halbfertigen exports wie in Node
- Module aus Go: `fs` (sync, Callback-Form für readdir/stat/lstat/readFile und
  `fs.promises`, dazu `createReadStream`/`createWriteStream`), `fs/promises`,
  `path`, `os`, `crypto` (sha1/256/512, md5, createHmac, randomBytes,
  randomUUID, timingSafeEqual, secret KeyObject), `buffer`, `url`, `process`,
  `console`, `string_decoder`, `tty`
- Kindprozesse nur auf Ansage: `require("child_process")` gibt es seit der
  Playwright-Arbeit, aber gestartet wird nur, was in der Kommandozeile steht
  (`--allow-process <name>`, wiederholbar). Keine Shell (`shell: true` wird
  abgelehnt), kein `exec`, kein `fork`; ohne Erlaubnis laedt das Modul und jeder
  Start scheitert mit `ERR_CHILD_PROCESS_BLOCKED`. Am Ende eines Laufs wird jedes
  Kind beendet. Die Ausgabe kommt waehrend des Laufs an (Live-Bruecke ueber
  `RunOnLoop`), nicht gesammelt am Ende.
- Browser über CDP: `browser.attach`/`browser.open`, dann goto, text, html,
  eval, click, fill, ax, screenshot - der Browser läuft, kuhl startet keinen
- Module als eingebettete JS-Quelle: `events` (EventEmitter mit on, once, off,
  emit, listenerCount, removeAllListeners, extendbar), `timers`, `assert` (ok,
  equal, strictEqual, deepEqual, throws, doesNotThrow, match, AssertionError),
  `stream` (Readable, Writable, Duplex, Transform, PassThrough, pipe mit
  pause/resume, pipeline, finished, Readable.from), `util` (inherits, format,
  inspect, promisify, types)

Fehlerform:

- fs-Fehler sind echte Error-Objekte mit `code`, `errno` (negativ), `syscall`
  und `path`, Meldung `ENOENT: no such file or directory, open '/x'`
- fehlendes Modul: `Cannot find module 'x'` mit `code: "MODULE_NOT_FOUND"`
- Paket ohne CommonJS-Einstieg: `Cannot require 'x': package 'x' only offers ES
  modules (no "require" in exports)` mit `code:
  "ERR_PACKAGE_PATH_NOT_EXPORTED"`. Der Code ist der von Node; die Meldung sagt,
  was zu tun ist, weil "Cannot find module" hier in die falsche Richtung zeigt.
  `TestESMOnlyPackageMessage` haelt beides fest, ein Paket mit `require`- und
  `import`-Eintrag laedt weiter normal.

## Wie oft fehlt eigentlich CommonJS? (2026-12-06 gemessen)

Zwei Zahlen, beide vom selben Tag, damit niemand raten muss:

- Stichprobe von 75 viel benutzten Paketen, jeweils die neueste Version:
  35 liefern CommonJS, 23 liefern beides (`require` und `import`), 17 nur ES
  Module (22,7 Prozent). Die 17 sind fast alle Werkzeuge und CLI-Pakete -
  chalk 6, ora 10, boxen 9, inquirer 14, execa 10, got 16, commander 15,
  @babel/core 8, mocha 12, chai 6, minimatch 11, nanoid 6, cookie 2,
  glob-parent 7, listr2 11, prompts 2.4.2, zod 4.
- Abhaengigkeiten eines echten Projekts (jsonwebtoken 9.0.3 plus fast-glob
  3.3.3, 30 Pakete mit allem, was sie ziehen): 0 nur-ESM, alle 30 CommonJS.

Der Unterschied ist der Punkt: was ein Projekt als Abhaengigkeit bekommt, ist
in der Regel aelter und CommonJS; ESM-only trifft man, wenn man die neueste
Hauptversion eines CLI- oder Werkzeugpakets direkt nimmt. Und diese neuesten
Versionen fordern fast alle Node ab 22, viele ab 22.12 oder hoeher - kuhl
meldet 22.11.0, sie waeren also auch aus diesem Grund nicht die erste Wahl.

## Erprobt mit echten npm-Paketen (2026-12-06)

Dreizehn Pakete aus der Registry installiert, mit unserem node geladen, dann
Funktionen aufgerufen und die Ausgabe mit echtem node verglichen:

- laufen, Ausgabe identisch: semver 7.8.6, js-yaml 5.5.0, glob 15.0.0 (zieht
  minimatch, path-scurry, lru-cache mit), lodash 4.18.1, dotenv 18.0.10,
  chalk 4.1.2, csv-parse/sync, crypto-js, chai 4.5, ajv, uuid 9
- mit dem stream-Modul dazu: jsonwebtoken 9.0.3 (HS256 signieren, prüfen,
  decode, Ablauf- und Signaturfehler) und fast-glob 3.3.3 (sync, Promise und
  stream-API), Ausgabe byte-gleich zu node; `TestStreamPackages` hält es fest
- tree-kill braucht `child_process`, das ist die gewollte Grenze
- ESM: cross-spawn 8.0.0 laedt nicht, `import`/`export` kennt der Lader nicht

Kernmodule, die dieser Stand beantwortet (aus dem Binary abgefragt, Testskript
`testdata/core_modules.js`): assert, buffer, console, crypto, events, fs,
fs/promises, http, https, net, tls, zlib, dns, constants, http2, module,
async_hooks, readline, child_process, os, path, path/posix, process, stream,
string_decoder, timers, tty, url, util.

Playwright: playwright-core laeuft unter kuhl. Ein Skript, das chromium.launch
aufruft, eine Seite oeffnet, auswertet und wieder schliesst, ist ein Test
(TestPlaywrightLaunchesChromium). Gemessen mit 1.49.1 ohne Vorlauf und mit 1.65.2 nach `kpm transpile` (async
generators, die goja nicht parst). Beide Wege sind Tests:
TestPlaywrightLaunchesChromium und TestPlaywright165LaunchesChromium; die Kette
der Stolpersteine steht in docs/async-generators.md. Fuer solche Kopien gibt es
`kpm transpile --src <paket> --out <ziel>`: es liest die Quelle nur, verlangt ein
neues oder leeres Ziel und schreibt das JavaScript auf es2017 herunter.

Davon sind net, tls, dns, constants und http2 Gestalten, keine
Umsetzungen: die Klassen und Namen, die eine gebuendelte Bibliothek beim Laden
liest, und jede Arbeit (Verbinden, Komprimieren, Aufloesen) wirft mit einem
Satz, der sagt, was fehlt. Sie existieren fuer playwright-core, das ohne sie
nicht laedt.

Auch der Installer von Playwright laeuft: `node_modules/.bin/playwright install chromium`
unter kuhl laedt das Archiv (169 MB), entpackt es und legt INSTALLATION_COMPLETE ab.
Der Weg dahin war laenger als erwartet, weil fast alles fehlte, was ein Download
braucht: die Antwort als Strom (pipe in eine Datei), ein Timeout, das Stille meint
und nicht Gesamtdauer, Datei-Deskriptoren (open/read/write/fstat in beiden Formen),
echtes zlib, url.parse und Buffer#copy - letzteres liess den Zip-Leser beim ersten
Eintrag mit Zeitstempel-Extrafeld wortlos stehen. Gestartet werden kann der so
geladene Browser hier nicht: die Builds sind glibc, dieser Host ist musl
("Error relocating ... __memcpy_chk: symbol not found"). Mit einem glibc-System
oder /usr/bin/chromium bleibt es beim Launch aus TestPlaywrightLaunchesChromium.


Es fehlen unter anderem: querystring, util/types, dgram, perf_hooks,
worker_threads, vm, v8, http2 als echtes Protokoll.
`http` und `https` sind inzwischen da: Status, Header, Text und Buffer,
Umleitungen werden wie in Node NICHT verfolgt, TLS wird geprüft.

Ein Bruno-förmiges Skript (HMAC-SHA256, HS256-JWT von Hand, drei
chai-Assertions) gibt bei beiden dieselben vier Zeilen aus, inklusive der
JWT-Signatur.

### Fehler, die diese Erprobung gefunden hat

- `os.platform`, `os.arch`, `os.type`, `os.endianness` waren Konstanten statt
  Funktionen; fast-glob brach daran. `TestOSShape` haelt es fest.
- `Buffer.prototype.slice` warf in goja_nodejs immer ("Calling the Buffer
  constructor with numeric argument"); auf `subarray` gelegt, wie Node es meint.
- `Buffer.compare`, `concat`, `byteLength`, `isBuffer`, `allocUnsafe` fehlten;
  csv-parse/sync brach beim Laden daran.
- `tty.isatty(1)` legte mit `os.NewFile` ein echtes Datei-Objekt um fd 1, dessen
  Finalizer die Beschreibung beim nächsten Garbage Collect schloss. Symptom war
  keine Meldung, sondern Stille: das Skript lief zu Ende, jede weitere Ausgabe
  verschwand (sichtbar erst mit chalk plus einem zweiten Paket). Jetzt werden
  nur noch `os.Stdin`/`Stdout`/`Stderr` befragt; `TestTTYDoesNotCloseStdout`
  laeuft mit `GOGC=1` und faellt ohne den Fix.

## API-Testen in der Art von Bruno

`kuhl run` führt eine Bruno-Sammlung direkt aus: die Ordnerstruktur mit
`.bru`-Dateien, `bruno.json`, `environments/`, die Skripte und die Tests.

    kuhl run ./meine-sammlung --env Local
    kuhl run ./meine-sammlung --env-var host=http://127.0.0.1:8080 --reporter json

Je Anfrage laufen die Stadien, die ein API-Test braucht: `script:pre-request`,
die Anfrage, `tests` und `script:post-response`. Variablen werden nach Brunos
Vorrang aufgelöst (Laufzeit vor Request vor Ordner vor Umgebung vor Sammlung),
`{{$timestamp}}`, `{{$randomInt}}`, `{{$guid}}`, `{{$processEnv NAME}}` und
`{{process.env.NAME}}` kommen dazu; eine unbekannte Variable bricht ab, statt
eine Lücke zu lassen. In den Skripten gibt es `req`, `res`, `bru`, `expect` und
`assert` aus dem eingebetteten chai (4.3.1, gepinnt) sowie `test(name, fn)`.
Ausgabe: eine Zeile je Anfrage, `pass`/`FAIL` je Test, am Ende die Summe;
Exit 0 nur, wenn alles grün ist.

Gelesen werden außerdem:

- `assert`-Blöcke, jede Zeile als Prüfung, mit denselben Chai-Mitteln wie `test`
- `body:multipartForm` mit Dateien als `@pfad` relativ zur .bru-Datei, und
  `require("form-data")` mit `req.setBody(form)` aus einem Skript
- `body:graphql` mit `body:graphql:vars`
- `bru.runner.setNextRequest`, `skipRequest`, `stopExecution`
- Cookies: ein Jar über den ganzen Lauf, damit Login und Folgerequest passen
- `--data datei.csv`: eine Zeile, ein Lauf, die Spalten sind Variablen

Ein Block, den kuhl nicht liest, wird mit Namen gemeldet; ein `assert`, den er
nicht prüfen kann, ist ein Fehler. Lieber laut als falsch grün.

Belegt durch `TestRealBrunoFileRuns` (unveränderte Dateien aus Brunos eigener
Test-Sammlung laufen gegen Stub-Server), `TestAssertsFromBrunosFile` (alle 28
Zeilen), `TestMultipartFromScript`, `TestSetNextRequestJumps`,
`TestCookiesTravel` mit Gegenprobe, `TestGraphQLSendsQueryAndVariables`,
`TestDataRunsPerRow`, `TestRunFailingTest`, `TestRunBailStops`,
`TestRunJSONReporter`, `TestStopExecutionSkips` und `TestRunCommandExitCodes`
(Exit 0, 1, 9).

`examples/api-runner.js` bleibt daneben: derselbe Ablauf mit einer
JSON-Spezifikation, für den Fall, dass keine .bru-Dateien vorliegen.

    kuhl examples/api-runner.js examples/api-demo.json

Spezifikation als JSON: `vars` (auch alle Umgebungsvariablen) und `requests`
mit `name`, `method`, `url`, `headers`, `body`, `preRequest`, `tests`,
`postResponse`. Variablen stehen als `{{NAME}}` in url, Headern und Body.
In den Skripten gibt es `req`, `res` (status, headers, text, json()), `vars`,
`expect(x).toBe/toEqual/toContain/toMatch/toBeTruthy`, `log()` und
`sign(method, path, body)` (HMAC-SHA256, Schlüssel aus vars.secret).

Belegt durch `TestAPIRunner`: ein Server prüft die Signatur jeder Anfrage, der
preRequest-Haken signiert, der test-Haken prüft Status und JSON, postResponse
liest Werte zurück. Ausgabe "2 von 2 bestanden", Exit 0; ein absichtlich
falscher Test ergibt "[FAIL] kaputt: expect: expected 500, got 200" und Exit 1.

## Browser ohne Kindprozess

Ein Skript kann eine Seite bedienen, ohne dass kuhl je einen Prozess startet:
der Browser muss mit `--remote-debugging-port` laufen, kuhl hängt sich an und
spricht CDP über den Socket.

    chromium --headless=new --remote-debugging-port=9222 about:blank &
    kuhl examples/browser-demo.js

    const page = browser.attach("http://127.0.0.1:9222", {width: 1200, height: 900});
    page.goto("https://example.com");
    page.title(); page.url(); page.text(); page.html();
    page.eval("document.querySelectorAll('h1').length");
    page.click("#submit"); page.fill("#name", "knoten");
    page.ax();            // Zugänglichkeitsbaum, Rolle und Name je Knoten
    page.screenshot("seite.png");
    page.close();

`attach` nimmt die erste offene Seite, `attach(endpoint, {target: id})` eine
bestimmte, `open` legt einen neuen Tab an. Geschlossen wird beim `close` nur
die Verbindung, nicht der Tab eines Menschen.

Belegt durch `TestBrowserAgainstRealChromium`: der Test startet selbst ein
Chromium (headless), serviert eine Seite, und das Skript hängt sich an, liest
Titel und Text, klickt einen Knopf, füllt ein Feld, prüft den
Zugänglichkeitsbaum und schreibt ein PNG.

### Herkunft und Rückweg nach suntoad

`internal/browser/cdp` ist von `suntoad/internal/render/cdp` abgeleitet
(ws.go und client.go wörtlich, gleicher Autor, MIT). Die Trennung ist Absicht:

- `ws.go` und `client.go` sind frei von suntoad und von kuhl. Ein Fix dort gilt
  für beide und kann unverändert zurückwandern.
- `page.go` ist der kuhl-Teil: Selektoren und JSON statt Terminal-Zeilen. Der
  Rückweg ist ein Satz pro Funktion, kein Umbau.
- Was suntoad hat und hier fehlt: Zeilen aus dem DOM oder dem Baum, Refs,
  Tabellen, Formulare, Relayout. Wer das braucht, nimmt suntoads Seite, nicht
  diese.

Kein gemeinsames Modul: kuhl soll suntoads Abhängigkeiten (tcell, pdfkit) nicht
mitziehen, suntoad nicht von kuhl abhängen. Stattdessen Code-Kopie mit Wächter:

- `internal/browser/cdp/COPIES.txt` hält den sha256 jeder Kopie
- `scripts/cdp-sync.sh check|pull|push [repo]` vergleicht oder kopiert und
  schreibt beide COPIES.txt neu; dasselbe Skript liegt in suntoad
- `TestCopiesAreMarked` fällt in beiden Repos, wenn eine Kopie ohne Gegenkopie
  geändert wurde (Drift-Probe gefahren: Test fällt, Skript bringt beide zurück)

### Andere Engines

Chromium spricht CDP so, wie dieser Code es annimmt. Firefox (Juggler) und
WebKit (Inspector über die Pipe) brauchen andere Endpunkte und teils andere
Feldtypen; gemessen sind dort zum Beispiel executionContextId als
Zeichenkette, frameId als Pflichtfeld und ein Pipe-Rahmen mit Nullbyte. Für kuhl heißt das: ein Endpunkt, ein Protokoll, und die
Engine-Unterschiede gehören vor den Aufruf, nicht in dieses Paket.

## kpm: Pakete aus der Registry in node_modules (2026-12-06)

`kpm` ist das Installations- und Bauwerkzeug zu kuhl - ein eigenes Binary,
damit die Runtime schlank bleibt. Es startet keinen Prozess, führt keine
Lifecycle-Skripte aus (`preinstall`, `postinstall`) und ruft kein npm.

    kpm install            # node_modules aus kuhl.lock; ohne Lock: aus package.json
    kpm ci                 # wie install, aber das Lock muss existieren
    kpm add ms@2.1.3       # auflösen, ins Lock schreiben, installieren
    kpm verify             # Baum gegen Lock prüfen, ohne Netz
    kpm list               # name@version aus dem Lock
    kpm build --src src    # TypeScript und ES-Module nach CommonJS
    kpm build --esm-compat # ESM-only-Pakete in node_modules requirebar machen

Optionen: `--dir` (Projekt), `--registry` (Standard
`https://registry.npmjs.org`), `--store` (Standard `~/.cache/kuhl/kpm-store`,
über `KPM_STORE` überschreibbar).

Das Lock `kuhl.lock` (`lockfileVersion 1`) hält je Paket Version, Tarball-URL,
sha512-Integrität und die Abhängigkeiten. `install` braucht nur dieses Lock:
liegt das Tarball im Store, läuft die Installation ohne Netz.

Der Store hält jede Version genau einmal, benannt nach ihrem sha512, und
`node_modules` bekommt harte Links dorthin. Zwei Projekte mit derselben Version
teilen also die Bytes; die Store-Dateien sind schreibgeschützt, damit ein
Projekt die Kopie der anderen nicht verändert. Was umgebaut werden muss
(`--esm-compat`), wird vorher kopiert, nie im Store geschrieben.

Was geprüft wird, bevor etwas auf die Platte kommt:

- sha512 gegen den Wert aus der Registry; ein abweichendes Tarball endet mit
  "checksum mismatch" und hinterlässt nichts
- nur die erlaubte Host (die Registry, sonst nichts): ein Lock kann den
  Download nicht auf einen fremden Server umlenken
- kein Pfad mit `..`, kein absoluter Pfad, keine Links im Tarball, Grenzen für
  Dateizahl und Größe

Grenzen von `build`: Typen werden gelöscht, nicht geprüft; keine `.d.ts`;
`--esm-compat` bündelt das Paket mit esbuild zu einer CommonJS-Datei und hängt
dem `package.json` in `node_modules` eine `require`-Bedingung an. Ein Paket mit
Top-Level-`await` oder einem dynamischen `require` bleibt unkonvertiert und
wird namentlich gemeldet, nicht still kaputt gemacht.

Gemessen (2026-12-06): `ms@2.1.3` und `debug@4.3.7` installieren, `require`
lädt beide; zwei Projekte teilen dieselbe Inode; `chalk@5.4.1` (ESM-only) läuft
nach `--esm-compat` unter kuhl und node mit gleicher Ausgabe; eine
TypeScript-Datei mit `enum` und `interface` läuft nach `build` unter beiden
gleich. Größen: kpm 11,1 MB (11.120.905 Bytes) gestrippt, kuhl 15,7 MB
(15.712.521 Bytes) gestrippt.

## Warum kein child_process

Ein Skript kann hier nichts starten, und das ist Absicht, nicht Mangel:

- goja ist eine reine JavaScript-Maschine ohne Prozessbegriff. Es gibt keinen
  Fork, kein exec, keine Dateideskriptoren für den Kindprozess. "child_process"
  ist kein fehlendes Modul, das man nachschreiben könnte wie fs; es braucht
  einen Host, der Prozesse startet.
- Der Host ist kuhl, und der hat keine Prozess-Schicht: kein os/exec, kein
  Shell-Zugriff. Genau das ist der Sinn in akmesh - ein Skript bekommt ein
  Werkzeug, aber nicht das System.
- Folgen: alles, was einen Helferprozess braucht, fehlt nicht aus Versehen.
  Playwright ist das klare Beispiel: `require("playwright-core")` bricht schon
  beim Laden mit `Cannot find module 'child_process'`; die Zeile steht in
  `server/registry/browserFetcher.js`, also im Modul, das Browser-Downloads
  verwaltet, nicht erst im Start. Danach fehlen der Reihe nach net, tls, zlib,
  dns, constants, das globale performance, http2 und `http.Agent` als Klasse.
  Gemessen und mit Stellen belegt in `docs/child-process-und-playwright.md`.

Wege herum, in der Reihenfolge, in der sie tragen:

1. Die Arbeit im Host tun, nicht im Skript. kuhl reicht eine Go-Funktion ins
   JS; http ist so gebaut. Für einen Browser heißt das: CDP sprechen, also
   WebSocket plus JSON, was kein Kindprozess braucht. chen und roderik machen
   das bereits in Go.
2. Ein eigenes, enges Werkzeug statt child_process: eine Funktion
   `browser.*` oder `system.spawn(cmd, args)` mit fester Liste erlaubter
   Programme, die der Host prüft. Ein solches Loch ist eine Policy-Entscheidung
   und gehört zu akmesh, nicht in den Shim.
3. Playwright-Skripte unverändert laufen lassen: es geht, ist aber ein eigener
   Bau. Gemessen (docs/child-process-und-playwright.md): der Start von Chromium
   läuft über Pipes, braucht also kein net und kein ws - aber child_process,
   readline, `process.on`/`kill` und die Lade-Gestalt von net/tls/zlib/dns/
   constants/http2. worker_threads wird nicht gebraucht. Die Voraussetzung ist
   eine Live-Brücke (Goroutine -> Loop), die kuhl heute nicht hat. Schichten,
   Reihenfolge und Abnahmekriterien: `docs/playwright-kompat-schicht.md`.

## Was absichtlich fehlt

- `child_process`: kein Shell-Zugriff, das ist der Punkt des Ganzen. Am
  2026-12-07 entschieden, dass dieses Feld für eine
  Playwright-Kompatibilitätsschicht geöffnet wird, aber nur per Opt-in mit
  Programmliste und ohne Shell; Entwurf in
  `docs/playwright-kompat-schicht.md`, gebaut ist davon noch nichts.
- Netz: kein `net`, `dgram`, kein eigener Server; `http`/`https` gibt es nur
  als Client
- `worker_threads`, `cluster`, `vm`, Inspector/Debugger
- ESM (`import`), native addons; npm-CLI (dafür kpm, siehe oben), Lifecycle-Skripte
- `openSync`/`readSync`/`writeSync` (Streams lesen über `readFileSync`)

Wer eines davon braucht, braucht echtes Node. Der Prototyp beantwortet die
Frage, wie weit der Shim-Weg für Agenten-Skripte trägt, nicht die Frage nach
einem Node-Ersatz.

Nicht gebaut, aber auch nicht ausgeschlossen (fehlt aus Zeit, nicht aus
Politik): querystring, util/types, zlib, readline, `stream/promises`.

## Plattformen und CI

![ci](https://github.com/gurucoyote/kuhl/actions/workflows/ci.yml/badge.svg)

Jeder Push auf `master` und jeder Pull Request baut und testet auf
`ubuntu-latest`, `macos-latest` und `windows-latest`; ein vierter Job prüft
gofmt, `go vet`, `go mod tidy`, staticcheck und govulncheck. Der Stand vom
6. Dezember 2026: alle vier grün.

Was plattformabhängig ist und deshalb eine eigene Datei hat:

- `path`: auf Windows die win32-Fassung (Backslash, Laufwerke, `;` als
  Trennzeichen), sonst POSIX. `path/posix` und `path.posix` bleiben überall
  POSIX. `path.win32` gibt es nur auf Windows - dort ist es dasselbe Modul.
- `os.EOL` ist `\r\n` auf Windows, `os.devNull` kommt von der Plattform
  (`\.\nul` bzw. `/dev/null`), `totalmem`/`freemem` nutzen
  `/proc/meminfo`, `sysctl` oder `GlobalMemoryStatusEx`.
- Fehlernummern: Windows meldet Socket-Fehler als WSA-Codes; `ECONNREFUSED`
  und Verwandte werden deshalb aus den Windows-Nummern übersetzt.

Zwei Prüfungen überspringen sich selbst, mit Grund im Testlauf:

- der Chromium-Test, wenn das Chromium des Runners nicht startet (Ubuntu
  liefert ein Snap, das kein Profil außerhalb seiner Sandbox schreiben darf)
- `fs_error.js` auf Windows: das Skript nennt einen POSIX-Pfad und prüft die
  Zahl -2, Windows antwortet mit Laufwerksbuchstaben und -4058

## Gemessene Abweichungen (2026-12-06)

- `stream` liefert die Ereignisse auf `process.nextTick`, die Daten entstehen
  synchron. `pipe` pausiert bei `write() === false` und läuft beim `drain`
  weiter, echte Gegendruck-Messung gibt es aber nicht: die Quelle ist immer
  schon fertig gelesen. `createReadStream` liest die Datei als Ganzes und
  schiebt sie in Stücken der `highWaterMark` heraus (Standard 64 KiB, wie die
  Stückelung von Node). `createWriteStream` schreibt beim `write` sofort.
- `crypto` kennt nur symmetrische Schlüssel (KeyObject mit `type: "secret"`);
  PEM-Schlüssel werden erkannt, aber `createSign`/`createVerify` fehlen, also
  laufen RS256/ES256-Tokens nicht, HS256 schon.
- `fs.promises` rechnet synchron und stellt das Ergebnis in einen 1-ms-Timer.
  Dadurch gewinnt ein `setTimeout(fn, 0)` gegen ein `await readFile` wie in
  Node, ohne dass hier echte asynchrone I/O läuft.
- `node -p` druckt Objekte als JSON; Node druckt `util.inspect`, also `{ a: 1 }`.
- `console.log` druckt Objekte als JSON mit zwei Leerzeichen Einrückung und
  doppelten Anführungszeichen; Node nutzt einfache und eigene Regeln.
- Stacktraces im goja-Format (`at f (datei:zeile:spalte)`), kein Source-Mapping.
  Die Zeilennummer stimmt, weil das Modul ohne Zeilenversatz geklammert wird.
- `process.version` behauptet `v22.11.0`. Das ist Absicht: Pakete wählen danach
  ihren Codepfad. Die Wahrheit steht in `process.versions.akmesh`.
- Kein REPL: ohne Skript und mit Terminal am stdin kommt eine Meldung plus
  Usage, Exit 9.
- `assert` und `events` sind nachgebaut, nicht Node-Kopien: `assert` vergleicht
  tief strukturell und druckt keine Node-Diffs, `events` kennt keine
  Symbol-Eventnamen. `tty.isatty` antwortet für Deskriptoren über 2 mit false.
- `StringDecoder` dekodiert wie Node alles ausser base64; für base64 kommt der
  leere String, genau wie dort.
- `http`/`https`: der Austausch passiert in `end()`, also kommen 'response',
  'data' und 'end' synchron. Wer die Ereignisse abwartet, sieht dieselben Werte;
  wer die Laufzeit des Ereignisrings misst, merkt den Unterschied. Kein
  `createServer`, kein Agent mit keep-alive, keine Pipelining-Option. Der Text
  einer Netzwerkfehlermeldung ist eigener Wortlaut, der Code (ECONNREFUSED,
  ENOTFOUND, ETIMEDOUT) stimmt mit Node.
- `Intl` fehlt in goja ganz. Pakete, die `localeCompare` oder
  `Intl.Collator` sortieren, bekommen einen Fehler statt einer falschen
  Reihenfolge.

## Zahlen

- Binary: 21,9 MB (21.882.524 Bytes) ungestrippt, 15,7 MB (15.692.041 Bytes)
  mit `-s -w`, statisch gelinkt, CGO aus.
- Start: 4,7 ms je Lauf gegen 36,8 ms bei node (je 20 Läufe, `node -e ''`,
  Median, Python-Zeitmessung, gleiche Maschine zur gleichen Zeit).
- Tests: 27 Testfunktionen, 16 Skripte davon zusätzlich gegen echtes node,
  dazu ein Lauf gegen ein echtes Chromium und einer gegen jsonwebtoken und
  fast-glob aus dem npm-Cache.
- HTTP: ein echter Austausch gegen einen lokalen Testserver (GET, POST mit
  JSON, Umleitung, ECONNREFUSED) ergibt bei kuhl und node dieselben Zeilen.

## Aufbau

- `cmd/kuhl/main.go`: Kommandozeile (Befehlsname kuhl, Fehlerpräfix `kuhl:`)
- `internal/nodejs/runtime.go`: Lauf, Globals, Fehlerausgabe, Exit-Code
- `internal/nodejs/modules.go`: eigener CommonJS-Lader (relativ zur Datei)
- `internal/nodejs/exports.go`: `package.json` `exports` mit Bedingungen,
  Subpfaden und Sternchen-Mustern
- `internal/nodejs/fs.go`, `path.go`, `osmod.go`, `crypto.go`, `tty.go`,
  `string_decoder.go`: die Module aus Go
- `internal/nodejs/jsmodules/events.js`, `timers.js`, `assert.js`,
  `stream.js`, `util.js`: Module als eingebettete JS-Quelle
- `internal/nodejs/process.go`, `console.go`, `js/console.js`, `js/bootstrap.js`:
  Globals und die Reparaturen an fehlenden Buffer-Methoden
- `internal/nodejs/node_test.go` + `testdata/`: die Prüfungen
- `kpm/`: Lock, Auflösung, Registry, Store, Tarball, Build;
  `cmd/kpm/main.go` ist die Kommandozeile dazu

## Warum kein goja_nodejs-require

Der Lader von goja_nodejs bestimmt den Basispfad aus dem Aufruf-Stack. Jede
Hülle dazwischen (und sei es ein JS-Wrapper für bessere Fehlermeldungen)
verschiebt ihn, und relatives `require` löst dann gegen das Arbeitsverzeichnis
auf. `modules.go` hält den Basispfad stattdessen im Lader. Der Test
`TestRequireIsRelativeToTheModule` hält den Fehler fest.

## Als Paket einbinden

Das Modul heißt `github.com/gurucoyote/kuhl` (kein Remote: lokal per `replace`
oder `vendor`). Ein Host bindet es über zwei Funktionen ein, ohne je
`os.Exit`:

    import "github.com/gurucoyote/kuhl"

    // ganze Kommandozeile, wie das Binary sie kennt
    code := kuhl.Command(args, stdin, stdout, stderr, "kuhl")

    // oder direkt ein Skript ausführen
    code := kuhl.Run(kuhl.Options{
        Source:      src,
        Filename:    "[eval]",
        Argv:        []string{"kuhl", "script.js", "arg"},
        NodeVersion: kuhl.DefaultNodeVersion,
        ToolVersion: kuhl.ToolVersion,
        Stdin:       stdin,  // nil = os.Stdin
        Stdout:      stdout, // nil = os.Stdout
        Stderr:      stderr, // nil = os.Stderr
    })

`process.exit()` beendet den Lauf, nicht den Prozess; der Code kommt als
Rückgabe. Die Ströme aus `Options` sind die, die das Skript als
`process.stdout`, `process.stderr`, `process.stdin` und über `require("tty")`
sieht - ein Host, der seine eigenen Dateien durchreicht, bekommt die Ausgabe
dort und nicht auf seinem eigenen Standardausgang.

`TestRunUsesTheGivenStreams`, `TestRunReturnsExitCode`,
`TestRunTwiceInOneProcess` und `TestCommandReadsStdin` halten das fest.

## Als node ansprechen

Das Kommando heißt kuhl, und der Name steht auch in der Hilfe und im
Fehlerpräfix. Für ein Harness, das `node` sucht, ist der Alias eine Zeile auf
dessen Seite - der Name in `argv[0]` ändert nichts am Verhalten:

    # im Image, für Programme, die node über PATH suchen
    printf '#!/bin/sh\nexec kuhl "$@"\n' > /usr/local/bin/node
    chmod +x /usr/local/bin/node

    # oder interaktiv
    alias node=kuhl

`process.version` meldet weiter v22.11.0, `require`, `process.exit` und die
Exit-Codes sind identisch. Ein eigener Tabelleneintrag `node` wäre in einem
Multicall-Binary kein Alias, sondern ein zweiter Befehl mit eigener Hilfe.

## Umzug nach akmesh

- Modul als Abhängigkeit: `require github.com/gurucoyote/kuhl` plus
  `replace github.com/gurucoyote/kuhl => ../kuhl`, oder `go mod vendor`.
  Der Build von akmesh läuft über makebb mit eigenem `go.work`; dort muss kuhl
  als drittes Modul stehen, sonst findet der generierte Baum die Pakete nicht.
- Kommando heißt `kuhl`, Eintrag in der Kommandotabelle, `cmd/kuhl` (drei
  Zeilen: `os.Exit(kuhl.Command(...))`), `scripts/cmds.txt`, Hilfe-Text,
  Gruppe in `cmdlist`.
- Policy: `AKMESH_POLICY` setzt Landlock vor den Prozess; die fs-Aufrufe hier
  prüfen nichts selbst, sie laufen dann durch die Kernel-Regel.
- Ohne `child_process` gibt es keinen Weg von Skript zu Shell - die Grenze
  bleibt die des Binaries.
## Lizenz

kuhl steht unter BSD 3-Clause (siehe `LICENSE`). Die Module, die im Binary
landen, sind MIT, BSD und Apache-2.0; die Liste mit Version und Copyright-Zeile
steht in `THIRD_PARTY_NOTICES.md`, die Kurzfassung in `NOTICE`.

Wer kuhl einbettet, gibt die Lizenzhinweise des Binaries weiter - `NOTICE` und
`THIRD_PARTY_NOTICES.md` gehören dann mit in die Auslieferung.
