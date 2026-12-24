# Ziel-Linie Node 26 LTS: was gemessen ist und was fehlt

Stand 14. Dezember 2026. Zahlen aus `nodejs.org/dist/index.json` und dem
Release-Fahrplan der Node-Arbeitsgruppe, Fläche aus dem laufenden Binary.

## Die Linien

- v26.15.0, Codename Lithium: aktuelle stabile Linie UND Active LTS (LTS seit
  28.10.2026, Maintenance ab 20.10.2027, Support-Ende 30.04.2029)
- v24.24.0, Krypton: Maintenance-LTS (LTS seit 28.10.2025, Ende 30.04.2028)
- v22.24.0, Jod: Maintenance-LTS (LTS seit 29.10.2024, Ende 30.04.2027).
  `process.version` meldet hier 22.11.0, die erste LTS-Ausgabe dieser Linie.
- v27 existiert nur als Alpha; die Linie startet am 22.04.2027. Einen eigenen
  "Current"-Zweig gibt es im Moment also nicht.

## Warum die gemeldete Version nicht die Ziel-Linie ist

`process.version` ist für Pakete eine Weiche, nicht eine Information: sie wählen
daran ihren Codepfad. Wer 26 meldet, bekommt Code, der `require` von ESM,
`node:test` oder `fs.glob` voraussetzt. Die Nummer darf deshalb erst steigen,
wenn die Fläche da ist - in dieser Reihenfolge: Fläche bauen, gegen echtes node
derselben Linie vergleichen, dann die Nummer ziehen.

## Gemessen: was die Linie dokumentiert, was hier antwortet

`TestModuleSurfaceAgainstNode` liest `testdata/node26-modules.json` (die
`builtinModules` von node 26.15.0, erzeugt mit
`scripts/node-modules-snapshot.sh`) und vergleicht:

- 59 dokumentierte Kernmodule, 55 werden hier beantwortet
- offen: `cluster`, `domain`, `ffi`, `inspector/promises`, `repl`, `sea`,
  `test/reporters`, `trace_events`, `v8`, `wasi`

Der Test wird rot, wenn dieses Binary einen Namen beantwortet, den die
Ziel-Linie nicht kennt (so fiel `errors` auf: seit node 22 gibt es das Modul
nicht mehr, hier antwortete es trotzdem). Die Lücken selbst sind ein Bericht im
Testlog, kein roter Lauf - sonst wäre jeder Lauf rot, bis alles gebaut ist.

## Gebaut am 14. Dezember 2026, jeweils gegen echtes node verglichen

- `process.getBuiltinModule` (Kernmodul nachschlagen, ohne den Datei-Require)
- `util.parseArgs` (47 Fälle: lang, inline, kurz, gebündelt, multiple, default,
  `--`, strikt und locker, `allowNegative`, Prüfung der Konfiguration,
  Fehlercodes und -texte, tokens)
- `fs.glob`, `fs.globSync`, `fs.promises.glob` (mit `**`, `?`, Klassen,
  `{a,b}`, `exclude`, `withFileTypes`; die Promise-Form ist ein
  Async-Iterator wie in node)
- `WebSocket` als Global (Client, auf dem `http`-Upgrade-Weg: Handshake, Frames,
  Fragmente, Ping/Pong, sauberes Schließen)
- `node:test` (test/describe/it, verschachtelte Suiten, Haken auf jeder Ebene,
  Untertests, skip/todo, `t.plan`/`t.assert`/`t.signal`, `timeout`, Abbruch
  hängender Tests, verschachtelte TAP-Ausgabe wie node, Exitcode 1 bei
  Fehlschlag oder Abbruch; nur unter `node:test`, `require("test")` wird wie
  in node abgelehnt)

Verglichen gegen node 22.20.0 und 26.15.0, Ausgabe Zeile für Zeile gleich; für
`node:test` werden Testpunkte (Einrückung, Nummer, Name, SKIP/TODO), Zähler
und Exitcode der TAP-Ausgabe verglichen; YAML-Blöcke und Dauer nicht.

## Was als Nächstes dran wäre

1. `node:test/reporters` und `trace_events` (klein, aber von Werkzeugen gefragt)
2. `v8` (die Namen, die Pakete abfragen: `getHeapStatistics`, `cachedDataVersionTag`)
3. `repl` (nur die Fläche, die ein Skript prüft)
4. `cluster` und `wasi` bleiben offen: ohne echte Prozesse bzw. ohne WASI-Host.
   Der WebAssembly-Global läuft inzwischen auf wazero, aber ein WASI-Modul
   instanziiert nicht (die `wasi_snapshot_preview1`-Importe fehlen); eine
   Attrappe ist schlechter als eine ehrliche Absage.
5. Danach die gemeldete Version ziehen - 22 auf 24 auf 26, jede Stufe mit einem
   Skript, das unter echtem node derselben Linie dasselbe ausgibt
