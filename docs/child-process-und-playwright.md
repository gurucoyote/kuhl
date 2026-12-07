# child_process: wo die Grenze wirklich liegt, und was Playwright davon braucht

Stand: 2026-12-07. Geprüft an kuhl, Commit `708776e`, mit den goja-Versionen aus
`go.mod` (goja v0.0.0-20261203221755, goja_nodejs v0.0.0-20261204204235) und
playwright-core 1.55.0 sowie 1.56.0.

Die Frage war: woran liegt es, dass goja/kuhl kein child_process kann, lässt es
sich mit Go-Erweiterungen nachbilden, und gibt es ein anderes Konstrukt.

## Kurzfassung

1. Es liegt nicht an goja. goja ist eine JavaScript-Maschine und kennt Node
   überhaupt nicht: kein `require`, kein `process`, kein Modulsystem. Alles, was
   ein Skript als "Node" sieht, ist Go-Code in kuhl. Die Liste der fertigen
   Bausteine in goja_nodejs ist console, process, buffer, url, util, errors,
   eventloop, require, assert und goutil - kein `net`, kein `child_process`.
   Nachschreiben ist also grundsätzlich möglich, nicht verboten.
2. Es liegt auch nicht daran, dass Go keine Prozesse starten kann. `os/exec`
   kann das. Der eigentliche Engpass in kuhl ist die Host-Brücke: kuhl hat heute
   nur eine synchrone. Jede Host-Operation läuft vollständig im JS-Aufruf, und
   ihre Benachrichtigung wird danach auf einen Timer gelegt (`callbackLater`,
   `fs.go:379-400`; `http.go:23-30` sagt es offen: die Antwort kommt in `end()`,
   die Ereignisse folgen synchron). Für einen Kindprozess und für Steckdosen
   reicht das nicht: da muss während des Wartens etwas hineinkommen.
3. Diese Brücke gibt es in goja bereits, sie wird nur nicht benutzt: ein
   Goroutine kann per `eventloop.RunOnLoop` Code in die laufende Loop
   einschieben, Timer laufen derweil weiter. Zwei Proben belegen das
   (siehe unten). kuhl ruft `RunOnLoop` nirgends auf.
4. Playwright braucht nicht nur child_process. Beim Laden von playwright-core
   fehlen acht Dinge nacheinander; child_process ist nur das erste.

## Messung 1: wie weit kuhl playwright-core lädt

`require('playwright-core')` unter `/tmp/kuhl` (aus diesem Baum gebaut), mit
einem leeren Ersatzmodul nach jedem Fehler, bis nichts mehr fehlt:

| Schritt | Fehler | Stelle |
|---|---|---|
| 1 | Cannot find module 'child_process' | `lib/server/registry/browserFetcher.js:35` |
| 2 | Cannot find module 'net' | `lib/utilsBundleImpl/index.js:12` (gebündeltes ws) |
| 3 | Cannot find module 'tls' | `lib/utilsBundleImpl/index.js:12` |
| 4 | Cannot find module 'zlib' | `lib/utilsBundleImpl/index.js:18` (pngjs) |
| 5 | `inherits(...)` scheitert | zlib braucht `Inflate`/`Deflate` als Konstruktoren |
| 6 | Cannot find module 'node:child_process' | `lib/utilsBundleImpl/index.js:30` |
| 7 | Cannot find module 'dns' | `lib/utilsBundleImpl/index.js:45` |
| 8 | Cannot find module 'constants' | `lib/utilsBundleImpl/index.js:189` |
| 9 | ReferenceError: performance is not defined | `lib/utils/isomorphic/time.js:28` |
| 10 | Cannot find module 'http2' | `lib/server/utils/network.js:42` |
| 11 | Class extends value is not a constructor | `lib/server/utils/happyEyeballs.js:50` (braucht `http.Agent` als Klasse) |

Zwei Dinge daran sind wichtig:

- Der Parser trägt playwright-core. Klassen, async/await, optionale Verkettung,
  Spread - alles läuft bis zum require der fehlenden Module durch. Die Lücke ist
  keine Sprachlücke.
- `worker_threads` wird gar nicht gebraucht. Die Zeile im README, der Treiber
  brauche "Node-Interna (worker_threads, ws, Streams)", ist an diesem Punkt zu
  pessimistisch; gemessen sind es die Module oben. `inspector` wird nur in
  Funktionen geladen, nicht beim Import, und fehlt deshalb nicht.

## Was Playwright wofür braucht

Drei Wege, drei verschiedene Bedarfe:

**launch (Chromium), der Standardweg.** `processLauncher.js:105-117` startet den
Browser mit `childProcess.spawn` und `stdio: ["ignore","pipe","pipe","pipe","pipe"]`;
`browserType.js:253-258` nimmt danach die Deskriptoren 3 und 4 als Transport;
`chromium.js:259` schaltet dafür `--remote-debugging-pipe` ein. Dazu kommen:
Ereignisse `error`, `close`, `exit` mit (Code, Signal), `readline` über stderr
(`processLauncher.js:40`), `process.on('exit'|'SIGINT'|'SIGTERM'|'SIGHUP')` und
`process.off`, `process.kill(-pid, "SIGKILL")` auf die Prozessgruppe
(`processLauncher.js:201`), `detached: true` (ebenda) und `spawnSync` nur im
Windows-Zweig für `taskkill` (`:194`).
Auffällig: dieser Weg braucht kein HTTP und keinen WebSocket. Der Verkehr läuft
über die zwei zusätzlichen Pipes.

**connectOverCDP, der Weg zu einem schon laufenden Browser.**
`chromium.js:87-88`: erst ein HTTP-GET auf `/json/version` (das kann kuhls
`http` schon), dann `WebSocketTransport.connect` aus dem gebündelten ws. Das
braucht echte Steckdosen: `net.Socket`, `tls.connect`, und im ws-Client
`permessage-deflate` über zlib.

**outofprocess (playwright als Treiberprozess).** `outofprocess.js:60` forkt
`cli.js` und spricht über stdin/stdout. Braucht `fork`, also IPC - den Teil würde
ich streichen, es gibt keinen Grund für kuhl, den Treiberprozess zu hosten.

## Was in kuhl fehlt, und wie groß das ist

| Teil | Warum | Größe |
|---|---|---|
| Live-Brücke (Goroutine -> Loop) | alles, was Ereignisse über Zeit liefert | klein bis mittel, Grundlage für alles andere |
| `child_process.spawn` in Go | Browser starten, Pipes 1-4 | mittel (Start, Stdio-Array, Ereignisse, kill auf Gruppe) |
| `readline` | Playwright liest stderr zeilenweise | klein (auf kuhls stream aufgesetzt) |
| `process.on`/`off`/`kill` | Signal- und Exit-Behandlung im Treiber | klein |
| Last-Gestalt von `net`, `tls`, `zlib`, `dns`, `constants`, `http2` | das ws-Bündel zieht sie beim Import; für launch müssen sie nur existieren, nicht arbeiten | klein, aber fummelig: falsche Gestalt bricht beim Laden |
| `http.Agent` als Klasse | `happyEyeballs.js:50` erbt davon | klein |
| globales `performance` | `utils/isomorphic/time.js:28` | winzig |
| echtes `net.Socket`/`tls.connect` | nur für connectOverCDP | groß, eigener Schritt |

## Beweis, dass die Brücke geht

Zwei Proben, gebaut mit kuhls goja-Versionen, Quelltext unter
`/root/.hermes/cache/scratch/loopbridge/` (`main.go`, `spawn/main.go`).

Probe 1: ein Goroutine schiebt drei Ereignisse per `RunOnLoop` in die Loop,
während JS auf ein Promise wartet. Ergebnis:

    resolved with: 3 chunks
    chunks: hello|world|bye
    timer fired while waiting: true

Probe 2: `sh -c "printf 'a\nb\nc\n'; sleep 0.05; exit 3"` über `os/exec`,
stdout zeilenweise per `RunOnLoop` als Ereignis, am Ende das Promise mit
Exitcode. Ergebnis:

    lines from child: a|b|c
    exit: 3 signal:
    timer still ticked: true

Damit ist belegt: Kindprozess plus Pipes plus Ereignisse plus Exitcode gehen in
goja, ohne an der Engine zu drehen. Was fehlt, ist der Rahmen in kuhl, nicht die
Möglichkeit.

## Konstrukte, geordnet nach Aufwand

**A. Nichts tun, Browser in Go bedienen.** kuhl spricht CDP schon heute
(`internal/browser/cdp`), chen und roderik auch. Playwright bringt Locators und
Auto-Wait; wenn es um "ein Harness bedient eine Seite" geht, ist das der
billigste Weg und der einzige, der die Grenze aus `AGENTS.md` unangetastet lässt.

**B. Brücke plus child_process in Go, launch über Pipes.** Der billigste Weg zu
echtem `chromium.launch()`, weil er ohne Steckdosen auskommt: die Last-Gestalten
von net/tls/zlib reichen, arbeiten müssen sie nicht. Dazu readline,
`process.on`/`kill`. Preis: ein Skript kann dann Programme starten.

**C. Nur connectOverCDP.** Braucht echte Sockets samt TLS und ws; net/tls wären
dann wirklich zu bauen, nicht nur ihre Gestalt. Mehr Arbeit als B und weniger
Funktion (kein launch, kein frisches Profil).

**D. Playwright extern in echtem Node, kuhl als Client.** Dann läuft Playwright
in seiner eigenen Welt, kuhl verbindet sich per ws. Braucht kein
child_process, aber echtes net/tls - also denselben Socket-Aufwand wie C, plus
einen Node daneben.

**E. Schmaler Haken `browser.launch()` und ein Patch an Playwright.** Hält die
Grenze, ist aber an die Playwright-Version gebunden; jeder Versionssprung kann
den Patch brechen. Nur sinnvoll, wenn man Playwright ohnehin festnagelt.

Innerhalb von B ist die Policy-Frage zu entscheiden: `spawn` mit Argumentliste,
ohne `shell`, mit einer Liste erlaubter Programme (das Chromium aus der
Playwright-Registry), passt zu akmesh. `spawn(cmd, {shell:true})` wäre genau das
Loch, das `AGENTS.md` ausschließt.

## Empfehlung

- Zuerst die Brücke, als eigener Schritt mit eigenem Test: `Options` bekommt
  einen Weg, aus einer Goroutine Ereignisse in die Loop zu legen, und ein Test
  beweist, dass ein Timer während des Wartens weiterläuft. Sie nützt auch für
  net und für alles andere Asynchrone; ohne sie ist jede Live-API ein Sonderfall.
- Danach child_process, aber als Policy: nur mit `Options.AllowProcesses` und
  einer Liste, ohne Shell. Default bleibt zu, wie heute.

Entschieden am 2026-12-07: die Playwright-Kompatibilitätsschicht wird gebaut,
der Entwurf mit Schichten L1 bis L7 liegt in `docs/playwright-kompat-schicht.md`.
Der eigene CDP-Weg (`internal/browser/cdp`, chen, roderik) bleibt daneben
bestehen und ist weiter der billigere Weg, wenn nur ein Browser gebraucht wird.

Was ich nicht getan habe: einen echten Playwright-Start implementiert. Die
Aufwandsangaben sind aus der gemessenen Modulliste und den Aufrufstellen
abgeleitet, nicht aus einem fertigen Lauf.
