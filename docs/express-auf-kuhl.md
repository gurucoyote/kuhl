# express und ws unter kuhl: was läuft, und wo es klemmt

Stand 10.12.2026. Gemessen unter kuhl mit express 4 und 5 sowie ws, ohne
Shims: die Pakete werden unverändert geladen und bedient.

Was dafür in kuhl stecken musste, steht im README: ein http-Server auf Go's
net/http, `upgrade` für WebSockets, querystring, `http.METHODS` und
`STATUS_CODES`, `Error.captureStackTrace`. Diese Seite beschreibt den Umgang
damit, nicht die Innenseite.

## express

    npm install express          # oder: kpm add express
    kuhl examples/express-demo.js
    # in einem zweiten Terminal:
    curl -s http://127.0.0.1:<port>/
    curl -s http://127.0.0.1:<port>/user/42
    curl -s -X POST -H 'content-type: application/json' -d '{"a":1}' \
         http://127.0.0.1:<port>/echo

Erwartet: `root`, ein JSON mit id und user-agent, und `{"got":{...}}` mit 201;
alles andere 404 `nope`. `express.json()` liest den Body über den Strom von
IncomingMessage, Routen mit Parameter, `res.json`, `res.status`, die
404-Middleware: das läuft alles.

## ws

    npm install ws
    kuhl examples/ws-server.js            # druckt seinen Port
    kuhl examples/ws-client.js <port>     # got hello, dann got echo:hi

`new WebSocket.Server({port, host})` verbindet sich über das
`upgrade`-Ereignis von `http.createServer`, schreibt seine 101 selbst und
übernimmt danach den Socket; Go fasst ihn nicht mehr an. Dieselbe Bibliothek
läuft auch als Client gegen einen Server unter node.

## Zwei Fallen, die Zeit gekostet haben

- `node:<name>` findet nur Kernmodule. Ein userland-Paket namens
  `querystring` wird für `require("querystring")` gefunden, für
  `require("node:querystring")` nicht. Wer ein Paket nachbildet, muss es auch
  unter `node:` erreichbar machen, sonst bricht der zweite Pfad.
- Ein echtes `app.listen` hält den Prozess offen, in kuhl wie in node. Ein
  Messlauf endet deshalb nicht von selbst: den Server im Skript schliessen
  oder mit `timeout` fahren. Ein Skript, das den Port auf stdout druckt und
  dann wartet, ist für Prüfungen von außen die bequemste Form.

## Was nicht da ist

- Kein Unix-Socket für `listen(path)`; nur TCP-Ports.
- Ein gesetzter `statusMessage` geht nicht in die Statuszeile, Go schreibt
  seinen Text.
- HTTP/1 ohne Pipelining und ohne eigenen Agent mit Verbindungspool; der
  Client wartet den Antwortkopf in einer Goroutine ab, Anfragen laufen
  parallel.
