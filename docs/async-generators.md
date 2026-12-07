# async generators: der Blocker und was dagegen hilft

Stand 2026-12-07. Alles hier ist gemessen, nicht angenommen; die Befehle stehen
dabei, damit es jemand nachfahren kann.

## Der Befund

goja parst `async function*` nicht:

    $ printf 'async function* g(){ yield 1; }\n' > /tmp/ag.js
    $ kuhl /tmp/ag.js
    SyntaxError: Async generators are not supported yet at /tmp/ag.js:1:6

Das ist kein Laufzeitfehler, sondern ein Parserfehler. Folge: eine Datei mit auch
nur einer async-generator-Stelle ist als Ganzes nicht ladbar, und das ist bei
einem gebuendelten Paket die ganze Bibliothek.

Konkret bei Playwright: `@sec-ant/readable-stream` (WHATWG-Streams, von
`playwright-core` gebuendelt) enthaelt genau eine solche Stelle:

    // node_modules/@sec-ant/readable-stream/dist/ponyfill/asyncIterator.js
    var a = Object.getPrototypeOf(
      Object.getPrototypeOf(
        async function* () {
        }
      ).prototype
    );

Sie dient nur dazu, den Prototyp des AsyncIterator zu holen. Trotzdem macht sie
das Buedel unparsbar.

Gemessen mit `playwright-core@1.65.2`: Laden bricht genau hier ab.
Mit `playwright-core@1.49.1`: laedt, `typeof chromium.launch` ist `function`.

## Warum es sich loesen laesst

esbuild kann async generators kleinschreiben. Derselbe Quelltext, drei Ziele:

    es2015  -> 0 Fehler, __async/__await-Helfer, normale Generatoren
    es2017  -> 0 Fehler, derselbe Weg
    es2022  -> unveraendert (async function* bleibt stehen)

Normale Generatoren (`function*`, `yield`) kann goja; nur die `async`-Variante
fehlt. Die Transpilation ersetzt genau die fehlende Form durch Code, den die
Engine schon versteht.

Gemessen an der echten 1.65-Installation:

    kpm/esbuild (Target ES2017) auf
      lib/utilsBundle.js
      lib/utilsBundleImpl/index.js
    danach:
    $ kuhl -e 'require("playwright-core").chromium.launch'
    loaded 1.65+es2017 function

`lib/coreBundle.js` gibt es in dieser Version nicht (die Datei heisst anders); die
beiden genannten reichen.

## Die Wege, in der Reihenfolge, in der ich sie empfehle

### 1. Transpilation beim Laden (der richtige Weg)

kpm traegt esbuild schon (`github.com/evanw/esbuild v0.28.2`) und benutzt es fuer
`--esm-compat` mit `Build`/`Bundle`. Der neue Schritt ist klein: eine Kopie der
Bibliothek, deren Bundles auf ES2017 transformiert werden, bevor kuhl sie sieht.

Zwei Wege, beide ehrlich:

- **kpm-Befehl** (`kpm vendor` bzw. `kpm build --target es2017` auf ein
  bestehendes Paket): schreibt die transformierten Dateien in ein Verzeichnis,
  das der Nutzer angibt. Die Installation in `node_modules` bleibt unangetastet;
  das ist wichtig, weil kpm dort harte Links in den Store legt (0444, root
  ignoriert das) - wer dort schreibt, verändert den Store und damit jede andere
  Installation.
- **Loader-Hook**: kuhl transformiert beim `require` in Erinnerung. Das kostet
  beim ersten Laden eines grossen Bundles spuerbar Zeit (utilsBundle.js ist
  3,3 MB) und macht aus einem Lesevorgang einen Parse-vorgang; als Standard
  abzulehnen, als Opt-in (`--transpile=es2017`) vertretbar.

Was der Weg nicht ist: ein Textersatz am Quelltext. `async function*` durch
`async function` zu ersetzen aendert Semantik und ist genau die Art Fix, die
hinterher still falsch rechnet.

### 2. Eine Version, die es nicht braucht

`playwright-core@1.49.1` laedt ohne Transpilation. Das ist der billigste Weg,
aber er pinnt die Kompatibilitaet auf einen Stand: jede Version ab der
Einfuehrung von `@sec-ant/readable-stream` faellt raus. Wer das tut, muss die
Grenze in der README nennen und einen Test haben, der sie meldet.

### 3. goja (nicht in unserer Hand)

Der Fehlertext sagt "not supported yet", also gibt es die Form dort noch nicht.
Ein Fork waere ein eigenes Projekt; ein Update hilft erst, wenn upstream es baut.
Nichts, worauf ein Plan warten sollte.

## Was der Befund fuer die Schichten heisst

- L5 (`require("playwright-core")` laedt) ist mit 1.49 erfuellt und mit 1.65 plus
  Transpilation ebenfalls.
- L7 (Abnahme am Produkt) haengt nicht mehr am Parser, sondern nur noch daran,
  dass der Start ueber die Pipes laeuft.
- `import(` fehlt goja ebenfalls (siehe `internal/nodejs/importfix.go`); das ist
  ein anderer, kleinerer Fall und dort geloest, weil die eine Stelle nur in einem
  Fehlerzweig steht.

## Nachtrag: was beim Transpilieren zu pruefen ist

- Die Transformierte Datei muss dieselbe Modulform behalten (CommonJS). esbuild
  `Transform` ohne `Format` tut das; `Build` mit `Format: "cjs"` explizit setzen.
- Die Quelle muss unveraendert bleiben, und der Hash der Kopie gehoert in den
  Bericht: sonst weiss niemand, welche Bytes gelaufen sind.
- `--target=es2017` ist eine Annahme darueber, was goja traegt. Belegt ist bisher
  nur: der Parser nimmt das Ergebnis an und das Modul laedt. Was erst zur Laufzeit
  auffaellt (etwa `for await`), ist ungeprueft und gehoert in L7.
