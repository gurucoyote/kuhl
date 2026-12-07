# Vorabtests: Bruno-Dateien in kuhl ausführen

Stand 2026-12-07. Frage: trägt kuhl das, was ein Bruno-Runner braucht, bevor
jemand einen Parser schreibt? Drei Proben, jede gegen kuhl und gegen echtes
node, gleiche Ausgabe verlangt.

## 1. Chai als expect

Bruno nutzt Chai im BDD-Stil (`expect(res.status).to.equal(200)`). Geladen wurde
`chai@4.3.1/chai.js` von unpkg, die UMD-Fassung, per `require("./chai.js")`.

Geprüft und in beiden Laufzeiten gleich: `to.equal`, `to.deep.equal`,
`to.have.property(name, value)`, `to.be.true`, `to.include`, `to.have.lengthOf`,
`to.throw`, `to.be.a`, `to.have.nested.property`, `to.be.oneOf`.

Ergebnis: Chai 4 läuft unter kuhl unverändert, keine Anpassung nötig. Chai 5 ist
ESM und kommt nicht in Frage.

## 2. await in einem Skriptblock

Geprüft: `await` auf `setTimeout`, auf `fs.promises.readFile`, auf eine innere
async-Funktion. kuhl gibt dieselbe Reihenfolge aus wie node
(`order: timer,file true,inner 42`) und meldet `main settled`.

## 3. Chai in einem asynchronen Block

`test()` mit Chai-Aufrufen nach einem `await`: beide Laufzeiten zählen
`passes 1 fails 1`, und die absichtlich falsche Assertion meldet denselben Satz
(`expected 3 to equal 4`).

## 4. Mehrere Blöcke in einer Laufzeit

Für einen Runner zählt, ob pre-request, Request, tests und post-response
nacheinander mit gemeinsamem Zustand laufen können. Probe mit
`goja_nodejs/eventloop`: mehrere `loop.Run`-Aufrufe hintereinander teilen
`globalThis`, Timer aus einem Block laufen vor dem nächsten, und ein Promise aus
einem Block ist nach dessen `loop.Run` abgeschlossen (`asyncDone` ist im
folgenden Block `true`).

Was fehlt, ist keine Laufzeit-Änderung, sondern eine kleine API: `nodejs.Run`
führt genau ein Skript aus und beendet die Loop danach (`loop.Terminate`). Ein
`Session`-Typ mit `RunBlock` und `Close` wäre die Ergänzung, geschätzt 40 bis 60
Zeilen.

## Was das für die Schätzung heißt

Die beiden Risiken aus der Abschätzung sind weg: Chai trägt, `await` trägt, und
die Blöcke können sich eine Laufzeit teilen. Stufe 1 bleibt bei etwa einem
Arbeitstag; der unsichere Aufschlag für einen eigenen Matcher-Satz entfällt.

Offen und erst beim Bauen zu klären: ob verschachtelte Klammern im `body:json`
Block (der Textblock endet an der ersten Zeile, die nur `}` ist) mit einem
einfachen Zeilenleser sauber gehen, und wie `multipart-form` mit Dateien
abgebildet wird, das ist aber Stufe 2.

## Belege

Proben lagen unter `/root/.hermes/cache/scratch/` (chai.js, chai_probe.js,
await_probe.js, chai_async_probe.js) und sind nicht Teil des Repos; die
Ergebnisse oben sind die Ausgabe von kuhl und node.
