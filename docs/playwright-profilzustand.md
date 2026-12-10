# Playwright-Zustand zwischen Läufen: was trägt, was nicht

Stand 10.12.2026. Gemessen unter kuhl mit playwright-core 1.65.2 und den drei
Engines Chromium 1255, Firefox 1572 und WebKit 2388, gegen example.com und
gegen einen kleinen Anmeldeserver (`examples/profiles/login-server`). Alle
Zahlen stammen aus den Läufen; die Playwright-Doku wird nur dort zitiert, wo
sie eine Grenze nennt, die hier nicht gemessen ist.

Die Frage: ein Lauf meldet sich irgendwo an oder baut Zustand auf. Was davon
überlebt den Prozess, was lässt sich auf einen zweiten Lauf und auf eine andere
Engine mitnehmen, und wo liegt es auf der Platte?

kuhl braucht dafür keinen eigenen Code. Alle drei Wege sind JS-Aufrufe aus
playwright-core und laufen unverändert; nötig sind nur `--allow-process`
(Playwright startet den Browser) und ein beschreibbarer Pfad.

## Die drei Wege

1. Persistentes Profil: `launchPersistentContext(userDataDir)`; der Browser
   schreibt sein ganzes Profil in ein Verzeichnis, jeder Lauf liest dasselbe.
2. `storageState`: `context.storageState()` schreibt JSON mit Cookies und
   localStorage (optional IndexedDB); `newContext({storageState})` setzt es ein.
3. Profilverzeichnis roh kopieren.

## Weg 1: persistentes Profil

Lauf 1 (`examples/profiles/persistent-save.js`) legt ein Verzeichnis an,
besucht example.com, setzt Cookie `pwtest=alpha` (eine Stunde) und
localStorage `lskey=lsval`. Lauf 2 (`persistent-read.js`), neuer Prozess,
dasselbe Verzeichnis: Cookie, Dokument-Cookie und localStorage sind da. Das
Profil trägt über Prozessgrenzen.

Auf der Platte: 2 MB, 62 Dateien. `Default/Cookies` ist SQLite mit 20.480
Bytes, `Default/Local Storage/leveldb/000003.log` 226 Bytes. Der Wert steht in
`encrypted_value`, 51 Bytes, Präfix `763130` = "v10": Chromiums AES-CBC mit dem
festen Schlüssel aus `--password-store=basic`, den Playwright setzt. Eine Kopie
des Verzeichnisses auf demselben Host liest den Wert wieder. Ob das über
Rechner hinweg gilt, ist nicht gemessen; mit einem echten Schlüsselbund wäre es
das nicht.

IndexedDB liegt daneben und bleibt ebenfalls.

Was das Profil nicht trägt: Sitzungs-Cookies. Ein Cookie ohne Ablaufdatum
(`expires=-1`) ist nach dem Neustart weg. Das ist der wichtigste Unterschied
für Anmeldungen, weil viele Logins genau solche Cookies setzen. Chrome kann
Sitzungen mit "Zuletzt geöffnete Tabs fortsetzen" wiederherstellen, headless
ist das nicht eingestellt; gemessen ist der Verlust.

Zwei Prozesse auf demselben Verzeichnis sind nicht geschützt: der zweite Lauf
startet ohne Fehler und ohne Sperre, ein `SingletonLock` liegt nicht im Profil.
Die Headless-Shell sieht beim zweiten Lauf nicht einmal die Daten des ersten,
der volle Chrome sieht sie live. Wer zwei Läufe parallel fährt, gibt ihnen
verschiedene Verzeichnisse; das Verzeichnis selbst warnt nicht.

## Weg 2: storageState

Lauf 1 (`state-save.js`) mit normalem Kontext: Cookie mit Ablauf (`pwtest`),
Cookie ohne Ablauf (`sess`), localStorage; danach `storageState` als JSON. Die
Datei ist reines JSON, die Cookie-Werte stehen im Klartext: `cookies` mit name,
value, domain, path, expires, httpOnly, secure, sameSite, `origins` mit
localStorage-Einträgen.

Lauf 2 (`state-load.js`) mit frischem Browser und `newContext({storageState})`:
beide Cookies sind da, auch der Sitzungs-Cookie, dazu der localStorage-Wert.
Dieselbe Datei in Firefox und WebKit eingesetzt liefert dieselben Werte.
storageState ist damit engine-unabhängig, jedenfalls für Cookies und
localStorage in dieser Richtung (Chromium schreibt, Firefox und WebKit lesen).

IndexedDB ist nicht standardmäßig drin. Ohne Option: `state-bytes 417`,
`idb-in-json no`, in der neuen Datenbank `DB-NEW`. Mit
`storageState({indexedDB: true})` in 1.65.2: `state-bytes 822`,
`idb-in-json yes`, und Chromium, Firefox und WebKit lesen den Wert. Ohne die
Option fehlt die Datenbank still, ohne Fehler.

## Weg 3: Verzeichnis roh kopieren

Profil kopiert, mit Chromium geöffnet: Cookie und localStorage sind da. Mit
Firefox auf demselben Verzeichnis: nichts, `cookies-total 0`, localStorage
`null`. Firefox liest die Chromium-Dateien nicht; das Verzeichnis ist für ihn
ein leeres Profil. Kopieren ist eine Übertragung innerhalb einer Engine (auf
demselben Host), keine zwischen Engines.

## Gegenprobe an einem echten Formular

Der eigentliche Fall ist eine Anmeldung. Dafür liegt ein kleiner Go-Server
dabei (`examples/profiles/login-server`, ein File, keine Abhängigkeiten):
`GET /login` zeigt ein Formular, `POST /login` prüft martin/geheim, setzt `sid`
(HttpOnly, kein Ablauf) und `remember` (eine Stunde), `/app` fragt
`/api/whoami` ab und füllt localStorage und IndexedDB. Die Sitzungen liegen im
Speicher des Servers; ein Neustart macht sie ungültig, das ist Absicht.

Persistentes Profil mit Anmeldung: Lauf 2 hat den Zustand vollständig, die
Anmeldung nicht. `sid-cookie 0`, `remember 1`, localStorage und IndexedDB da,
`/app` sagt "nicht angemeldet". Mit dem vollen Chrome dasselbe, also keine
Eigenheit der Headless-Shell.

storageState mit Anmeldung (`login-save.js`, dann `login-check.js`): die
Anmeldung gilt in allen drei Engines, `who angemeldet als martin`, `sid 1`,
`remember 1`, localStorage und IndexedDB übertragen. Damit ist die Anmeldung
zwischen Läufen und zwischen Engines übertragbar, samt HttpOnly-Sitzungs-Cookie.

Nebenbefund zur Sicherheit: die sid steht in der Datei im Klartext. Wer die
Datei liest, ist angemeldet, solange der Server die Sitzung kennt.

## Tabelle

    Zustandsart                Profil              storageState          Verzeichnis kopieren
    Cookies mit Ablauf         ja                  ja                    ja, nur gleiche Engine
    Cookie-Werte               verschlüsselt (v10) Klartext              ja, gleiche Engine
    Sitzungs-Cookies           nein (gemessen)     ja                    nein
    localStorage               ja                  ja                    ja, nur gleiche Engine
    IndexedDB                  ja                  nur mit indexedDB:true ja, nur gleiche Engine
    sessionStorage             nein (Doku: kein API) nein                nein
    WebAuthn/Passkeys          ungemessen          Doku: enthalten       ungemessen
    httpOnly-Cookies           ja, bis zum Schließen ja (sid im Klartext) ja, gleiche Engine
    andere Engine              nein                ja                    nein
    zwei Prozesse gleichzeitig ungeschützt        je Kontext getrennt   -
    Größe nach einem Lauf      2 MB, 62 Dateien    618 Bytes (822 mit IDB) 2 MB

## Was daraus folgt

- Zum Mitnehmen von Zustand zwischen Läufen ist storageState das richtige
  Format: klein, lesbar, engine-unabhängig, trägt auch Sitzungs-Cookies. Das
  Profilverzeichnis ist die falsche Transportform: groß, an eine Engine
  gebunden, verliert Sitzungs-Cookies.
- Wer je Kontext arbeitet, braucht kein Profil: `newContext({storageState})`
  trennt Läufe sauber, während ein geteiltes `userDataDir` es nicht tut.
- Für IndexedDB gehört `indexedDB: true` dazu, sonst fehlt Firebase-artiger
  Login still.
- storageState-Dateien sind Geheimnisse im Klartext. Ablage außerhalb des
  Repos oder mit Rechten, die niemand sonst liest; im Repo gitignored, wie es
  die Playwright-Doku für playwright/.auth verlangt.

## Grenzen dieser Messung

- Das Formular ist eine Seite ohne Redirect-Kette, kein SSO und kein OAuth.
  Für die Frage "überträgt sich die Anmeldung" ist es der echte Fall, für
  einen mehrstufigen Login (IdP, MFA) eine Probe, kein Beweis.
- Server und Browser liefen auf demselben Host. Ein zweiter Rechner ist nicht
  gemessen; die Profilkopie lief ebenfalls nur auf demselben Host.
- Die Sitzungen des Servers liegen im Speicher; nach einem Neustart ist jede
  gespeicherte sid ungültig.
- Nur Chromium schreibt Zustand; Firefox und WebKit lesen. Die Gegenrichtung
  ist nicht gemessen, sollte nach dem Format aber genauso gehen.
- Headless. Ein sichtbarer Browser kann Sitzungs-Cookies anders behandeln.
