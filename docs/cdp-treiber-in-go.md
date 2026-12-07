# nodriver, die Node-Nachbarn und der Go-Weg: was kuhl davon hat

Stand: 2026-12-07. Erste Frage war "cdp nodriver für Node", die zweite "ist ein
Go-Port interessant". Hier stehen die Messungen zu beiden; kein Code.

## Befund 1: nodriver gibt es für Node nicht

- Die npm-Registry kennt kein Paket `nodriver`, `cdp-nodriver`, `zendriver`
  oder `nodriver-node` (Abfrage am 2026-12-07, HTTP 404).
- nodriver (ultrafunkamsterdam) ist eine Python-Bibliothek, der Nachfolger von
  undetected-chromedriver. Eine Node-Fassung existiert nicht, auch nicht
  inoffiziell als Port.

Was es in Node stattdessen gibt, und was das jeweils ist:

- `chrome-remote-interface` (MIT, 0.34.0): dünner CDP-Client, kein
  Browserstart, kein Stealth. Konzeptionell am nächsten an dem, was nodriver
  intern tut.
- `@scalebrowser/sdk` (1.3.0): nennt sich selbst "nodriver-style, not
  Playwright" - aber es ist ein Client für einen REST-Daemon plus eine
  CDP-Ebene, also ein zusätzlicher Dienst, kein Ersatz für nodriver.
- `puppeteer-extra` mit dem Stealth-Plugin: anderer Bau (eigene Browser-Steuerung
  plus JS-Patches), nicht CDP-roh.

## Befund 2: was diese Node-Pakete brauchen, gemessen

Unter kuhl (aus diesem Baum gebaut), mit dem echten Paket installiert:

- `require("chrome-remote-interface")` bricht bei `dns` ab (index.js lädt es
  beim Import). Danach kommt `net`, dann über das mitgelieferte ws: `tls`,
  `crypto`, `stream`, `http`, `https`, `url`, `util`, `zlib`, `querystring`.
  `querystring` fehlt in kuhl ebenfalls (eigene Abfrage: "Cannot find module
  'querystring'").
- `require("@scalebrowser/sdk")` bricht bei `net` ab. Dazu braucht es die
  Globale `fetch`, `WebSocket` und `TextDecoder`, die kuhl nicht hat.

Beide Wege stehen also auf echten Steckdosen, nicht auf Pipes. Für den
Playwright-Plan heißt das: L1 bis L5 reichen ihnen nicht. L5 ist ausdrücklich
eine Lade-Gestalt, die beim Verbinden wirft; erst L6 (echtes net/tls) macht
einen dieser Clients lauffähig. Und auch dann fehlt noch, was in keinem Ticket
steht: `querystring`, echtes `zlib` oder ein zlib, das nicht wirft,
`TextDecoder`, und die Globale `fetch` und `WebSocket`.

## Befund 3: Lizenz - der Grund, nicht zu portieren

- nodriver: AGPL-3.0 (LICENSE.txt im Repository, geprüft).
- kuhl: BSD-3-Clause.

Ein Port von nodriver-Code würde kuhl unter die AGPL zwingen. Ein Nachbau nach
Verhalten (wie bei der Playwright-Schicht geplant: wir übernehmen keinen Code)
ist davon nicht betroffen. Wenn jemand "Go-Port" sagt, muss also zuerst klar
sein, ob Code übernommen oder Verhalten nachgebaut wird - nur das Zweite ist für
ein BSD-Projekt offen.

## Befund 4: was es in Go schon gibt

- `go-rod/rod`: MIT. Eigener Launcher, startet Chrome selbst, spricht CDP.
  Bringt Stealth-Schalter im Launcher mit.
- `chromedp/chromedp`: MIT. Ebenfalls eigener Start und CDP, kein Stealth.
- `smegg99/unrevealed`: MIT, jung (2026). Stealth für rod: Startflags plus
  Injektionen über `Page.addScriptToEvaluateOnNewDocument`, dazu optional ein
  gepatchter ChromeDriver. Inspiriert von `carl0smat3us/undetected`, also der
  nodriver-Familie.

Ein "nodriver für Go" muss man also nicht erfinden; es gibt die Bausteine, nur
nicht als ein Paket mit nodrivers API.

Für kuhl ist ein fremdes CDP-Paket trotzdem der teurere Weg: kuhl hat
`internal/browser/cdp` mit eigenem WebSocket und einer Seiten-Ebene (goto,
text, html, eval, ax, click, fill, screenshot), geteilt mit suntoad. Ein
zusaetzliches Modul brächte einen zweiten CDP-Stapel und neue Abhängigkeiten
(rod zieht einiges) in ein Modul, das heute nur goja, esbuild und x/sys kennt.

## Befund 5: was kuhl schon kann - und was genau fehlt

Gemessen am 2026-12-07 auf diesem Host:

1. Chromium mit `--remote-debugging-port=0 --user-data-dir=<profil>` gestartet
   (von der Shell, nicht von kuhl). Chrome schreibt `<profil>/DevToolsActivePort`
   mit zwei Zeilen: Port (45793) und `/devtools/browser/<id>`. Das ist der
   Mechanismus, den nodriver zum Finden des Endpunkts benutzt.
2. `require("browser").attach("http://127.0.0.1:45793")` unter kuhl, dann
   `goto` auf eine data-URL: `title: Probe`, `text: hallo`, `eval("1+1")` gleich
   2, Exit 0.

Damit ist die Attach-Hälfte eines nodriver-artigen Treibers in kuhl vorhanden
und an einem echten Chromium belegt. Es fehlt die andere Hälfte: das Starten.

Was ein Launcher in Go braucht, ist überschaubar: exec des Browsers mit
Argumentliste und Profilverzeichnis, warten auf `DevToolsActivePort`, Endpunkt
daraus bauen, `Attach`. Dazu Profil-Aufräumen, ein Zeitlimit fürs Warten und
die Startflags. Grob 150 Zeilen in `internal/browser/cdp`, ohne neue
Abhängigkeit, ohne `child_process` im Skript, ohne Policy-Öffnung und ohne L6.

## Und das Stealth?

Das steckt nicht in der Bibliothek, sondern an drei Stellen: in den Startflags
(etwa `--disable-blink-features=AutomationControlled`, kein
`--enable-automation`), darin, welche CDP-Aufrufe man sendet (kein
`Runtime.enable` beim Start, das ist ein bekannter Erkennungspunkt), und in
wenigen Injektionen vor dem Laden der Seite. Alles drei ist in Go machbar und
in unrevealed nachlesbar (MIT). Gemessen habe ich die Wirkung nicht; das wäre
ein eigener Auftrag mit einem Fingerprint-Test als Beleg.

## Empfehlung

- Für "nodriver-artige Arbeit in kuhl" ist der Go-Launcher der kurze Weg und
  passt zur Grenze aus `AGENTS.md`: der Treiber lebt im Host, das Skript redet
  nur mit dem Host.
- Die Playwright-Schicht bleibt für Playwright-Skripte sinnvoll; sie braucht
  keinen Launcher, weil Playwright selbst startet - über Pipes, ohne Sockets.
- L6 bleibt der Preis dafür, dass ein fremder JS-Client mit eigenen Sockets
  läuft (chrome-remote-interface, @scalebrowser/sdk). Wenn das nicht gebraucht
  wird, ist L6 die teuerste Schicht für den geringsten Nutzen.
- Fehlt ein Ticket für `querystring`, echtes `zlib`, `TextDecoder`, `fetch` und
  `WebSocket`; ohne die läuft auch mit L6 kein Node-CDP-Client.

## Nicht gemessen

- rod und chromedp habe ich nur an Lizenz und README gelesen, nicht gebaut.
- Die Stealth-Wirkung gegen Fingerprinting ist nicht geprüft.
- Ob kuhl einen Chromium auf diesem Host selbst starten kann, ist offen: der
  Playwright-Chromium-Build läuft hier nicht (fehlendes `posix_fallocate64`,
  glibc-Build auf musl), das Alpine-Chromium unter /usr/bin/chromium läuft.
