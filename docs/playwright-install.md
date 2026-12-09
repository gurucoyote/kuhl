# Playwrights Browser ohne npm: Version, Revisionen, Ablage

Gilt für Ticket kuhl-br7. Gemessen am 09.12.2026 am Tarball
`playwright-core@1.65.2` und ergänzt um Messungen aus dem Lauf in
`~/dogfood-playwright` (dort `notes/cookbook-playwright-engines.md`,
`notes/eigenheiten.md`, `notes/measurements.md`). Diese Seite beschreibt nur
den Weg zu den Browsern; was danach kommt, steht in `async-generators.md` und
`playwright-kompat-schicht.md`.

## Warum man die Version nicht raten darf

1.49.1 konnte kein benutzbares WebKit liefern: der Build heißt
`webkit_ubuntu20.04_x64_special-2092`, ist eingefroren und verlangt
`libjxl.so.0.8`, `libavif.so.13`, `libspiel-1.0.so` und
`libWPEPlatform-2.0.so.0` - Bibliotheken, die es in focal nicht mehr gibt. Das
ist keine fehlende Zeile in kuhl, sondern ein Build, den niemand mehr pflegt.

1.65.2 kennt `debian13-x64` als eigene Zielplattform. In `lib/coreBundle.js`
steht für `ubuntu20.04-x64` dagegen `void 0`, also gar kein WebKit-Build mehr
(gemessen: `grep -c 'ubuntu20.04' lib/coreBundle.js` findet 16 Stellen, alle
leer).

## playwright-core holen, ohne npm

    curl -sSL https://registry.npmjs.org/playwright-core/-/playwright-core-1.65.2.tgz \
      | tar xz --strip-components=1 -C node_modules/playwright-core

Gemessen: 3.232.971 Bytes (3,2 MB), 2,1 s, danach liegen `cli.js`, `lib/` und
`browsers.json` da. Kein npm, kein kpm; `kpm add playwright-core@1.65.2` geht
auch, dann aber daran denken, dass kpm kein `node_modules/.bin` anlegt
(Ticket kuhl-s0w).

## Revisionen aus browsers.json, nicht aus der Doku

    chromium               1255   Chrome 159.0.8154.6
    chromium-headless-shell 1255  Chrome 159.0.8154.6
    firefox                1572   Firefox 159.0
    webkit                 2388   WebKit 27.2
    ffmpeg                 1013
    winldd                 1007
    android                1001

Gelesen mit `python3 -c` über `pw/browsers.json`. Die Revision ist der Teil,
der in die Download-URL gehört; die Fassungen in Klammern sind das, was der
Browser von sich meldet.

## Plattform-Pfade stehen im Paket

Alles in `lib/coreBundle.js` der jeweiligen Fassung:

    chromium   cftUrl("linux64/chrome-linux64.zip")      -> builds/cft/<browserVersion>/<suffix>
    headless   cftUrl("linux64/chrome-headless-shell-linux64.zip")
    firefox    builds/firefox/%s/firefox-debian-13.zip
    webkit     builds/webkit/%s/webkit-debian-13.zip     (debian13-x64)
    webkit     builds/webkit/%s/webkit-ubuntu-24.04.zip  (ubuntu24.04-x64)

Achtung, zwei Fallen:

- **Chrome for Testing liegt nicht auf Playwrights Spiegel.** `cftUrl` nennt als
  einzigen Spiegel `https://cdn.playwright.dev`, und
  `builds/cft/159.0.8154.6/linux64/chrome-linux64.zip` antwortet dort mit 24
  Byte `GatewayExceptionResponse` (gemessen im Lauf, Eigenheit 31). Die
  Originalquelle ist
  `https://storage.googleapis.com/chrome-for-testing-public/<version>/linux64/chrome-linux64.zip`,
  gemessen 200 und 199,3 MB.
- **Das Zip legt seinen Inhalt direkt ins Zielverzeichnis.** Für jede Engine ein
  eigenes Verzeichnis anlegen (`ms-playwright/webkit-2388`), sonst liegt
  MiniBrowser neben dem Chromium-Baum.

Die üblichen zwei Spiegel für die Playwright-eigenen Builds:

    https://cdn.playwright.dev/dbazure/download/playwright/<pfad>
    https://playwright.download.prss.microsoft.com/dbazure/download/playwright/<pfad>

## Abhängigkeiten aus derselben Datei abziehen

`coreBundle.js` trägt je Plattform die Paketlisten, die `install-deps` sonst
vorschlägt. Für `debian13-x64` gezählt: `tools` 11 Namen, `chromium` 21,
`firefox` 28, `webkit` 56. Ein Skript oder ein `grep` auf den Block genügt;
geraten werden muss hier nichts.

## Was kuhl beim Aufruf braucht

- `--allow-process`: Playwright lädt in einem Kindprozess. Ohne den Schalter
  bricht der Download mit `ERR_CHILD_PROCESS_BLOCKED` ab und nennt den Pfad,
  der freigegeben werden müsste.
- `PLAYWRIGHT_BROWSERS_PATH`: das Ziel der Downloads, sonst `~/.cache/ms-playwright`.
- `kpm transpile` **vor** dem Laden, nicht danach: 1.65.2 bricht sonst an
  `async function*` (goja parst es nicht). Gemessen: 116 Dateien, 31 auf es2017
  umgeschrieben. Die Fehlerkette je Version steht in `async-generators.md`.
- Ein Browser aus einem glibc-Build startet auf einem musl-Host nicht. Das ist
  eine Grenze des Hosts, nicht der Laufzeit; der Weg dort ist CDP gegen einen
  schon laufenden Browser.

Der vollständige Aufruf, gemessen im fremden Projekt:

    kuhl --allow-process "*" node_modules/playwright-core/cli.js install chromium

## Größen (09.12.2026)

    playwright-core Tarball   3,2 MB     Download, 2 s
    webkit                    94,7 MB    256 MB entpackt (debian-13)
    chromium (cft)            199,3 MB   414 MB entpackt
    chromium-headless-shell   125,7 MB   282 MB entpackt
    firefox                   113,5 MB   317 MB entpackt

## Was diese Seite nicht ist

Kein Container-Rezept und keine Hülle. Wer wissen will, wie man diese Bäume in
ein Image ohne dpkg oder in ein gepacktes Rootfs bringt, liest im fremden
Projekt `~/dogfood-playwright` weiter (dort `notes/cookbook-playwright-engines.md`
ab Abschnitt 4); das ist bewusst nicht Teil von kuhl.
