# Entwurf: Playwright-Kompatibilitätsschicht für kuhl

Stand: 2026-12-07. Nur Entwurf, kein Code. Belege aus der Messung in
`docs/child-process-und-playwright.md`; dort steht auch, wie die Modulliste
ermittelt wurde.

Tickets (bd, Präfix `kuhl`): Epic `kuhl-5iv`, dazu L1 `kuhl-5iv.1`, L2
`kuhl-5iv.2`, L3 `kuhl-5iv.3`, L4 `kuhl-5iv.4`, L5 `kuhl-5iv.5`, L6
`kuhl-5iv.6`, L7 `kuhl-5iv.7`. Die Reihenfolge steht als Abhängigkeit im
Tracker: L1 zuerst, L2 darauf, L3/L4/L5 auf L2, L6 und L7 auf L5.

## Ziel

Ein Skript, das unverändert gegen `playwright-core` geschrieben ist, läuft unter
kuhl: `require("playwright-core")`, `chromium.launch()`, `newPage()`, `goto()`,
`locator()`, `evaluate()`, `screenshot()`, `close()`. Browser in Go steuern
(`internal/browser/cdp`) bleibt, wie es ist; die Schicht ist der zweite Weg,
nicht der Ersatz.

Ausdrücklich nicht das Ziel: Playwright vollständig nachbauen. Was nicht
gebraucht wird, wird nicht gebaut (siehe "Was wir nicht bauen").

## Warum das überhaupt gehen kann

playwright-core läuft im selben Prozess ab, ohne Treiberprozess und ohne
WebSocket. `lib/inProcessFactory.js` erzeugt zwei `Connection`-Objekte und
verdrahtet sie im Speicher (`dispatcherConnection.onmessage`,
`clientConnection.onmessage`); der lokale Transport zwischen Client und Server
ist ein `JsonPipeTransport` (`lib/client/webSocket.js:27`), also reines JS.
Kindprozess und Socket kommen erst beim Start eines Browsers ins Spiel. Das ist
der Grund, warum eine Kompatibilitätsschicht in einem Go-Host überhaupt einen
sinnvollen Umfang hat: es fehlt genau eine Schicht - Prozesse mit Pipes -, nicht
ein halbes Betriebssystem.

## Was heute fehlt, gemessen

Beim Laden (`require("playwright-core")`, elf Stufen, jede mit Stelle in der
anderen Notiz):

- Module: `child_process` (auch als `node:child_process`), `net`, `tls`,
  `zlib`, `dns`, `constants`, `http2`, `readline`.
- Klassen statt nur Namen: `net.Socket` muss ein Konstruktor sein (das
  gebündelte ws erbt davon, `utilsBundleImpl/index.js:12`), `zlib.Inflate` und
  `zlib.Deflate` ebenso (pngjs erbt: `inherits(Gi, Cr.Inflate)`), `http.Agent`
  als Klasse (`server/utils/happyEyeballs.js:50` erbt davon).
- Globale: `performance` fehlt (`utils/isomorphic/time.js:28`).
- kuhls `http` hat kein `Agent`; `require("readline")` gibt es nicht.

Nicht nötig, obwohl man es vermuten würde (in kuhl heute auch nicht vorhanden):

- `worker_threads` wird nirgends gebraucht.
- `AbortController`/`AbortSignal` kommen in `lib` nicht mehr vor.
- `queueMicrotask`, `TextEncoder`, `Intl`, `structuredClone` braucht nur der
  Trace-Viewer bzw. Code, der im Browser läuft, nicht in kuhl.
- `atob`/`btoa` nur an zwei Stellen (`utils/isomorphic/utilityScriptSerializers.js`,
  das Buffers serialisiert, und im Bündel) - klein, aber nötig.

Zur Einordnung: die große Zahl an `EventTarget`, `TextEncoder` und `new Event(`
steckt in `generated/*Source.js`; das ist Code, der in die Seite injiziert wird
und dort in Chromium läuft. Für kuhl zählt nur `server/`, `client/` und `utils/`.

## Die Schichten

Jede Schicht ist ein eigener Commit mit eigenem Test. Die Reihenfolge ist keine
Bequemlichkeit: jede spätere Schicht setzt die vorige voraus.

### L1 Live-Brücke (Goroutine -> Loop)

Was: ein Weg, aus einem Go-Goroutine Code in die laufende goja-Loop zu legen
(`eventloop.RunOnLoop`), plus eine Registratur, damit beim Ende von `Run()`
alles wieder eingefangen wird (Kindprozesse killen, Pipes schließen). kuhl ruft
`RunOnLoop` heute nirgends auf; `fs` und `http` arbeiten synchron und legen nur
die Benachrichtigung auf einen Timer.

Warum zuerst: Kindprozess-Pipes, Sockets und jeder spätere Live-Kanal stehen
darauf. Ohne sie wäre `child_process` eine Attrappe, die erst nach dem Ende des
Kindes Ereignisse liefert - und Playwrights Transport braucht sie während des
Laufs.

Abnahme: ein Skript startet einen Kindprozess (über den Testhaken der Schicht),
bekommt drei Zeilen als Ereignisse, ein Promise bekommt den Exitcode, und ein
`setInterval` ist während des Wartens mindestens einmal gelaufen. Rotnachweis:
die Zustellung entfernen (Ereignis nur puffern) - der Test muss am fehlenden
Timer-Tick scheitern, nicht am Timeout des ganzen Prozesses. Das ist derselbe
Schnitt wie in den Proben unter `/root/.hermes/cache/scratch/loopbridge/`, die
mit kuhls goja-Versionen schon grün liefen.

### L2 child_process

Was: `spawn`, `execFile`, `spawnSync`, `execFileSync`.
Nicht in L2: `exec`/`execSync` mit Shell (siehe Policy), `fork` (IPC).

Was Playwright davon benutzt, mit Stelle:

- `spawn(command, args, {stdio: ["ignore","pipe","pipe","pipe","pipe"],
  detached: true, env, cwd})` - `server/utils/processLauncher.js:105-117`.
- `child.pid`, `child.killed`, `child.once("close", (code, signal) => ...)`,
  `child.on("error")`, `child.stdout`, `child.stderr` - ebenda.
- `child.stdio[3]` als lesbarer und `child.stdio[4]` als schreibbarer Strom -
  `server/browserType.js:256-257`; das ist der CDP-Kanal bei
  `--remote-debugging-pipe` (`server/chromium/chromium.js:259`).
- `process.kill(-pid, "SIGKILL")` auf die Prozessgruppe - `:201`.
- `process.on("exit"|"SIGINT"|"SIGTERM"|"SIGHUP")` und `process.off` -
  `processLauncher.js:88-100`. In kuhl fehlt beides; `process` hat heute kein
  `on` und kein `kill`.
- `spawnSync` nur im Windows-Zweig (`taskkill`, `:194`).

Was ein Strom können muss, damit Playwrights `PipeTransport` läuft (genau das
ist die Abnahmelatte, nicht "Node-kompatibel im Allgemeinen"):

- lesbar: `on("data")` mit Buffer, `on("close")`, `pause`, `resume`;
- schreibbar: `write(buffer)` (zweimal hintereinander, Kopf und Rumpf),
  `end`, `close`;
- `readline.createInterface({input: child.stderr})` muss Zeilen liefern.

Buffer ist vorhanden, geprüft: `Buffer.alloc`, `writeUInt32LE`, `readUInt32LE`,
`writeUInt32BE`, `readUInt32BE`, `concat`, `slice`, `toString` verhalten sich
unter kuhl wie unter node.

Die zwei Zusatz-Deskriptoren sind der fummelige Teil: `os/exec` kann sie über
`ExtraFiles` weitergeben, aber Node gibt dem Elternprozess einen duplexartigen
Strom. Auf Unix geht das mit einem `socketpair` je Deskriptor
(`golang.org/x/sys/unix`, schon im Modul); unter Windows nicht portabel. Für
L2 heißt das: Zusatz-Deskriptoren auf Unix, unter Windows eine klare Fehlermeldung
und ein übersprungener Test mit Begründung im Log.

Abnahme, drei Eigenschaften statt drei Beispielen:

- Ausgabe kommt live: ein Kind, das eine Zeile schreibt, dann 50 ms wartet und
  eine zweite schreibt, liefert zwei getrennte `data`-Ereignisse, und zwischen
  ihnen ist ein Timer gelaufen. Rotnachweis: die Pufferung einschalten - der
  Test muss an der Reihenfolge scheitern.
- Exit-Semantik: Code 3 wird als `close(3, null)` gemeldet, `exitCode` ist 3,
  `killed` bleibt false; nach `kill()` ist `killed` true und das Signal kommt an.
- Kein Rest: nach dem Ende von `Run()` lebt kein Kind mehr. Rotnachweis heißt
  hier nicht "Test rot", sondern der Test fragt den Zustand des Prozesses ab
  (`/proc/<pid>/stat` bzw. `waitpid`), nicht `kill(pid, 0)` - ein Zombie
  antwortet auf `kill(pid,0)` mit ja und würde den Fehler verdecken.
- Zusatz-Deskriptoren: ein Kind schreibt auf Deskriptor 3, kuhl liest es über
  `child.stdio[3]`. Das ist die Eigenschaft, die Playwright wirklich braucht.
- Vergleich mit echtem node: dasselbe Skript unter `node` und unter kuhl, gleiche
  Ausgabe, gleicher Exitcode (`TestSameAsRealNode`-Muster).

### L3 readline

Was: `readline.createInterface({input})` mit `line`-Ereignissen und `close`.
Klein, auf den Strömen aus L2 aufgesetzt, in JS (`jsmodules/readline.js`), damit
es auch für `require("readline")` aus Nutzerskripten da ist.
Abnahme: dieselbe Datei unter kuhl und node liefert dieselben Zeilen, auch bei
einem letzten Stück ohne Zeilenumbruch und bei `\r\n`. Rotnachweis: den Rest am
Ende verwerfen - der Test muss an der letzten Zeile scheitern.

### L4 process: Signale und kill

Was: `process.on`/`off` für `exit`, `SIGINT`, `SIGTERM`, `SIGHUP`; `process.kill`
mit negativer pid (Prozessgruppe) und mit Signalnamen.
Abnahme: ein Skript registriert Handler, ein Signal trifft ein, der Handler läuft;
`kill(-pid)` beendet ein Kind samt Enkel. Rotnachweis: das Setzen der
Prozessgruppe entfernen (`Setpgid`) - der Enkel überlebt und der Test sieht es.

### L5 Lade-Gestalten und Globale

Was, minimal und ehrlich als Attrappe gekennzeichnet:

- `net`: `Socket` als Klasse, die `connect`, `setTimeout`, `setNoDelay`,
  `setKeepAlive`, `destroy`, `address` kennt und bei echtem Verbinden einen
  klaren Fehler wirft ("kuhl has no sockets"); `isIP`, `createConnection`.
- `tls`: `TLSSocket`, `connect`, `DEFAULT_MIN_VERSION`, `DEFAULT_MAX_VERSION`,
  `rootCertificates`, `checkServerIdentity`.
- `zlib`: `constants` und die Klassen `Inflate`, `Deflate`, `Gzip`, `Gunzip`,
  `DeflateRaw`, `InflateRaw` als Konstruktoren; jede echte Arbeit wirft.
- `dns`: `lookup`/`lookupService` als Attrappen.
- `constants`: leeres Objekt mit den häufig gelesenen Namen.
- `http2`: Attrappe.
- `http.Agent` in kuhls http: eine Klasse, die es erlaubt, davon zu erben, und
  deren `createConnection` einen klaren Fehler wirft.
- globales `performance` (`now`, `timeOrigin`) und `atob`/`btoa`.

Warum Attrappen hier vertretbar sind: gemessen wird `net` beim Start eines
Browsers nicht benutzt - der Verkehr läuft über die Pipes 3 und 4. Nur
`connectOverCDP` braucht echte Sockets (L6).

Abnahme: `require("playwright-core")` läuft durch und liefert `chromium.launch`
als Funktion. Rotnachweis: eine der Gestalten wieder entfernen - der Fehler muss
beim Laden auftreten, nicht erst beim Start. Zusätzlich: jede Attrappe, die im
Betrieb benutzt wird, muss werfen und nicht still ein leeres Ergebnis liefern;
ein Test ruft `net.connect` und erwartet den Fehlertext.

### L6 echtes net/tls (nur für connectOverCDP)

Was: ein `net.Socket` auf `net.Dial`, ein `tls.connect` auf `crypto/tls`, Ströme
wie in L2. `permessage-deflate` auslassen (Chromium verhandelt es nicht) oder
zlib wirklich bauen.
Abnahme: `chromium.connectOverCDP("http://127.0.0.1:<port>")` gegen einen bereits
laufenden Chromium, Seite lesen, schließen. Rotnachweis: den Host-Header bzw. die
URL prüfen - ohne die Verbindung gibt es kein `browser.version()`, und der Test
darf nicht in einem Timeout enden, sondern in einer Fehlermeldung, die sagt, dass
die Verbindung nicht stand.

### L7 Abnahme am Produkt

Ein Playwright-Skript, wie es ein Nutzer schreibt, unter kuhl:
Chromium starten, Seite öffnen, `evaluate("1+1")` gleich 2, Screenshot in eine
Datei, `close()`. Dieselbe Datei unter `node` muss dasselbe tun; die
Vergleichsprüfung ist die eigentliche Aussage ("Drop-in"), nicht der grüne Lauf
allein. Rotnachweis: die Zustellung eines Pipe-Ereignisses verzögern - dann
bleibt Playwright bei `waitForReadyState` hängen, und der Test muss an der
Meldung scheitern (nicht am Abbruch nach Zeit).

## Policy: wie der Prozess ins Skript kommt

`AGENTS.md` sagt heute: "kein child_process, und nichts in Go, das einem Skript
einen Prozess gibt". Eine Playwright-Schicht ändert das, also muss die Änderung
sichtbar und eng sein:

- `Options.AllowProcesses []string`; leer heißt: das Modul lädt, aber jedes
  `spawn` wirft `ERR_CHILD_PROCESS_BLOCKED` mit einem Text, der die Option nennt.
- Erlaubnis per Programmname, Pfad oder `*`. Playwright übergibt den absoluten
  Pfad aus seiner Registry, also genügt der Pfad des Chromium.
- Keine Shell: `shell: true` wird abgelehnt, `exec`/`execSync` gibt es in L2
  nicht. Damit bleibt die Regel "ein Skript startet Programme, aber keine
  Zeilen, die eine Shell interpretiert".
- `detached` und Prozessgruppe nur mit Erlaubnis, und beim Ende von `Run()`
  werden alle Kinder beendet - kein Kind überlebt den Lauf.
- Kommandozeile: ein Schalter (`--allow-process <name>`, wiederholbar) statt
  einer Umgebungsvariablen, damit die Erlaubnis in der Kommandozeile sichtbar
  ist. Ein Multicall-Host setzt das Feld in `Options`, nicht über argv.

## Was wir nicht bauen

- `fork` und IPC-Kanäle. Playwright braucht sie nur für den Treiberprozess
  (`outofprocess.js:60`), und den hosten wir nicht.
- `exec`/`execSync` mit Shell in L2. Wenn später nötig, als eigener,
  ausdrücklich benannter Schalter.
- `worker_threads`, `cluster`, `vm`.
- Echtes ws über die Attrappe hinaus, solange `connectOverCDP` nicht gebraucht
  wird.
- Browser herunterladen: `browserFetcher` braucht `child_process` nur beim
  Laden; das Herunterladen selbst ist `https` und kann warten.

Verwandte Frage, eigene Notiz: für nodriver-artige Arbeit (Browser selbst
starten, dann per CDP reden) braucht es diese Schicht nicht - siehe
`docs/cdp-treiber-in-go.md`.

## Reihenfolge und Schätzung

L1 bis L5 sind der Pfad zu `chromium.launch()`; L6 ist der Pfad zu
`connectOverCDP`; L7 ist die Abnahme, die zählt.

- L1 klein (Brücke, Registratur, Aufräumen).
- L2 mittel bis groß (Start, Stdio-Array, Ströme mit Pause, Ereignisse,
  Prozessgruppe, Aufräumen).
- L3 klein.
- L4 klein bis mittel.
- L5 klein, aber fummelig: die Gestalten müssen stimmen, sonst bricht das Bündel
  beim Laden an einer anderen Stelle.
- L6 groß (echte Sockets, TLS, Ströme).
- L7 klein, aber die Prüfung, die bleibt.

Schätzung in Tagen, nicht Stunden. Ich habe keinen Teil davon gebaut; die
Größenordnungen kommen aus der gemessenen Modulliste und den Aufrufstellen.

## Offene Punkte

- Ob `chromium.launch()` mit der Attrappe von `net` wirklich bis zum Start
  kommt, ist plausibel, aber nicht gelaufen: der Beweis wäre L5 plus L7.
- `child.stdio[3]` als Duplex über `socketpair` ist unter Windows nicht portabel;
  ob Chromium auf Windows den Pipe-Transport anders benutzt, ist ungeprüft.
- Ob Playwrights Client/Server-Protokoll (`useRawBuffers`) unter goja sauber
  läuft, zeigt erst L7.
- Firefox und WebKit haben eigene Startwege (`bidiFirefox`, `webkit`);
  Ziel ist Chromium.

## Nachtrag 2026-12-29: Windows

Die Zusatz-Deskriptoren gibt es jetzt auch unter Windows
(`socketpair_windows.go`). Gemessen mit `playwright-core` und `@playwright/test`
1.65.0 nach `kpm transpile`, kuhl als windows/386 und windows/amd64:

- Installierter Edge: Start, Klick, `expect`, Gerätesimulation (Pixel 7), Trace
  und `storageState` laufen.
- Playwrights Firefox 159.0 und WebKit 27.2 (nur windows/386 gemessen): Start,
  Klick und `expect` laufen.
- `fork` hat unter Windows seit Patch 8 seinen Nachrichtenkanal auf Deskriptor 3
  (vorher abgelehnt); damit lädt Playwright seine Browser auch dort.
