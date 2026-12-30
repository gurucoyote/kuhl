# kuhl

Ein `node`-Lookalike, das JavaScript mit goja ausführt und die Node-APIs in Go
nachliefert, die ein Agent beim Start erwartet. Prototyp, Kandidat für akmesh.

Aktuelle Version: 0.8.0 (`kuhl -V` meldet `kuhl v0.8.0`). `kuhl -v` meldet
weiter `v22.11.0`: das ist `process.version`, die Angabe, an der Pakete ihren
Codepfad wählen; die eigene Version steht in `process.versions.kuhl`.

Ziel ist die Fläche der aktiven LTS-Linie, also Node 26 (v26.15.0, Codename
Lithium, LTS seit 28.10.2026). `process.version` bleibt trotzdem bei 22.11.0,
solange die Fläche nicht da ist: Pakete wählen an dieser Zahl ihren Codepfad,
und eine Zahl ohne die zugehörige Fläche schickt sie in Zweige, die hier
scheitern. Was fehlt, misst `TestModuleSurfaceAgainstNode` bei jedem Lauf gegen
die Liste der Ziel-Linie; der Stand steht in `docs/node-26-ziele.md`.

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

Die Version steht als Variable im Programm und wird beim Bauen gestempelt, wie
in akmesh:

    go build -trimpath -ldflags "-s -w -X github.com/gurucoyote/kuhl/internal/nodejs.ToolVersion=0.8.0" -o bin/kuhl ./cmd/kuhl

ohne Stempel meldet der Bau `kuhl v0.8.0`, den Stand im Quelltext.

Die Tests bauen das Binary selbst, führen es aus und prüfen Ausgabe, Fehlerstrom
und Exit-Code. Fünfzehn der Skripte laufen zusätzlich mit dem echten `node` auf
dieser Maschine; stdout und Exit-Code müssen gleich sein.

## Was es kann

Kommandozeile:

- `node script.js [args...]`
- `node -e "<code>"`, `node -p "<code>"`, `node --version`, `node --help`
- `kuhl -V` / `--kuhl-version`: die eigene Version (`kuhl v0.8.0`)
- `node -` oder ohne Skript: liest das Programm von stdin
- `--` beendet die Optionsauswertung
- unbekannte Option: `node: bad option: --x`, Usage, Exit 9 (wie node)

Laufzeit:

- `process`: argv, argv0, execPath, env, cwd, chdir, exit, exitCode, version,
  versions, platform, arch, pid, ppid, nextTick, stdout, stderr, uptime, hrtime,
  memoryUsage
- `console`: log, info, debug, warn, error, dir, trace, assert, time, timeEnd;
  log nach stdout, warn/error nach stderr, eine Zeile je Aufruf
- Timers (`setTimeout`, `setInterval`, `setImmediate`, clear*) mit
  `ref`/`unref`/`hasRef`/`refresh`, gleiche Fälligkeit in Anlagereihenfolge,
  Promises und async/await über den Event-Loop von goja_nodejs
- `process.on("exit")` auch nach `process.exit` aus einem Timer, nach einem
  Fehler und einer unbehandelten Ablehnung; `beforeExit`, wenn der Loop leer
  läuft. `process.on("uncaughtException")` fängt einen Wurf aus dem Skript,
  einem Timer oder einem Listener und eine unbehandelte Ablehnung (Herkunft
  `unhandledRejection`); wirft der Handler selbst, endet der Lauf mit 7 wie in
  node. `once`, `off` mit Listener-Identität, `emit`, `listenerCount` und
  `listeners` sind da. `Options.Timeout` beendet auch einen Lauf, der nur wartet (Server,
  Anfrage, langer Timer); dann laufen keine `exit`-Handler. Server und
  Sockets (`http`, `net`, `dgram`), die ein Skript offen lässt, schließen mit
  seinem Lauf.
- `require`: CommonJS, relativ zur anfordernden Datei, node_modules-Suche nach
  oben, NODE_PATH, `package.json` main **und `exports`** (Bedingungen
  in der Reihenfolge des Manifests, Subpfade wie `pkg/sync`, Sternchen-Muster,
  `null` als Sperre), `imports` (`#name`), das Paket unter seinem eigenen Namen;
  die Bedingung `node-addons` gilt nie, weil kuhl keine Addons lädt; `index.js`,
  `.json`; Zyklen sehen die halbfertigen exports wie in Node. Eine CJS-Datei,
  die goja nicht parst (etwa `async function*`), wird beim Laden einmalig im
  Speicher mit esbuild auf ES2017 heruntertransformiert; Dateien auf Platte
  bleiben unverändert, `kpm transpile` bleibt der Vorlauf-Weg.
- Module aus Go: `fs` (sync, Callback-Form für readdir/stat/lstat/readFile und
  `fs.promises`, dazu `createReadStream`/`createWriteStream`), `fs/promises`,
  `path`, `os`, `crypto` (sha1/256/512, md5, createHmac, randomBytes,
  randomFillSync/randomFill, randomUUID, timingSafeEqual, secret KeyObject, createCipheriv/createDecipheriv
  für aes-128/192/256-gcm, publicEncrypt/privateDecrypt mit RSA-Schlüsseln in
  PEM, PKCS#1 v1.5 und OAEP, scrypt/scryptSync (RFC 7914 ohne x/crypto;
  scrypt, pbkdf2 und hkdf rechnen in der Callback-Form neben dem Loop), createSign/createVerify und sign/verify mit
  RSA (PKCS#1 v1.5, PSS), ECDSA (DER, ieee-p1363) und Ed25519 in PEM oder als
  KeyObject (auch als JWK hinein und hinaus), `generateKeyPair`/`generateKeyPairSync`
  für RSA, RSA-PSS, EC, Ed25519 und X25519 (KeyObject oder
  `privateKeyEncoding`/`publicKeyEncoding` in pkcs8, pkcs1, sec1, spki, pem
  oder der), `generateKey`/`generateKeySync` für hmac und aes, `constants`,
  `webcrypto` mit `subtle`: digest
  (SHA-1/256/384/512 und SHA-3), HMAC, AES-GCM, AES-CBC, AES-CTR, AES-KW,
  ECDSA und ECDH auf P-256/P-384/P-521, RSA-OAEP, RSA-PSS, Ed25519, PBKDF2,
  HKDF, importKey/exportKey in raw, jwk, pkcs8 und spki, wrapKey/unwrapKey,
  generateKey für AES, HMAC, ECDSA, ECDH, Ed25519 und RSA), `buffer`, `url`,
  `process`,
  `console`, `string_decoder`, `tty`, `dns` (lookup mit all/family, resolve for
  A, AAAA, CNAME, NS, MX, TXT, SRV, PTR, reverse, lookupService, getServers und
  setServers, promises), `dgram` (createSocket, bind, send, connect mit
  gemerktem Gegenueber, der Empfang als message mit Buffer und rinfo)
- Kindprozesse nur auf Ansage: `require("child_process")` gibt es seit der
  Playwright-Arbeit, aber gestartet wird nur, was in der Kommandozeile steht
  (`--allow-process <name>`, wiederholbar). Keine Shell (`shell: true` wird
  abgelehnt), kein `exec`; ohne Erlaubnis laedt das Modul und jeder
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
  decode, Ablauf- und Signaturfehler; RS256, PS256 und ES256 von Hand gegen
  node 22 geprüft) und fast-glob 3.3.3 (sync, Promise und
  stream-API), Ausgabe byte-gleich zu node; `TestStreamPackages` hält es fest
- tree-kill braucht `child_process`, das ist die gewollte Grenze

Kernmodule, die dieser Stand beantwortet (aus dem Binary abgefragt, Testskript
`testdata/core_modules.js`): assert, assert/strict, buffer, console, crypto,
events, fs, fs/promises, http, https, net, tls, zlib, dns, constants, http2,
module, async_hooks, readline, readline/promises, child_process, os, path,
path/posix, path/win32, process, punycode, stream, string_decoder, sys, timers,
timers/promises, tty, url, util, util/types, dns/promises, querystring,
diagnostics_channel, stream/consumers, stream/web, sqlite und test (beide nur
als `node:sqlite`/`node:test`, wie in node). kuhls eigene Module (chai,
form-data, browser, websocket, goutil, eventloop) gibt es nur ohne Präfix, und
`process.getBuiltinModule`/`module.isBuiltin` kennen sie nicht.

path/win32 ist nicht der Host: es antwortet auf jeder Plattform mit
Backslashes, Laufwerken und ";" als Listen-Trenner, wie node es tut; path,
path/win32 und path/posix zeigen aufeinander (path.posix.win32 === path.win32).
assert/strict ist dasselbe Objekt wie assert.strict, sys dasselbe wie util.
timers/promises haengt an denselben Zeitgebern (Abbruch ueber AbortSignal,
setInterval als async iterator, scheduler.wait/yield), readline/promises ist
readline mit question() als Promise; process.stdin ist dafuer ein
stream.Readable ueber fd 0 (pipe, setEncoding, for await) und haelt den Prozess
offen, solange gelesen wird; pausiert haelt er die Pipe an, statt zu puffern.
Ein pausierter Strom fuellt seinen Puffer bis `highWaterMark` vor
(`maybeReadMore`, wie node): nach einem `read()` fragt `_read` so lange weiter,
bis der Puffer voll ist, statt erst bei leerem Puffer. Die Vorgaben sind die von
node (65536 Byte, im objectMode 16), `readableHighWaterMark` und
`writableHighWaterMark` stehen auf Readable, Writable und Duplex, und `read(0)`
antwortet `null`, nicht einen leeren Buffer. Beleg:
`testdata/stream_readahead.js` im node-Vergleich.
Alle Laeufe an derselben stdin-Datei teilen sich einen Leser (`stdin_read.go`):
er liest nur, wenn ein Lauf einen Chunk verlangt, und haelt einen Chunk, den
kein Lauf mehr will, fuer den naechsten zurueck. Endet ein Lauf, waehrend Read
noch blockiert, bleibt dieser eine Read stehen - auf einem blockierenden
Deskriptor (Shell-Pipe, Datei, Konsole) kann ihn nichts unterbrechen, ohne das
stdin des Hosts zu veraendern - und seine Bytes gehen an den naechsten Lauf
statt verloren. Keine Lesefrist, kein Polling, auch nicht unter Windows.

Readable ist async-iterierbar: `for await (const chunk of strom)` laeuft, und
wer die Schleife frueh verlaesst, zerstoert den Strom wie in node.

Playwright: playwright-core laeuft unter kuhl. Ein Skript, das chromium.launch
aufruft, eine Seite oeffnet, auswertet und wieder schliesst, ist ein Test
(TestPlaywrightLaunchesChromium). Gemessen mit 1.49.1 ohne Vorlauf und mit 1.65.2 nach `kpm transpile` (async
generators, die goja nicht parst). Beide Wege sind Tests:
TestPlaywrightLaunchesChromium und TestPlaywright165LaunchesChromium; die Kette
der Stolpersteine steht in docs/async-generators.md. Fuer solche Kopien gibt es
`kpm transpile --src <paket> --out <ziel>`: es liest die Quelle nur, verlangt ein
neues oder leeres Ziel und schreibt das JavaScript auf es2017 herunter.

Wer wissen will, ob ein Paket unter kuhl laedt, prueft die transpilierte Kopie,
nicht das Rohpaket: das Original bleibt absichtlich unparsbar, weil goja
`async function*` nicht kennt. Ein `require` auf das unveraenderte Paket endet
mit "Async generators are not supported yet" und sagt nichts ueber kuhl aus.

Davon ist constants eine Gestalt, keine Umsetzung: die Namen, die eine
gebuendelte Bibliothek beim Laden liest, und jede Arbeit wirft mit einem Satz,
der sagt, was fehlt. Es existiert fuer playwright-core, das ohne es nicht laedt.
net, tls, dns, dgram und http2 koennen mehr: sie hoeren zu, waehlen, loesen auf,
schicken Datagramme und sprechen HTTP/2 (siehe unten).

Auch der Installer von Playwright laeuft, und zwar der von `playwright-core`
(das Paket `playwright` bricht unter kuhl an `require.resolve` ab). kpm legt kein
`node_modules/.bin` an, der Aufruf nennt das CLI deshalb direkt, und
`--allow-process` ist Pflicht, weil Playwright den Download in einem
Kindprozess fährt:

    kuhl --allow-process "*" node_modules/playwright-core/cli.js install chromium

Das lädt das Archiv (169 MB), entpackt es und legt INSTALLATION_COMPLETE ab.
Der Weg dahin war laenger als erwartet, weil fast alles fehlte, was ein Download
braucht: die Antwort als Strom (pipe in eine Datei), ein Timeout, das Stille meint
und nicht Gesamtdauer, Datei-Deskriptoren (open/read/write/fstat in beiden Formen),
echtes zlib, url.parse und Buffer#copy - letzteres liess den Zip-Leser beim ersten
Eintrag mit Zeitstempel-Extrafeld wortlos stehen. Gestartet werden kann der so
geladene Browser hier nicht: die Builds sind glibc, dieser Host ist musl
("Error relocating ... __memcpy_chk: symbol not found"). Mit einem glibc-System
oder /usr/bin/chromium bleibt es beim Launch aus TestPlaywrightLaunchesChromium.
Welche Fassung welche Browser in welcher Revision lädt und wo die Pakete liegen,
steht in `docs/playwright-install.md`.


Es fehlen unter anderem: os/constants; worker_threads ohne echte Threads,
vm ohne eigenen Kontext, perf_hooks nur mit `performance`.
`http` und `https` sind inzwischen da: Status, Header, Text und Buffer,
Umleitungen werden wie in Node NICHT verfolgt, TLS wird geprüft. Der
TLS-ClientHello ist der von Chrome (go-browserhttp/utls, wie in suntoads
Engine), nicht Gos Standard-TLS; der User-Agent bleibt node-förmig.

WebAssembly ist als Global vorhanden (wazero, pure Go): compile, instantiate,
validate, compileStreaming/instantiateStreaming, Module/Instance/Memory,
Global und die Fehlerklassen; WASI-Importe, importierte globale Variablen,
Tabellen und Shared Memory fehlen. Das lineare
Gedächtnis eines Moduls ist auf 256 MiB begrenzt (4096 Seiten); `memory.grow`
liefert darüber -1, wie bei `WebAssembly.Memory`.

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
- `--output datei`: der Bericht geht in die Datei, `console.log` der Skripte
  bleibt auf stdout - so ist ein JSON-Bericht nicht mit Skriptausgaben vermischt
- `kuhl.Bruno(args, stdout, stderr, name)` für einbettende Hosts: führt eine
  Collection wie `kuhl run` aus, aber ohne Skript-Rückfall (eine Datei `run` im
  Arbeitsverzeichnis macht daraus kein Skript), und Hilfe wie Fehler nennen den
  Befehl des Hosts statt `kuhl run`

Ein Block, den kuhl nicht liest, wird mit Namen gemeldet; ein `assert`, den er
nicht prüfen kann, ist ein Fehler. Lieber laut als falsch grün.

Belegt durch `TestRealBrunoFileRuns` (unveränderte Dateien aus Brunos eigener
Test-Sammlung laufen gegen Stub-Server), `TestAssertsFromBrunosFile` (alle 28
Zeilen), `TestMultipartFromScript`, `TestSetNextRequestJumps`,
`TestCookiesTravel` mit Gegenprobe, `TestGraphQLSendsQueryAndVariables`,
`TestDataRunsPerRow`, `TestRunFailingTest`, `TestRunBailStops`,
`TestRunJSONReporter`, `TestStopExecutionSkips` und `TestRunCommandExitCodes`
(Exit 0, 1, 9).

### Beispiel: eine Sammlung, die läuft

`examples/knoten-api` ist vollständig: `bruno.json`, eine Umgebung und zwei
Anfragen. Der Lauf gegen einen kleinen Testserver auf Port 8099:

    kuhl run examples/knoten-api --env Local

    GET    http://127.0.0.1:8099/hello              200  1ms
      pass  200 und JSON
      pass  sagt hallo
    POST   http://127.0.0.1:8099/echo               200  1ms
      pass  echo kommt zurueck

    2 requests, 3 tests, 0 failed

Die zweite Datei zeigt, wie ein Skript die Anfrage vorbereitet und nachher
liest:

    meta {
      name: echo
      type: http
      seq: 2
    }

    post {
      url: {{host}}/echo
      body: json
      auth: bearer
    }

    auth:bearer {
      token: {{token}}
    }

    body:json {
      {
        "name": "knoten",
        "page": {{$randomInt}}
      }
    }

    script:pre-request {
      req.setHeader("x-trace", "kuhl-" + Date.now());
    }

    tests {
      test("echo kommt zurueck", function() {
        expect(res.status).to.equal(200);
        expect(res.json().name).to.equal("knoten");
      });
    }

    script:post-response {
      console.log("echo: " + res.json().name + ", page " + res.json().page);
    }

Der Modus steht in der Anfrage (`auth: bearer`), die Zugangsdaten stehen im
Block daneben (`auth:bearer`), und das Token darf eine Variable sein - sie wird
vor dem Senden aufgelöst. Fehlt der Block zu einem gesetzten Modus, ist das ein
Fehler und keine stille Leerzeile.

Zwei Kleinigkeiten, die beim Schreiben der Beispiele auffielen: `res.headers`
trägt die Namen in Go-Schreibweise (`Content-Type`), deshalb ist
`res.getHeader("content-type")` der bequeme Weg; und `res.body` ist wie bei
Bruno das geparste JSON (sonst der Text), `res.json()` liefert das Objekt auch.

Wie die Bruno-CLI schickt jede Anfrage `Accept: application/json, text/plain,
*/*`, wenn die Anfrage keinen eigenen setzt; Server, die nach Accept routen
(Delphi MVC), antworten sonst mit 404. `--insecure` schaltet die
Zertifikatsprüfung ab, für Testserver mit selbstsigniertem Zertifikat.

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

## Playwright: ein Skript, unverändert

`examples/playwright-demo.js` ist ein Playwright-Skript, wie es ein Nutzer
schreibt: starten, Seite setzen, Feld füllen, klicken, lesen, Screenshot,
schliessen.

    npm install playwright-core          # kpm kann das auch, siehe Abschnitt kpm
    KUHL_CHROMIUM=/usr/bin/chromium \
      kuhl --allow-process /usr/bin/chromium examples/playwright-demo.js

    title: Knoten
    h1: Hallo Kuhl
    closed

Das Skript selbst:

    var chromium = require("playwright-core").chromium;

    chromium.launch({ executablePath: process.env.KUHL_CHROMIUM, args: ["--no-sandbox"] })
      .then(async function (browser) {
        var page = await browser.newPage();
        await page.setContent("<title>Knoten</title><h1 id=t>Salto</h1><input id=name>" +
          "<button id=b onclick=\"document.getElementById('t').textContent='Hallo '+document.getElementById('name').value\">Gruss</button>");
        console.log("title: " + (await page.title()));
        await page.fill("#name", "Kuhl");
        await page.click("#b");
        console.log("h1: " + (await page.locator("#t").innerText()));
        await page.screenshot({ path: "knoten.png" });
        await browser.close();
        console.log("closed");
      });

Drei Dinge sind kuhl-spezifisch, und keines davon steht im Skript:

- `--allow-process <pfad>`: ohne diesen Schalter startet kuhl keinen Prozess.
  Mit ihm startet es genau den genannten Browser (ein `*` erlaubt alle).
- `executablePath`: Playwright nimmt sonst seinen eigenen Download
  (`~/.cache/ms-playwright`), der glibc ist und auf musl nicht läuft; der Pfad
  über `KUHL_CHROMIUM` ist der Weg, den auch der Test nimmt.
- Der Download selbst geht auch unter kuhl: `playwright install chromium` lädt,
  entpackt und legt `INSTALLATION_COMPLETE` ab (siehe Abschnitt oben).

Ohne `--allow-process` bricht der Start mit `ERR_CHILD_PROCESS_BLOCKED` ab und
nennt den Pfad, den man freigeben müsste. Das ist die Policy, nicht ein Fehler.

## Beispiele: Server, Netz, Playwright-Zustand

Neben den Playwright- und Bruno-Beispielen oben liegen weitere, die zu den
neuen Modulen gehören:

- `examples/netz-selbsttest.js` prüft http, h2c, net, dgram und dns über
  Loopback in einem Prozess: `kuhl examples/netz-selbsttest.js`, Ende
  `SELFTEST OK`.
- `examples/sveltekit-blockers/` sind die kleinen Fälle, die alte
  SvelteKit-Projekte unter kuhl stoppen (Wasm-Global, v8, Readable.from(Buffer),
  URLSearchParams-Subklasse, child.unref): `sh check.sh ../../bin/kuhl`;
- `examples/express-demo.js` und `examples/ws-server.js` mit
  `examples/ws-client.js` zeigen express und die npm-Bibliothek ws unter kuhl;
  was dabei klemmt, steht in `docs/express-auf-kuhl.md`.
- `examples/profiles/` trägt Zustand über Läufe: storageState, persistentes
  Profil und eine echte Anmeldung, mit einem Anmeldeserver als Go-File. Die
  Messung und die Tabelle dazu stehen in `docs/playwright-profilzustand.md`.
- `examples/ui-tests/` ist ein UI-Testrunner in einer Datei, mit kleiner
  Beispiel-App, zwei Tests und einem Skill, der aus einer erzählten
  Beschreibung einen Test macht. `--accept` nimmt einen Test erst an, wenn er
  dreimal grün ist und bei gestörter App rot wird.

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
    kpm bundle entry.cjs   # Projektbaum in eine Datei, die kuhl ausführt

Optionen: `--dir` (Projekt), `--registry` (Standard
`https://registry.npmjs.org`), `--store` (Standard `~/.cache/kuhl/kpm-store`,
über `KPM_STORE` überschreibbar).

### kpm bundle: ein Projekt in eine Datei

`kpm build` wandelt einzelne Dateien um; `kpm bundle` geht den anderen Weg und
macht aus einem Einstiegspunkt eine ausführbare Datei. Node-Builtins bleiben
draußen - die beantwortet der Host.

    kpm bundle src/entry.cjs --out bundle.cjs
    kpm: /tmp/proj/bundle.cjs (2413 Bytes)

    kuhl bundle.cjs
    hallo kuhl #7 7 fs-ok

Der Einstieg war CommonJS, erforderte ein ESM-Modul, das eine JSON-Datei
importierte, und rief `require("fs")` auf: esbuild löst die Module auf, `fs`
kommt beim Lauf aus kuhl, und `__filename` zeigt auf das Bundle.

Grenzen der ersten Stufe, und was stattdessen gemeldet wird:

- Ein `require` mit berechnetem Namen lässt sich nicht bündeln. esbuild lässt
  den Aufruf stehen und warnt bei `platform: node` nicht; `kpm bundle` sucht die
  Quellen ab und bricht ab mit Datei, Zeile und Aufruf
  (`dyn.cjs:2: require(name)`), Exit 1.
- `--target es2020` ist der Standard, `es2017` schreibt async Generatoren um -
  die Stufe, die goja ohne Umbau trägt.
- Über 1 MiB warnt es, damit niemand unbemerkt ein paar Megabyte einpackt; die
  Größe steht bei jedem Lauf in der Ausgabe.
- Keine native `.node`-Addons, kein Typecheck (Typen werden gelöscht wie bei
  `build`), kein Bundling für den Browser.

Belegt durch `TestBundleProducesARunnableFile` (bündeln, unter kuhl ausführen,
gleiche Ausgabe wie die Einzeldateien), `TestBundleNamesDynamicRequire` und
`TestBundleRejectsUnknownOption`.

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
gleich. Größen (nachgemessen 2026-12-30, Go 1.27.5, `-s -w`): kpm 11,7 MB
(11.657.376 Bytes), kuhl 32,2 MB (32.178.336 Bytes).

## sqlite3: die Shell im Binary (2026-12-10)

kuhl kann sich auch als sqlite3 ausgeben. Der Startname entscheidet:

    ln -s "$(command -v kuhl)" ~/.local/bin/sqlite3
    sqlite3 datei.db "select 1;"

    kuhl sqlite3 datei.db "select 1;"     # derselbe Weg ohne Symlink

Es antwortet die C-Shell: dieselben Optionsnamen, dieselben Punktbefehle
(.mode, .import, .backup, .dump, .dbtotxt, .auth, .lint, ...), 13
Ausgabemodi, `-version` meldet 3.54.1. SQL steht als reines Go drin
(modernc.org/sqlite), ohne CGO. Was fehlt: .shell, .system und loadExtension.
Geprüft mit 99 Goldfällen gegen das echte Programm.

Derselbe Boden traegt seit demselben Tag node:sqlite als Modul: DatabaseSync,
StatementSync mit run/get/all/iterate/columns, Named Parameters mit und ohne
Sigil, setReadBigInts, setReturnArrays, die Modul-Funktion backup und
constants. Nicht da (und das sagt es): createFunction, loadExtension,
Session/Changesets, serialize. Ein Skript, das in node laeuft, gibt unter kuhl
Byte fuer Byte dasselbe aus (TestSameAsRealNode, testdata/sqlite_module.js,
gemessen gegen node v24.18.1).
Gewicht: 3,96 MB gestrippt (28,2 auf 32,2 MB, gemessen 2026-12-30 mit Go
1.27.5). Details in
docs/sqlite3.md.

## child_process gibt es nur auf Erlaubnis

Ein Skript kann hier nichts starten, ausser der Aufrufer erlaubt es ihm. Das ist
Absicht, und es ist eine Policy, keine fehlende Schicht:

- Ohne `--allow-process` gibt es keinen Prozess: `child_process` antwortet mit
  `ERR_CHILD_PROCESS_BLOCKED` und dem Hinweis, was fehlt. Kein Shell-Zugriff -
  `exec` und `execSync` bleiben gesperrt, auch mit Erlaubnis.
- Mit `--allow-process <name|pfad|*>` darf gestartet werden, was da steht. Die
  Erlaubnis steht in der Kommandozeile, damit sie in einer Prozessliste und in
  einer CI-Datei sichtbar ist. Ein Name wie `chromium` gilt nur für das, was
  über PATH gefunden wird, nicht für eine Datei gleichen Namens anderswo; ein
  relativer Pfad wird gegen `options.cwd` geprüft und genau die geprüfte Datei
  gestartet. `LD_*`/`DYLD_*` aus `options.env` fallen weg, und kuhl selbst
  darf nicht mit `--allow-process` gestartet werden: ein Kind bekommt nicht
  mehr Rechte als sein Elternteil. Unter Windows werden `.bat`/`.cmd`
  abgelehnt (`EINVAL`, wie node seit CVE-2024-27980): Go startet sie über
  cmd.exe, und ein Argument wie `x" & whoami & "` lief dort als Befehl.
  Pfade vergleicht kuhl unter Windows ohne Rücksicht auf Groß-/Kleinschreibung.
- Unter Windows gehen auch die Deskriptoren ab 3 an das Kind (`lpReserved2`, wie
  bei node). Damit startet Playwright Edge, Firefox und WebKit, und `fork` hat
  seinen Kanal, den Playwrights eigener Browser-Download braucht.
- Grenze: Ein erlaubtes Programm vertraut den Argumenten, die das Skript ihm
  gibt. Bei Chromium etwa startet `--renderer-cmd-prefix` beliebige Programme.
  Wer `chromium` erlaubt, erlaubt also mehr als Chromium.
- `spawn`, `spawnSync`, `execFile` und `fork` sind gebaut; `fork` hat einen
  echten Kanal (Deskriptor 3, JSON-Zeilen, `process.send` in beiden Riechern),
  weil Playwright seinen Browser-Download out-of-process fährt.
- Ein Kind ist ein `EventEmitter`, seine Pipes sind echte Streams (`pipe`,
  `for await`, `setEncoding`), `promisify(execFile)` liefert `{ stdout, stderr }`,
  und ein Programm, das nicht startet, meldet sich als `error`-Ereignis. Eine
  Abweichung: Hält ein Enkel die Ausgabe offen, wartet `close` nicht auf ihn,
  sondern 200 ms Stille ab. `TestChildStreams` vergleicht mit node.
- `stdio: "inherit"` hängt am elterlichen Strom: ohne das bleibt die Ausgabe
  des Kindes unsichtbar und sein Fehler unerklärlich.

Playwright läuft damit. `playwright-core` in den Versionen 1.49.1 und 1.65.2
startet einen Browser, öffnet eine Seite, liest und schliesst sie
(TestPlaywrightLaunchesChromium, TestPlaywright165LaunchesChromium), und sein
eigener Installer lädt und entpackt Chromium (siehe Abschnitt weiter oben). Was
beim Laden einer gebündelten Bibliothek sonst noch fehlt, steht in
`docs/playwright-kompat-schicht.md` und `docs/async-generators.md`.

Die Alternative bleibt für Fälle ohne Prozess: die Arbeit im Host tun und eine
Go-Funktion ins JS reichen, wie `http` es tut. Für einen Browser heisst das CDP
sprechen - WebSocket plus JSON - was chen und roderik in Go machen.

## Was absichtlich fehlt

- Prozesse ohne Erlaubnis, und `exec`/`execSync` auch mit: kein Shell-Zugriff,
  das ist der Punkt des Ganzen (siehe oben).
- Netz: `net`/`tls` hoeren und waehlen, `dns` loest ueber Go's Resolver auf,
  `dgram` schickt und empfaengt UDP, `http2` spricht h2 und h2c in beiden
  Richtungen (createServer, createSecureServer mit allowHTTP1, connect, request
  mit Schreibstrom, response/data/end); `http`/`https` dienen als Client und als
  Server. `dns.resolve` kennt kein SOA, UDP kennt kein Multicast-Tuning,
  `dgram.connect` merkt sich nur das Gegenueber (der Kernel filtert keine
  fremden Absender, anders als in Node).
- `cluster`; `worker_threads` gibt es ohne Threads: die Namen stimmen, `new
  Worker` und `postMessageToThread` sagen ab
- `node:sqlite` kennt kein createFunction, loadExtension, Session, serialize;
  alles andere an DatabaseSync und StatementSync ist da
- echte ES-Module; `import()` antwortet wie
  Node mit einem Promise auf den Namensraum (intern ueber `require`, ein
  ES-Modul wird vor dem Laufen auf CommonJS umgeschrieben, wie Node es seit 22
  selbst tut; `default` ist der Default-Export, `export let` bleibt lebendig,
  ein fehlendes Modul kommt als `ERR_MODULE_NOT_FOUND`). Dateien mit
  `import` als Anweisung laufen auf demselben Weg, auch als Startskript und auch
  ohne `"type": "module"`: dann entscheidet wie bei Node die Syntax. `.ts`,
  `.mts` und `.cts` laden direkt, Typen werden gelöscht, nicht geprüft.
  Top-Level-await läuft im Startskript, in statischen Importen und über
  `import()`; `require()` eines solchen Graphen sagt wie Node
  `ERR_REQUIRE_ASYNC_MODULE`, ein await, das nie fertig wird, endet mit Exit 13
  (`docs/design/async-esm.md`, Probe in `examples/async-esm`).
- native addons;
  npm-CLI (dafür kpm, siehe oben), Lifecycle-Skripte
- Web-APIs über das hinaus, was Playwright braucht: `WebSocket` gibt es als
  Client (Binärdaten als Blob oder ArrayBuffer nach `binaryType`; Events sind
  schlichte Objekte statt `MessageEvent`/`CloseEvent`, Fehler aus `send`/`close`
  tragen `name` und `code` wie `DOMException`, sind aber `Error`; `bufferedAmount`
  bleibt 0; `close()` beim Verbindungsaufbau feuert `error` und `close` 1006 wie
  die Spezifikation, Node 22 nur `error`), aber keinen `WebSocketServer`; `fetch` gibt es
  über `net/http` - ohne HTTP/2,
  `Response.body` ist ein Strom; `URL`, `Headers`, `Event`, `EventTarget`,
  `structuredClone` und `MessageChannel` ebenfalls, letzteres ohne echte
  Threads - siehe `worker_threads`)

Harte Grenzen: `fetch` liest höchstens 64 MiB pro Antwort und lehnt größere
mit Fehler ab statt zu kürzen (der Transport wird über Requests geteilt);
`structuredClone` klont bis Tiefe 10000 (node selbst schafft nur 1600 bis 3500),
darüber node's RangeError `Maximum call stack size exceeded`;
ein WASM-Modul ist höchstens 32 MiB groß, und die Speicher aller WASM-Instanzen
einer Session belegen zusammen höchstens 256 MiB: eine Instanz lebt bis zum
Ende der Session (goja sagt nicht, wann ihr Objekt unerreichbar wurde), darüber
wirft `new WebAssembly.Instance`/`instantiate` einen RangeError und
`memory.grow` scheitert (-1 in WASM, RangeError aus JS).

Wer eines davon braucht, braucht echtes Node. Der Prototyp beantwortet die
Frage, wie weit der Shim-Weg für Agenten-Skripte trägt, nicht die Frage nach
einem Node-Ersatz.

## Offene Lücken

Stand 11. Dezember 2026, nach dem Kompatibilitäts-Audit. Jede Zeile ist
gemessen, jede nennt den Weg, den ich gehen würde. Was keinen Ansatz hat, sagt
das auch.

### Aus Zeit nicht gebaut, klein

- `node:sqlite`: `createFunction`, `loadExtension`, `Session`, `serialize`
  fehlen; alles andere an DatabaseSync und StatementSync ist da. Weg:
  `createFunction` über die goja-Instanz im Callback, `serialize` über
  `VACUUM INTO` auf eine temporäre Datei. `loadExtension` und `Session` bleiben
  offen, modernc.org/sqlite kann beides nicht.
- `fetch`: kein HTTP/2; HTTP/2 wird ohne `golang.org/x/net` nichts. Einen
  Proxy nimmt `fetch` schon heute aus `HTTP_PROXY`/`HTTPS_PROXY`/`NO_PROXY`
  (`http.ProxyFromEnvironment`; node 22 tut das nicht, node 24 erst mit
  `NODE_USE_ENV_PROXY=1`; durch einen Proxy spricht HTTPS das TLS von Go statt
  Chromes ClientHello), `http`/`https` nehmen keinen, wie node
  (`TestFetchHonoursProxyEnvironment`). Einen
  Cookie-Jar hat node's `fetch` auch nicht, er fehlt also nicht.
- `perf_hooks` hat nur `performance` (dasselbe Objekt wie das globale);
  `PerformanceObserver`, `monitorEventLoopDelay` und `createHistogram` fehlen,
  ebenso echte Einträge aus `mark`/`measure`. `vm` hat `Script` und
  `runInThisContext`, aber keinen eigenen Kontext. `v8` hat
  `startupSnapshot.isBuildingSnapshot()` (immer 0) und `getHeapStatistics()` mit
  den Zahlen des Go-Heaps; `serialize`, `deserialize` und Snapshots fehlen.
- `dns.resolve` kennt kein SOA, UDP kein Multicast-Tuning, `dgram.connect`
  filtert keine fremden Absender. Weg: je ein kleiner Feldzug in der
  jeweiligen Go-Schicht, `net.DialUDP` und `net.ListenMulticastUDP` gibt es.

### Mittel

- `generateKeyPairSync` für RSA unter 1024 Bit sagt ab
  (`ERR_CRYPTO_OPERATION_FAILED`), weil Go 1.24+ solche Schlüssel verweigert;
  node erzeugt sie. PSS mit `saltLength: 0` sagt ebenfalls ab: Go kann mit
  leerem Salz nicht signieren.
- `node:sqlite` Sessions und Erweiterungen, siehe oben.
- Fehlertexte und `code`-Felder sind an vielen Stellen ähnlich, aber nicht
  gleich; ein Skript, das `err.code` verzweigt, merkt das. Weg: die Tabelle aus
  dem Audit abarbeiten, jede Abweichung mit einem Fall in `TestSameAsRealNode`.
- `generateKeyPairSync` sagt in einem Fall ab, in dem node liefert:
  `publicExponent` ungleich 65537 (`ERR_INVALID_ARG_VALUE`), weil Gos
  `rsa.GenerateKey` nur 65537 kennt. `TestKeyGenRefusals` hält das samt Code
  fest, zusammen mit den Absagen, die node selbst gibt (cipher ohne
  passphrase, passphrase ohne cipher, unbekannte Chiffre).
Verschlüsselte private Schlüssel (`cipher` und `passphrase`, PEM wie DER)
gehen in beide Richtungen: `pbes2.go` schreibt und liest PBES2 (RFC 8018) mit
Bordmitteln - `encoding/asn1`, `crypto/pbkdf2` (seit Go 1.24 in der
Standardbibliothek), AES und 3DES -, ohne neue Abhängigkeit. Geschrieben wird,
was node schreibt (PBKDF2-HMAC-SHA-256, 2048 Runden, 16-Byte-Salt,
aes-128/192/256-cbc und des-ede3-cbc); gelesen zusätzlich PBKDF2 mit SHA-1 und
SHA-512. scrypt-geschützte Schlüssel (`openssl pkcs8 -scrypt`) sagt kuhl unter
Nennung des OID ab, und ein fehlendes Passwort meldet wie node
`ERR_OSSL_CRYPTO_INTERRUPTED_OR_CANCELLED`, ein falsches `ERR_OSSL_BAD_DECRYPT`.
Belegt durch `testdata/crypto_pem_encrypted.js` im node-Vergleich und
`TestEncryptedPEMCrossRuntime` (kuhl schreibt, node liest - und umgekehrt).

`KeyObject.export()` prüft seine Optionen wie node: `options` muss ein Objekt
sein, `type` und `format` sind Pflicht und nicht jede Kombination ist erlaubt.
Vorher gab es immer nur die rohen Bytes zurück.

- Der Leser für den Pausenstrom (`process.stdin`) und das Vorlesen bis
  `highWaterMark` bleiben, wie sie sind; siehe `docs/upstream-2026-12-11.md`.

### Groß

- Echte Threads: `worker_threads` hat die Namen, `new Worker` und
  `postMessageToThread` sagen ab; `cluster` fehlt ganz; `MessageChannel` gibt
  es ohne Threads. Weg: ein Worker als zweite goja-Runtime in einer Goroutine
  mit kopierten Nachrichten ist machbar, aber `SharedArrayBuffer` und `Atomics`
  fehlen dann weiter. Erst bauen, wenn ein Paket es verlangt.
- Native Addons: alles mit N-API; `require` einer `.node`-Datei scheitert mit
  `ERR_DLOPEN_FAILED` und nennt den Ausweg. Das braucht CGO und bricht die
  Grundentscheidung `CGO_ENABLED=0`; einen ehrlichen Weg sehe ich nicht, außer
  Addons als WASM neu zu übersetzen, was kein Paket mitbringt.
- npm-CLI und Lifecycle-Skripte: dafür gibt es `kpm`, das die Installation
  selbst macht; ein vollständiger Nachbau ist nicht geplant.

## Plattformen und CI

![ci](https://github.com/gurucoyote/kuhl/actions/workflows/ci.yml/badge.svg)

Jeder Push auf `master` und jeder Pull Request baut und testet auf
`ubuntu-latest` und `windows-latest`; ein dritter Job prüft
gofmt, `go vet`, `go mod tidy`, staticcheck und govulncheck. macOS ist seit
9. Dezember 2026 nicht mehr in der Matrix: hier gibt es keinen Mac, ein rotes
macOS-Ergebnis ließe sich also nur raten. Der Plattformcode für macOS bleibt im
Baum (`socketpair_unix.go`, die `EvalSymlinks`-Vergleiche); wer einen Mac hat,
trägt `macos-latest` in die Matrix zurück. Der Stand vom 9. Dezember 2026: alle
drei Jobs grün (Lauf 48343846004), Windows seit dem ersten grünen Lauf dort
wieder mit vollem Testlauf.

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
- `crypto`: AES nur im GCM-Modus und nur mit 12-Byte-IV, andere Ciphers melden
  `ERR_CRYPTO_UNKNOWN_CIPHER`. RSA ver- und entschlüsselt mit PEM-Schlüsseln
  (PKCS#1 v1.5, OAEP mit `oaepHash`); ein falsches Padding beim Entschlüsseln
  ist ein Fehler, Node liefert dort seit OpenSSL 3 teils Zufallsbytes
  (implizite Ablehnung). `testdata/crypto_cipher.js` läuft gleich unter node.
- `crypto` signiert mit RSA, ECDSA und Ed25519 aus PEM (PKCS#1, SEC 1,
  PKCS#8, SPKI, Zertifikat); verschlüsselte PEM-Schlüssel (`passphrase`), JWK
  als Eingabe, `rsa-pss`-Schlüsseltyp und `saltLength: 0` fehlen.
  `asymmetricKeyDetails` hat `modulusLength` bzw. `namedCurve`, kein
  `publicExponent`. `testdata/crypto_sign.js` läuft gleich unter node.
- `crypto.webcrypto` (und das globale `crypto`) deckt `subtle` so weit, wie
  lib0 und damit yjs es ruft, und darüber hinaus die nahen Ergänzungen: digest
  (SHA-1/256/384/512, SHA3-256/384/512), HMAC, AES-GCM/CBC/CTR/KW, ECDSA und
  ECDH auf P-256/P-384/P-521, RSA-OAEP und RSA-PSS, Ed25519, PBKDF2, HKDF,
  `importKey`/`exportKey` in raw, jwk, pkcs8 und spki, `wrapKey`/`unwrapKey`,
  `generateKey` für AES, HMAC, ECDSA, ECDH, Ed25519 und RSA. AES-KW gibt es
  wie in node über `wrapKey`/`unwrapKey`; `encrypt` mit AES-KW nimmt kuhl
  zusätzlich an, node nicht.
  `testdata/webcrypto.js` läuft gleich unter node, yjs eingeschlossen
  (`TestWebCryptoLikeNode`).
- `process.nextTick` hat eine eigene Warteschlange, die ein Promise-Job leert:
  Ticks einer Runde laufen zusammen und vor Promise-Callbacks, die nach dem
  ersten Tick angelegt wurden. Ein Promise-Callback, der vor dem ersten Tick
  angelegt wurde, läuft aber zuerst, und ein Tick aus einem Promise-Callback
  läuft vor den danach angelegten Promise-Callbacks; Node macht beides
  umgekehrt. goja bietet keinen Haken zwischen seinen Microtasks.
- `fs.promises` rechnet synchron und stellt das Ergebnis in einen 1-ms-Timer.
  Dadurch gewinnt ein `setTimeout(fn, 0)` gegen ein `await readFile` wie in
  Node, ohne dass hier echte asynchrone I/O läuft.
- `node -p` druckt Objekte als JSON; Node druckt `util.inspect`, also `{ a: 1 }`.
- `console.log` druckt Objekte als JSON mit zwei Leerzeichen Einrückung und
  doppelten Anführungszeichen; Node nutzt einfache und eigene Regeln.
- `.stack` eines Fehlers, den ein Skript erzeugt, hat das Format von V8, samt
  `stackTraceLimit` und `prepareStackTrace`. Fehler, die goja selbst wirft
  (`null.x`), behalten in `.stack` gojas Format (Tabulator, Zusatzzahl hinter der
  Spalte); die Ausgabe eines Abbruchs ist bereinigt.
  Die Zeilennummer stimmt, weil das Modul ohne Zeilenversatz geklammert wird.
- `process.version` behauptet `v22.11.0`. Das ist Absicht: Pakete wählen danach
  ihren Codepfad. Die Wahrheit steht in `process.versions.kuhl`.
- Kein REPL: ohne Skript und mit Terminal am stdin kommt eine Meldung plus
  Usage, Exit 9.
- `assert` und `events` sind nachgebaut, nicht Node-Kopien: `assert` vergleicht
  tief strukturell und druckt keine Node-Diffs, `events` kennt keine
  Symbol-Eventnamen. `tty.isatty` antwortet für Deskriptoren über 2 mit false.
- `StringDecoder` dekodiert wie Node alles ausser base64; für base64 kommt der
  leere String, genau wie dort.
- `Error.captureStackTrace` und `Error.prepareStackTrace` liefern echte Frames
  aus gojas Stack: getFileName, getLineNumber, getColumnNumber mit Datei, Zeile
  und Spalte des Aufrufs; der ctor-Parameter wird ignoriert (goja kennt keine
  Konstruktor-Identitaet je Frame), getMethodName und getTypeName sind null.
- `http`/`https`: der Client wartet den Antwortkopf in einer Goroutine ab, die
  Antwort wird über den Loop zugestellt. Anfragen laufen dadurch parallel wie in
  Node, und ein Server im selben Prozess kann antworten
  (TestHTTPClientSameProcess). Ein Agent mit keep-alive und Pipelining gibt es
  nicht.
  `http.METHODS` und `http.STATUS_CODES` sind Nodes Listen (STATUS_CODES aus
  Go's http.StatusText, 100 bis 599); `https` traegt beide nicht, wie in Node.
  `http.createServer`, `https.createServer` und `new http.Server(listener)`
  starten einen echten Server auf Go's net/http: listen(port[, host][, callback]),
  close, address, die Ereignisse listening und error, dazu IncomingMessage
  (method, url, httpVersion, headers, rawHeaders, socket.remoteAddress, Body als
  Strom mit on/pause/resume/pipe) und ServerResponse (statusCode, headersSent,
  setHeader/getHeader/removeHeader/writeHead/write/end/flushHeaders,
  on(finish)). Nur TCP-Ports, kein Unix-Socket; ein gesetzter statusMessage
  geht nicht in die Statuszeile (Go schreibt seinen Text).
  Ein `upgrade`-Ereignis gibt es: (req, socket, head als Buffer). Damit schreibt
  ein WebSocket-Server seine 101 selbst, danach gehoert die Verbindung dem
  Skript und Go fasst sie nicht mehr an. Die npm-Bibliothek ws laeuft als
  Echo-Server unter kuhl, geprueft mit einem node-Client derselben Bibliothek
  (TestWebSocketServer). Auch als Client: http.request mit Upgrade-Headern
  liefert bei 101 das Ereignis 'upgrade' mit (res, socket, head), der Socket
  ist die rohe Verbindung; der ws-Client laeuft unter kuhl gegen einen
  node-Server (TestWebSocketClient).
  Schreiben geht nicht mehr über den Loop: Antwort- und Socket-Writes landen in
  einer Warteschlange, die eine Goroutine abarbeitet; `write()` meldet `false`
  ab 16 KiB und `drain` folgt, wenn alles draußen ist. Ein Client, der nicht
  liest, hält nur seine eigene Antwort auf (TestSlowReaderDoesNotBlock).
  Abweichung: der Callback von `write`/`end` und `finish` kommen sofort, nicht
  erst wenn die Bytes geschrieben sind. Ein Request-Body über 1 MiB (oder mit
  gesetztem Content-Length) wird gestreamt, ohne Content-Length chunked;
  `pause()` an der Antwort hält den Lesevorgang wirklich an
  (TestHTTPClientUpload, TestHTTPClientPause).
- `net`/`tls`: `createServer(port[, host][, callback])` hoert auf einem echten
  Socket; ein Verbindungsobjekt traegt write, end, destroy, pause, resume, pipe,
  unshift, cork/uncork, setTimeout/setNoDelay/setKeepAlive als No-ops,
  address(), remoteAddress/remotePort/localAddress/localPort, bytesRead/
  bytesWritten, _readableState/_writableState (die Felder, die ws beim Schliessen
  liest), und die Ereignisse data (Buffer), end, close, error. setEncoding
  konvertiert die Chunks vor den eigenen Listenern. `tls.createServer({key, cert})` macht das Handshake in Go;
  `net.connect(port[, host][, cb])` und `tls.connect` sind echte Clients, mit
  denselben Methoden und Ereignissen wie serverseitig (`TestNetClient`,
  `TestTLSClient`).
  Der Text einer Netzwerkfehlermeldung ist eigener Wortlaut, der Code (ECONNREFUSED,
  ENOTFOUND, ETIMEDOUT) stimmt mit Node.
- `Intl` fehlt in goja ganz. Pakete, die `localeCompare` oder
  `Intl.Collator` sortieren, bekommen einen Fehler statt einer falschen
  Reihenfolge.

## Zahlen

- Binary: 45,8 MB (45.751.884 Bytes) ungestrippt, 32,2 MB (32.178.336 Bytes)
  mit `-s -w`, statisch gelinkt, CGO aus (Go 1.27.5, 2026-12-30). Die Shell und
  node:sqlite machen davon 3,96 MB (28,2 -> 32,2); ein Bau ohne
  `internal/sqlite3` und `node:sqlite` misst 28.213.408 Bytes.
- Start: 49,3 ms je Lauf gegen 133,5 ms bei node 22.20.0 (je 20 Läufe,
  `-e ''`, Median, Python-Zeitmessung, gleiche Maschine zur gleichen Zeit,
  Alpine/WSL, 2026-12-24, bei Last ~16 - die absoluten Zeiten sind höher
  als am 2026-12-11, das Verhältnis zählt).
- Tests: 371 Testfunktionen, 89 Skripte davon zusätzlich gegen echtes node,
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
- `internal/nodejs/fs.go`, `path.go`, `osmod.go`, `crypto.go`, `cipher.go`, `tty.go`,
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

`Options.Timeout` begrenzt die Laufzeit, `Options.MaxJSHeapBytes` den Heap
(`SessionOptions` hat beide Felder ebenso): ein positiver Wert bricht einen
allokierenden Lauf mit `JavaScript heap limit exceeded` ab, 0 oder negativ
lässt ihn ohne Grenze (der Default). Gemessen wird der Go-Heap des ganzen
Prozesses seit dem Start des Laufs (nach einer Garbage Collection): Go kann
Heap nicht einer Goroutine zuordnen, also zählt, was der Host oder eine andere
Session derweil lebendig hält, mit (`TestHeapLimitIsProcessWide`).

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
steht in `THIRD_PARTY_NOTICES.md`, die Kurzfassung in `NOTICE`. Der
vollständige Apache-2.0-Text liegt in `licenses/Apache-2.0.txt`.

Wer kuhl einbettet, gibt die Lizenzhinweise des Binaries weiter - `NOTICE`,
`THIRD_PARTY_NOTICES.md` und `licenses/Apache-2.0.txt` gehören dann mit in die
Auslieferung.
