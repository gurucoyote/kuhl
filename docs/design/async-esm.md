# Async ESM: Top-Level-await und Modulgraph (Entwurf)

Status: entschieden und umgesetzt am 30.12.2026 (kuhl-d9g), Code in
`internal/nodejs/esmgraph.go`. Messprojekt: `examples/async-esm/`.

## Umgesetzt: was anders ist als im Entwurf

Der Entwurf unten bleibt als Begründung stehen. Wo er abweicht, gilt dies:

- Transform: weder eigener Scanner noch Parser-Abhängigkeit. esbuild mit
  `Format: ESModule` gibt jede Import- und Export-Anweisung als eigene Anweisung
  am Zeilenanfang aus und sammelt die Exporte in einer `export { ... }`-Liste;
  Template-Strings werden dabei gesenkt, also reicht kein String über eine Zeile.
  Der zweite Lauf ersetzt importierte Namen über `Define` durch einen Zugriff auf
  den Namensraum (`b` wird `__kuhlNs.m0.a`). esbuild beachtet dabei die
  Geltungsbereiche; „lokale Bindungen“ wie im Entwurf wären Kopien und nicht
  live.
- Zyklen: ein statischer Zyklus mit TLA ist kein Deadlock. Node 22.20.0 wertet
  ihn aus, weil ein Modul nicht auf eines wartet, das im selben Zyklus über ihm
  steht. Hängen bleibt nur ein `await import()` auf ein Modul, das auf den
  Aufrufer wartet; Node und kuhl enden dann mit Exitcode 13 und einer Warnung.
- Nur Graphen mit TLA nehmen den neuen Weg. Ob einer dabei ist, steht vor dem
  ersten Modulbody fest; die gelesenen Module laufen danach ohne zweites
  Umschreiben.
- Session.RunBlock brauchte keine Änderung: ein Block, der `import()`
  zurückgibt, wurde schon abgewartet.

Grenzen:

- Importiert ein TLA-Graph einen Namen, den ein Modul nicht exportiert, kommt der
  SyntaxError wie in Node vor dem ersten Body. Ausnahme: Das Modul reicht mit
  `export * from` ein CommonJS-Modul weiter; dann erst nach dessen Laden. Fehlende
  Namen aus CommonJS- und Kernmodulen sind `undefined`, wie bisher.
- Eine `.js`-Datei ohne `"type"`, die `module.exports` in einem String nennt,
  kein `import` oder `export` am Zeilenanfang hat und trotzdem TLA benutzt, gilt
  beim statischen Import als CommonJS; dann hilft der Name `.mjs`.
- thule-turnier als Realprobe steht noch aus.

## Anlass

kuhl schreibt ES-Module mit esbuild nach CommonJS um und lädt sie synchron
über den require-Pfad. Top-Level-await lehnt esbuild im CJS-Format ab, und
goja kennt await nur innerhalb einer async-Funktion. Gemessen: das alte
thule-turnier (SvelteKit 1.0.0-next, Vite 2) endet beim Laden der
Konfiguration an einem ESM-Modul mit Top-Level-await. SvelteKit 2.8 mit
Vite 5 kommt an dieser Stelle ohne TLA durch, braucht es aber für node-treue
Pakete allgemein. Vite 2 lädt eine ESM-Konfiguration mit
`new Function("file", "return import(file)")`; die Function-Umschreibung ist
bereits erledigt (kuhl-p28), offen bleibt die TLA-Auswertung selbst.

Entscheidung vom 30.12.2026: Weg 2, ein echter asynchroner ESM-Pfad im Lader.
kpm bleibt unverändert das Werkzeug für Installation, Vorab-Bau und
Bündelung; TLA ist Laufzeitsemantik und gehört in kuhl.

## Messprojekt

`examples/async-esm/` ist ein eigenständiges Node-Projekt ohne
Abhängigkeiten. Es deckt ab:

- ESM-Hauptskript mit Top-Level-await (`main.mjs`),
- statischer Import eines TLA-Moduls (`config.mjs`),
- live binding: `export let counter`, mutiert durch `bump()`,
- `import()` eines TLA-Moduls (`dynamic.mjs`),
- Reihenfolge der Ausgaben,
- Gegenprobe `require()` mit `ERR_REQUIRE_ASYNC_MODULE` (`require-esm.cjs`).

Gemessen am 30.12.2026 mit Node 24.18.1 und kuhl v0.8.0:

    cd examples/async-esm
    node main.mjs | diff -u expected-main.txt -     # leer, Exit 0
    node require-esm.cjs | diff -u expected-require.txt -  # leer, Exit 0
    ../../bin/kuhl main.mjs
    # require() cannot be used on an ESM graph with top-level await. Use import() instead.
    ../../bin/kuhl require-esm.cjs | diff -u expected-require.txt -  # leer, Exit 0

Nach der Umsetzung muss `kuhl main.mjs` byte-gleich zu `node main.mjs` sein
und der require-Fall weiter den Fehlercode liefern. Das Projekt ist die
erste Abnahme, ersetzt aber die zusätzlichen Fixtures unten nicht.

## Nicht Ziel

- kpm bekommt keinen Modulauswerter und keine TLA-Transpilation.
- require() eines ESM-Moduls mit TLA wird weiter mit
  ERR_REQUIRE_ASYNC_MODULE abgelehnt, wie in Node.
- Keine echten Threads, kein Worker, keine Änderung an CommonJS-Modulen.
- Kein vollständiger node-Loader (keine Loader-Hooks, kein `--experimental-*`).

## Ist-Zustand im Lader

- `internal/nodejs/esm.go`: `toCommonJS` entscheidet Format und schreibt ESM
  mit `transformESM` (esbuild, Format CommonJS, Ziel ES2017) um. TLA endet in
  `ERR_REQUIRE_ASYNC_MODULE`; `import.meta` ist als Define gesetzt;
  `fixAsyncGeneratorProbe` und `fixESMHelpers` laufen über den Output.
- `internal/nodejs/modules.go`: `loadFile` cacht Module, ruft `toCommonJS`,
  `runModule`/`compileModuleAs` und baut für ESM einen Namespace mit
  Accessor-Gettern; `requireForMode(dir, true)` nimmt die import-Bedingung
  für statische Importe in ESM-Output, `requireFor` bleibt bei
  require-Bedingungen. `moduleSystem.resolveMode` und
  `exports.resolveExportsMode` kennen beide Bedingungslisten.
- `internal/nodejs/importfix.go`: `import()` wird zu `__kuhlImport` und löst
  über `loadMode(..., true)` auf; je Modul ist `__kuhlImport` an das
  Verzeichnis gebunden; Ergebnis ist ein Namespace; `new Function` wird im
  Body umgeschrieben.
- `internal/nodejs/runtime.go`: Hauptskript wird als CJS oder ESM in eine
  Funktion gewrappt; ESM-Hauptskript bekommt `__kuhlDir` und
  `requireForMode(dir, true)`; Promise-Schleife und Keep-Timer sind der
  vorhandene Mechanismus, auf dem asynchrone Auswertung aufsetzen kann.
- CommonJS-Pfad und `require()` sind synchron; `import()` liefert heute ein
  Promise, das nach dem synchronen Laden bereits erfüllt ist.

## Soll-Bauform

### 1. Modulrekord

Der bisherige `cache map[string]*goja.Object` bleibt für Kompatibilität
(`require.cache`). Daneben kommt je Modul ein Rekord, zunächst als eigene
Struktur in `internal/nodejs` (Vorschlag: `esmrecord.go`):

    type esmRecord struct {
        key        string           // absoluter Pfad
        filename   string
        status     esmStatus        // unlinked, linking, linked, evaluating, evaluated, errored
        namespace  *goja.Object     // Getter-Namespace, ab linking sichtbar
        evaluation *goja.Promise    // Promise der Auswertung
        err        error
        deps       []*esmRecord     // statische Importe in Quellreihenfolge
        imports    []esmImport      // lokale Namen -> (Modul, exportierter Name)
        exports    map[string]string
    }

Für CommonJS-Module entsteht kein Rekord; sie werden bei Bedarf als
Abhängigkeit eines ESM-Moduls über den vorhandenen require-Pfad geladen und
in einen Namespace gewrappt (wie heute im `importSpec`).

### 2. Transform mit Top-Level-await

Der Transform ist die einzige echte offene Bauentscheidung und der erste
Messschritt. Vorschlag: zwei Stufen, damit esbuild die Sprachsenkung bleibt:

Stufe A: Normalisierung mit esbuild `Format: ESNext`, `Target: ESNext`
(TypeScript, JSX, Formatvereinheitlichung; TLA bleibt stehen, weil esbuild
TLA in ESM-Output nicht anfasst). Ergebnis ist die Modulquelle in ES-Form.

Stufe B: eigener, enger Top-Level-Transform nur auf Deklarationsebene:

- statische `import`-Deklarationen sammeln und aus dem Body nehmen:
  `import x from "m"`, `import {a as b} from "m"`, `import * as ns from "m"`,
  `import "m"`, Kombinationen; `import(...)` bleibt dynamisch und wird bereits
  von `rewriteDynamicImport` umgeschrieben.
- `export`-Formen einsammeln und in Zuweisungen/Getter auf den Namespace
  verwandeln: `export const/let/var/function/class`, `export default`,
  `export {a as b}`, `export * from`, `export * as ns from`. Re-Exports
  werden zu Import + Getter; fehlende Namen sind Link-Fehler wie in Node.
- Modulbody in `async function (__kuhlExports, __kuhlImport, ...) { ... }`
  legen; die gesammelten Importe werden vor dem Body abgewartet und als
  lokale Bindungen bereitgestellt; Exporte schreiben in Getter-Quellen.

Danach Stufe C: esbuild-Transform auf die async-Funktion mit `Target: ES2017`
und den vorhandenen Helfer-Fixes (`fixESMHelpers`, `fixAsyncGeneratorProbe`).
Jetzt ist `await` kein Top-Level-await mehr, sondern ein await in einer
async-Funktion, daher akzeptiert esbuild CJS/ES2017; async generators werden
dort wie heute gesenkt.

Offene Messung vor dem Bau: Reicht ein Top-Level-Scanner für die
Import/Export-Formen (Deklarationen stehen immer auf Zeilenanfang, Strings
und Kommentare müssen übersprungen werden) oder ist ein JS-Parser als
Abhängigkeit nötig? Kein Textersatz innerhalb von Ausdrücken; die Messung
schreibt ein kleines Fixture mit allen Formen und vergleicht das Ergebnis
gegen Node.

### 3. Link-Phase

1. Quelle lesen, Format bestimmen (`declaredFormat`), für ESM Rekord anlegen
   und in den Zustand `linking` setzen.
2. Stufe-A-Transform; statische Importe auflösen: relative/absolute Pfade,
   file-URL, Query, bare Pakete mit `resolveMode(..., importConditions=true)`
   (dieselbe Auflösung wie heute für ESM). Fehlt ein Paket oder verweigert
   exports den Pfad, ist das ein Link-Fehler wie in Node.
3. Abhängigkeiten rekursiv linken. Ist eine Abhängigkeit `linking` (Zyklus),
   wird ihr leerer Namespace bereits verbunden und ihre Auswertung später
   abgewartet; kein Fehler für erlaubte Zyklen ohne TLA.
4. Exporte als Accessor-Getter auf `namespace` definieren; Werte kommen aus
   den lokalen Zellen des Moduls. `export default` ist ein normaler Name
   `default`. `export * from` exportiert keine `default`-Bindung.
5. Nach dem Linken: Zustand `linked`; Fehler setzen alle betroffenen Module
   auf `errored` und behalten die Ursache.

### 4. Evaluate-Phase

- Ein Modul im Zustand `linked` startet `evaluate`: Zustand `evaluating`,
  die kompilierte async-Funktion wird aufgerufen, ihr Rückgabewert ist ein
  Promise; dieses wird mit `evaluation` verbunden und beim Abschluss auf
  `evaluated` gesetzt.
- Vor dem eigenen Body werden die `evaluation`-Promises der statischen
  Abhängigkeiten in Quellreihenfolge abgewartet. Bei einem Zyklus wartet ein
  Modul auf den bereits gestarteten Job des anderen; ein gegenseitiges
  Warten mit TLA ist ein Deadlock wie in Node und wird nicht aufgelöst.
- Ein Fehler beim Linken oder in einer Abhängigkeit lehnt die eigene
  `evaluation` mit demselben Fehler ab; ein späterer `import()`-Aufruf
  bekommt denselben Fehler, nicht einen neuen Lauf.
- Der Namespace bleibt derselbe; Getter liefern ab `evaluating` den aktuellen
  Stand, uninitialisierte `let`-Bindungen werfen wie in Node einen
  ReferenceError (temporal dead zone).

### 5. Aufrufwege

- `import()`: `importSpec` löst auf, linkt (synchron), startet bei Bedarf die
  Auswertung und liefert ein Promise, das nach `evaluation` erfüllt. Für
  CommonJS bleibt das heutige Verhalten. Fehler werden wie heute als
  JS-Fehler mit `code` abgelehnt (`ERR_MODULE_NOT_FOUND`,
  `ERR_PACKAGE_PATH_NOT_EXPORTED`, `ERR_REQUIRE_ASYNC_MODULE`).
- ESM-Hauptskript: der Lader startet die Auswertung; die CLI darf erst
  beenden, wenn das `evaluation`-Promise erfüllt oder abgelehnt ist. Dafür
  denselben Promise-/Keep-Timer-Mechanismus benutzen, den `fetch` heute
  nutzt, statt die Loop manuell zu pumpen. Ablehnung im Hauptjob: Meldung auf
  stderr, Exitcode 1.
- `require()`: bleibt synchron. Trifft es ein ESM-Modul mit TLA (auch
  transitiv im statischen Graph), wirft es `ERR_REQUIRE_ASYNC_MODULE` mit
  dem Pfad, bevor irgendein Body läuft. ESM ohne TLA kann weiter den
  heutigen Transform-Weg nehmen; die Erkennung „TLA im Graph“ muss vor dem
  Auswerten entschieden werden.

### 6. Einbindung in den bestehenden Lader

- `loadFile` verzweigt künftig: ESM mit TLA -> async-Pfad; ESM ohne TLA ->
  bestehender Transform-Weg (damit bleibt das Verhalten aller bisherigen
  Tests unverändert). Alternativ kann der async-Pfad auch ESM ohne TLA
  übernehmen, soll aber erst nach grünen Tests umgestellt werden.
- `runtime.go` und `session.go`: ESM-Hauptskript darf ein Promise als
  Auswertung zurückgeben; Session.RunBlock muss darauf warten und Fehler an
  den Aufrufer geben. Keine Änderung für CommonJS-Hauptskripte.
- `requireForMode` bleibt für statische Importe zuständig; die async-Auswertung
  benutzt dieselbe Auflösung und dieselbe Bedingungsliste.

## Umsetzungsreihenfolge

1. Messung/Prototyp Transform (eigenes kleines Ticket vor d9g): Fixture mit
   allen Import/Export-Formen und TLA, esbuild Stufe A/C, Vergleich mit Node.
   Ergebnis: Scanner-Entscheidung und ein Transform-Prototyp im Scratch.
2. Modulrekord und Link-Phase für ESM ohne Verhaltensänderung am bestehenden
   synchronen Pfad (Tests: bestehende ESM-Tests plus neue Link-Fixtures).
3. Async-Evaluate für `import()` und ESM-Hauptskript; `require()`-Ablehnung
   mit `ERR_REQUIRE_ASYNC_MODULE`; das Messprojekt `examples/async-esm` als
   erster grüner Lauf.
4. Live bindings, Zyklen, Fehlerfälle und Eventloop-/Session-Ende; volle
   Testmatrix gegen Node.
5. thule-turnier als Realprobe, sobald der andere Agent den Baum frei gibt;
   bis dahin genügt ein Fixture in Vite-2-Form (`new Function` plus
   TLA-Konfiguration).
6. README unter „Groß“ fortschreiben: `import.meta` und TLA erledigt, mit
   Verweis auf dieses Dokument und die Kommandos des Messprojekts.

## Abnahme und Tests

Das Messprojekt `examples/async-esm` muss nach Punkt 3 beide Befehle wie
Node ausgeben (siehe README dort; `expected-main.txt` und
`expected-require.txt` sind die Sollwerte). Zusätzlich als Go-Tests:

1. ESM-Hauptskript mit `await` auf einen Timer: Ausgabe und Exitcode gegen
   Node, inklusive Reihenfolge `start` vor `ready`.
2. `import()` eines TLA-Moduls liefert ein Promise, das erst nach dem await
   erfüllt; zwei Module über eine gemeinsame Abhängigkeit haben die
   Auswertungsreihenfolge von Node.
3. `require()` desselben Moduls wirft `ERR_REQUIRE_ASYNC_MODULE`; ein
   transitiv von TLA abhängiges Modul ebenfalls.
4. Zyklus ohne TLA funktioniert wie bisher; Zyklus mit TLA wird als Deadlock
   nicht still erfolgreich (Test mit Timeout und Fehlermeldung).
5. `export let` wird nach einem await beim Importierenden als neuer Wert
   gelesen; `export default`, `export * from`, `export * as ns from`,
   Re-Export mit Umbenennung und fehlender Exportname geprüft.
6. Ablehnung im Hauptmodul ergibt Exitcode 1 und Fehlermeldung; eine
   abgefangene `import()`-Ablehnung läuft weiter; ein zweiter Import desselben
   fehlerhaften Moduls bekommt denselben Fehler.
7. `import.meta` (url, filename, dirname) hat in async ausgewerteten Modulen
   dieselben Werte; `new URL` gegen `import.meta.url` bleibt korrekt.
8. CommonJS- und ESM-Module ohne TLA verhalten sich wie vor dem Umbau
   (bestehende `TestSameAsRealNode`-Skripte, sofern die lokale Node-Version
   die Vergleichsbasis wie gewohnt liefert).

## Risiken und Grenzen

- Ein Modulgraph mit TLA kann bei Zyklen hängen; Timeout der Session und
  klare Fehlermeldung müssen greifen, statt die Loop endlos laufen zu lassen.
- Live bindings dürfen nie als Kopie in den Namespace wandern; der Test mit
  `export let` nach `await` ist der Wächter.
- Der Top-Level-Transform darf keine dynamischen Importe oder
  `import.meta` in Strings/Kommentaren antasten; vorhandene Tests für
  `rewriteDynamicImport` und `import.meta` bleiben Pflicht.
- goja kann async generators nicht parsen; Stufe C muss die vorhandene
  esbuild-Senkung samt Prototyp-Probe weiter anwenden.
- Der async-Pfad darf den synchronen CommonJS-Alltag nicht verlangsamen:
  TLA-Erkennung erst im ESM-Pfad, nur betroffene Graphen bezahlen den
  Modulrekord.
- Die lokale Node-Version auf dem Entwicklungsrechner (24.18.1) weicht von
  kuhls gemeldeter 22.11.0 ab; Vergleichstests müssen die Node-Basis nennen,
  die sie tatsächlich gemessen haben.

## Offene Fragen (in der Messticket-Stufe zu klären)

- Eigener Top-Level-Scanner oder Parser-Abhängigkeit? (Empfehlung: erst
  Scanner-Prototyp mit allen Formen, nur bei Lücken Parser.)
- Soll `import()` eines ESM-Moduls ohne TLA künftig denselben async-Pfad
  benutzen oder bis nach der ersten grünen Abnahme den synchronen Weg
  behalten?
- Verhält sich ein ESM-Hauptskript mit TLA beim Beenden wie Node (offene
  Timer halten den Prozess, abgelehnter Job Exit 1), oder braucht die CLI
  einen eigenen Exit-Pfad? Vor dem Bau mit einem kleinen Probe-Skript messen.
