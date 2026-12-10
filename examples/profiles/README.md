# Playwright-Zustand zwischen Läufen

Die Skripte zu `docs/playwright-profilzustand.md`. Alle drei Wege, mit denen
Playwright Zustand über Prozessgrenzen trägt, an echten Läufen: persistentes
Profil, `storageState`, Verzeichnis kopieren.

Voraussetzung: `playwright-core` erreichbar (`npm install playwright-core` oder
`kpm add playwright-core@1.65.2`, bei 1.65.2 vorher `kpm transpile`), und kuhl
darf den Browser starten, also `--allow-process '*'`.

## storageState, das Format der Wahl

    BROWSER=chromium kuhl --allow-process '*' examples/profiles/state-save.js
    STATE=./state-chromium.json BROWSER=firefox kuhl --allow-process '*' examples/profiles/state-load.js

Die Datei trägt Cookies (auch Sitzungs-Cookies), localStorage und mit
`storageState({indexedDB: true})` auch IndexedDB, und sie ist
engine-unabhängig: einmal in Chromium geschrieben, lesen Firefox und WebKit
sie. Die Werte stehen im Klartext, die Datei ist ein Geheimnis.

## Persistentes Profil, und was es verliert

    PROFILE=./prof-demo kuhl --allow-process '*' examples/profiles/persistent-save.js
    PROFILE=./prof-demo kuhl --allow-process '*' examples/profiles/persistent-read.js

Das Profil trägt Cookie und localStorage über Prozessgrenzen, aber kein
Sitzungs-Cookie ohne Ablauf; `read session-cookies` zeigt 0. Zwei Prozesse auf
demselben Verzeichnis sind nicht geschützt: jeder Lauf bekommt sein eigenes
Verzeichnis oder seinen eigenen Kontext.

## Anmeldung über ein Formular

    go run ./examples/profiles/login-server &
    kuhl --allow-process '*' examples/profiles/login-save.js
    STATE=./state-login.json BROWSER=webkit kuhl --allow-process '*' examples/profiles/login-check.js

Der Server setzt `sid` als Sitzungs-Cookie (HttpOnly) und `remember` mit
Ablauf; `/app` füllt localStorage und IndexedDB. `login-check` geht mit dem
gesicherten Zustand direkt auf `/app`: `who angemeldet als martin` in allen
drei Engines. Dasselbe mit dem Profilverzeichnis endet bei "nicht
angemeldet", weil die sid fehlt.
