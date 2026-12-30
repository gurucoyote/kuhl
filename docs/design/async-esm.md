# Async ESM: Top-Level-await und Modulgraph (Entwurf)

Status: entschieden am 30.12.2026, Umsetzung offen (kuhl-d9g).

## Anlass

kuhl schreibt ES-Module mit esbuild nach CommonJS um und lädt sie synchron
über den require-Pfad. Top-Level-await lehnt esbuild im CJS-Format ab, und
goja kennt await nur innerhalb einer async-Funktion. Gemessen: das alte
thule-turnier (SvelteKit 1.0.0-next, Vite 2) endet beim Laden der
Konfiguration an einem ESM-Modul mit Top-Level-await. SvelteKit 2.8 mit
Vite 5 kommt an dieser Stelle ohne TLA durch, braucht es aber für node-treue
Pakete allgemein.

Entscheidung: Weg 2 aus der Besprechung vom 30.12.2026, ein echter
asynchroner ESM-Pfad im Lader. kpm bleibt unverändert das Werkzeug für
Installation, Vorab-Bau und Bündelung; TLA ist Laufzeitsemantik und gehört
in kuhl.

## Nicht Ziel

- kpm bekommt keinen Modulauswerter und keine TLA-Transpilation.
- require() eines ESM-Moduls mit TLA wird weiter mit
  ERR_REQUIRE_ASYNC_MODULE abgelehnt, wie in Node.
- Keine echten Threads, kein Worker, keine Änderung an CommonJS-Modulen.

## Modulrekord

Jedes geladene Modul bekommt einen Zustand:

- key (absoluter Pfad), filename, format (cjs oder esm)
- status: unlinked, linking, linked, evaluating, evaluated, errored
- namespace: das Modulobjekt, dessen Benutzer nur über Getter lesen
- evaluation: Promise der Auswertung, Fehler darin bleibt gespeichert

Der bestehende cache hält weiter das module-Objekt; der Status liegt daneben.
CommonJS-Module behalten ihren synchronen Pfad.

## Link-Phase

Für ein ESM-Modul:

1. Quelle lesen und mit esbuild in ES-Modul-Form normalisieren (Syntax,
   TypeScript, JSX; Format ESNext, Ziel ES2017 wo möglich, TLA bleibt stehen).
2. Statische import-Deklarationen sammeln: Spezifizierer, Bindung lokaler
   Namen an exportierte Namen, Seiteneffekt-Importe.
3. Jede Abhängigkeit auflösen (Import-Bedingung in exports, wie heute für
   ESM) und rekursiv linken. Zyklen sind erlaubt: ein Modul im Zustand
   linking wird mit seinem noch leeren Namespace verbunden.
4. Exporte als Getter auf dem Namespace anlegen (live bindings), inklusive
   export default, export { a as b }, export * from und export * as ns from.
   Fehlende Namen sind ein SyntaxError beim Linken, wie in Node.
5. Modulbody wird in eine async-Funktion gelegt. Statische Importe werden
   vor dem Body abgewartet und über den Namespace der Abhängigkeit gebunden;
   export-Deklarationen werden zu Zuweisungen an die Getter-Quellen.

Offene Bauentscheidung im ersten Teilschritt: esbuild kann import/export
nicht nach CJS umschreiben, solange TLA im Body steht. Zu messen ist, ob die
Normalisierung mit Format ESNext plus ein eigener, enger Import/Export-
Transform auf Top-Level-Ebene ausreicht (Deklarationen und export-Listen
sind dort regelmäßig) oder ob dafür ein JS-Parser als Abhängigkeit nötig ist.
Erst messen, dann entscheiden; kein Textersatz mitten im Ausdruck.

## Evaluate-Phase

- Modul im Zustand linked: evaluation starten; Status evaluating. Die
  async-Funktion wird aufgerufen und liefert ein Promise; es wird mit dem
  Promise des Moduls verknüpft.
- Abhängigkeiten werden in Import-Reihenfolge ausgewertet, bevor der eigene
  Body läuft; bei einem Zyklus wartet ein Modul auf den bereits laufenden
  Job des anderen.
- Fehler einer Auswertung setzen das Modul auf errored und lehnen alle
  abhängigen und späteren Aufrufe mit demselben Fehler ab.
- Der Namespace ist ab dem evaluating sichtbar und füllt sich mit den
  Gettern; uninitialisierte bindings werfen ReferenceError, wie Node.

## Aufrufwege

- import(): löst auf, linkt, startet die Auswertung und liefert ein Promise,
  das nach dem evaluation-Promise erfüllt. Für CommonJS bleibt das heutige
  Verhalten (Namespace um module.exports).
- ESM als Hauptskript: die CLI startet die Auswertung und wartet über die
  bestehende Promise-/Keep-Timer-Schleife, bevor sie den Prozess beendet.
  Ein abgelehnter Hauptjob endet mit Exitcode 1 und der Fehlermeldung.
- require(): bleibt synchron. Trifft es ein ESM-Modul, das TLA enthält
  (auch transitiv), wirft es ERR_REQUIRE_ASYNC_MODULE mit dem Pfad; ohne TLA
  bleibt der heutige Transform-Weg. Das ist zugleich der Kompatibilitätsweg
  für Bibliotheken, die require(esm) erwarten.

## Fehler und Grenzen

- TLA in einem Zyklus, der sich gegenseitig erwartet, ist ein Deadlock wie
  in Node; er wird nicht heimlich aufgelöst. Ein Timeout der Session muss
  den Lauf beenden können.
- import.meta bleibt pro Modul gesetzt (url, filename, dirname); bei der
  async-Auswertung dieselben Werte.
- Live bindings müssen auch durch import() sichtbar bleiben; ein Wertekopieren
  am Anfang ist der Fehler, den der Test mit export let abfängt.

## Tests (Abnahme)

1. ESM-Hauptskript mit await auf einem Timer druckt danach eine Zeile;
   Ausgabe und Exitcode gegen node.
2. import() eines Moduls mit TLA liefert ein Promise, das erst nach dem
   await erfüllt; Reihenfolge zweier Module über eine Abhängigkeit stimmt.
3. require() desselben Moduls wirft ERR_REQUIRE_ASYNC_MODULE.
4. Zyklus ohne TLA funktioniert wie heute; Zyklus mit TLA wird als Deadlock
   nicht still erfolgreich beendet.
5. export let wird nach einem await von einem importierenden Modul als
   neuer Wert gelesen; export default und export * from geprüft.
6. Ablehnung im Hauptmodul ergibt Exitcode 1 und die Fehlermeldung; eine
   abgefangene Ablehnung im import() läuft weiter.
7. thule-turnier als Realprobe, sobald dessen anderer Agent den Baum frei
   gibt; bis dahin genügt ein eigenes Fixture mit Vite-2-Form
   new Function('file','return import(file)') plus TLA-Konfiguration.

## Reihenfolge

1. Messung/Prototyp für den Import/Export-Transform mit TLA in goja
   (kleines Skript, kein Loader-Umbau).
2. Modulrekord und Link-Phase für ESM ohne Verhaltensänderung am
   CommonJS-Pfad.
3. Async-Evaluate für import() und Hauptskript, require bleibt synchron.
4. Live bindings, Zyklen, Fehlerfälle, Tests gegen node.
5. README-Abschnitt "Groß" fortschreiben: import.meta erledigt, TLA erledigt.
