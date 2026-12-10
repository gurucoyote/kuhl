# sqlite3: die Shell im Binary

kuhl enthält seit dem 10.12.2026 den SQLite-Shell-Befehl. Er antwortet auf den
Namen `sqlite3`, genau wie das C-Programm, und wird über einen Symlink oder als
Unterbefehl erreicht:

    ln -s "$(command -v kuhl)" ~/.local/bin/sqlite3
    sqlite3 datei.db "select 1;"

    kuhl sqlite3 datei.db "select 1;"

Ohne Datenbankdatei und ohne SQL liest die Shell von stdin, wie das Original;
`-batch` und `-interactive` werden angenommen und ändern nichts, weil kuhl
keine Eingabeaufforderung beantwortet.

## Was es kann

Die Optionsnamen sind die der C-Shell: `-header`, `-csv`, `-separator`,
`-nullvalue`, `-readonly`, `-nofollow`, `-echo`, `-bail`, `-init`, `-cmd`,
`-version`, `-help`. Die Punktbefehle:

    .parameter .auth .backup .bail .changes .clone .crlf .databases .dbconfig
    .dbtotxt .dump .echo .eqp .exit .explain .filectrl .fullschema .headers
    .help .import .indexes .intck .limit .lint .mode .nullvalue .once .open
    .output .print .quit .read .restore .save .schema .separator .show .stats
    .tables .timeout .timer .trace .version .width

Ausgabemodi: list, csv, tabs, line, column, table, box, markdown, json, quote,
insert, html, ascii. `-version` meldet die eingebaute Version, gemessen
3.54.1 (2026-10-16).

## Was fehlt

- `.shell` und `.system`: kuhl startet keine Shell.
- `loadExtension`: Erweiterungen werden nicht geladen.
- `createFunction`, `loadExtension`, `Session` (Changesets), `serialize` und
  `aggregate` im Modul `node:sqlite`; der Aufruf wirft `ERR_SQLITE_UNSUPPORTED`
  mit Namen, statt still nichts zu tun.
- die interaktive Zeilenbearbeitung des C-Programms (Historie, Tab-Vervoll-
  ständigung); die Shell liest zeilenweise.

## node:sqlite als Modul

Shell und Modul teilen sich die Engine:

    const { DatabaseSync } = require('node:sqlite');
    const db = new DatabaseSync(':memory:');
    db.exec('create table t (v)');
    const ins = db.prepare('insert into t values (:v)');
    console.log(ins.run({ v: 42 }).changes);          // 1
    console.log(db.prepare('select v from t').all()); // [ { v: 42 } ]

Da ist: `DatabaseSync` (open, close, exec, prepare, location, isOpen,
isTransaction), `StatementSync` (run, get, all, iterate, columns,
setAllowBareNamedParameters, setAllowUnknownNamedParameters, setReadBigInts,
setReturnArrays), die Modul-Funktion `backup` und `constants`. Ganzzahlen
kommen als Number und werfen `ERR_OUT_OF_RANGE` ausserhalb des sicheren
Bereichs, mit `setReadBigInts(true)` als BigInt - wie in node. Blobs sind
`Uint8Array`.

Nicht da: `createFunction`, `loadExtension`, `Session` und Changesets,
`serialize`/`deserialize`, `aggregate`, `setAuthorizer`. Der Aufruf wirft
`ERR_SQLITE_UNSUPPORTED` und nennt den Namen; die Oberflaeche existiert, damit
`typeof db.function === "function"` stimmt, aber sie behauptet keine Arbeit.

Messung: `internal/nodejs/testdata/sqlite_module.js` laeuft in node und in
kuhl, und die Ausgabe ist Byte fuer Byte gleich (node v24.18.1). Der Test heisst
`TestSameAsRealNode/sqlite_module.js`.

## Herkunft, Gewicht, Prüfung

`internal/sqlite3` ist aus akmesh übernommen (gleicher Autor, gleiche Lizenz,
BSD 3-Clause) und liegt dort als `internal/sqlite3`; die Abweichungen von der
C-Shell sind in akmesh `docs/design/sqlite3.md` festgehalten. SQLite selbst
steckt als reines Go in `modernc.org/sqlite` v1.64.0, ohne CGO; die Lizenztexte
stehen in `THIRD_PARTY_NOTICES.md` und in den Modulverzeichnissen (SQLite ist
Public Domain, sqlite-vec MIT).

Das Binary wächst dadurch um 3.919.872 Bytes gestrippt (18.714.887 auf
22.634.759, gemessen am 10.12.2026 mit `-trimpath -ldflags "-s -w"`).

Geprüft wird mit `go test ./internal/sqlite3`: 99 Goldfälle unter
`internal/sqlite3/testdata/cases` plus die Tests für Import, Dump, Explain und
die Punktbefehle. `make-golden.sh` erzeugt die Fälle gegen ein echtes
sqlite3-Programm; die Erwartungen sind also nicht von kuhl selbst geschrieben.
