# async-esm: Top-Level-await als Messprojekt

Ein minimales Node-Projekt, an dem das TLA-Ticket (kuhl-d9g) und der Entwurf
`docs/design/async-esm.md` gemessen werden. Keine Abhängigkeiten, keine
Installation, keine Schreibzugriffe außer dem normalen Prozesslauf.

## Was es zeigt

`config.mjs` hat Top-Level-await, eine lebende Variable `export let counter`,
eine Funktion `bump()` und einen Default-Export. `main.mjs` ist selbst ein
ESM-Hauptskript mit Top-Level-await, statischem Import von `config.mjs`,
einem Aufruf von `bump()` und einem abgewarteten dynamischen Import von
`dynamic.mjs`, das ebenfalls TLA enthält.

Damit hängt das Projekt an genau den Punkten des Entwurfs:

- ESM-Hauptskript mit TLA,
- statischer Import eines TLA-Moduls,
- live binding (`counter` nach `bump()`),
- `import()` eines TLA-Moduls,
- Reihenfolge: `start`, dann `ready`, dann die übrigen Zeilen,
- Gegenprobe: `require()` des TLA-Moduls muss mit
  `ERR_REQUIRE_ASYNC_MODULE` scheitern.

## Messung

Im Verzeichnis `examples/async-esm`:

    node main.mjs | diff -u expected-main.txt -
    node require-esm.cjs | diff -u expected-require.txt -

Gegen kuhl, sobald der async-ESM-Pfad steht (heute erwartet `main.mjs`
noch die TLA-Fehlermeldung des Loaders):

    ../../bin/kuhl main.mjs | diff -u expected-main.txt -
    ../../bin/kuhl require-esm.cjs | diff -u expected-require.txt -

Oder beide Fälle in einem Aufruf über das Prüfskript:

    sh check.sh node
    sh check.sh ../../bin/kuhl

Erwartete Ausgabe von `main.mjs` (byte-gleich zu `expected-main.txt`):

    start
    ready ready
    config ready
    counter 0
    counter after 1
    dynamic dynamic ready

Erwartete Ausgabe von `require-esm.cjs`:

    require ERR_REQUIRE_ASYNC_MODULE

Vor der Umsetzung von kuhl-d9g liefert `node` diese Ausgaben, während
`kuhl main.mjs` mit `ERR_REQUIRE_ASYNC_MODULE` beziehungsweise der
esbuild-Meldung zu Top-Level-await abbricht. Nach der Umsetzung müssen beide
Befehle dieselbe Ausgabe liefern wie `node`; der `require`-Fall bleibt in
beiden Laufzeiten ein Fehler mit demselben Code.
