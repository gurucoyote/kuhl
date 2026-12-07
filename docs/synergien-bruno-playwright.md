# Bruno und Playwright in kuhl: wo sie sich berühren

Stand 2026-12-07. Grundlage: die vier Bruno-Tickets (kuhl-zj1, kuhl-igt,
kuhl-mw7, kuhl-0o0), das Playwright-Epic (kuhl-5iv) mit seinen sieben
Schichten, docs/bruno-vorabtests.md und docs/playwright-kompat-schicht.md.

## Kurzfassung

Die beiden Stränge sind zu etwa achtzig Prozent getrennt. Bruno braucht keinen
Prozess, Playwright keinen Bundler. Es gibt aber vier Stellen, an denen eine
Seite der anderen Arbeit abnimmt, und eine davon ist sofort nutzbar: die
Laufzeit-Session.

## Synergie 1: die Session (kuhl-mw7 und kuhl-5iv.1)

Beide brauchen dasselbe: eine Runtime samt Event-Loop, die mehr als einen Block
ausführt, ohne den Zustand zu verlieren.

- Bruno (kuhl-mw7): pre-request, Request, tests und post-response sind vier
  Blöcke in derselben Runtime; die Probe im Vorabtest zeigt, dass mehrere
  loop.Run-Aufrufe globalThis teilen und ein Promise danach abgeschlossen ist.
- Playwright (kuhl-5iv.1): dieselbe Struktur, plus einen Kanal aus einer
  Goroutine in die laufende Loop (eventloop.RunOnLoop, heute nirgends gerufen)
  und eine Registratur, die beim Ende alles einsammelt.

Folge: kuhl-mw7 legt den Session-Typ an (Runtime, Loop, RunBlock, Close), und
kuhl-5iv.1 erweitert ihn um RunOnLoop und Cleanup. Das ist billiger als zweimal
dieselbe Grundlage, und es hält den Aufräumteil an einer Stelle. Der Bundler
kuhl-a9e profitiert nicht davon, er hat einen anderen Zweck.

## Synergie 2: das Ausgabe- und Vergleichsgerüst (kuhl-0o0 und kuhl-5iv.7)

Beide Abnahmen lauten im Kern "dasselbe Skript, gleiche Ausgabe unter kuhl und
node". Das ist genau, was TestSameAsRealNode seit langem macht (runEnv mit
WORKDIR, Bytevergleich, Skip mit Grund ohne node).

Folge: keine neue Mechanik, aber eine gemeinsame Konvention für beide Stränge:
Fixtures unter testdata, Vergleich gegen node, Skip statt Rot ohne node. Das
gehört in beide Tickets als Satz, damit niemand ein zweites Gerüst erfindet.

## Synergie 3: der http-Ausbau (Bruno Stufe 2, kuhl-5iv.5, kuhl-5iv.6)

kuhl-5iv.5 legt net, tls, zlib, dns, http2 als Attrappen an und ergänzt
http.Agent als Klasse. Bruno braucht für Stufe 2 Dinge am selben Modul:
Cookies (Jar), Weiterleitungen als Option, Proxy.

Das ist keine gemeinsame Arbeit, sondern dieselbe Datei. Wer zuerst kommt, legt
die Form; die Attrappen aus L5 dürfen den echten Cookie-Jar nicht blockieren.
Empfehlung: VOR kuhl-5iv.5 klären, ob http in kuhl je echte Sockets bekommt
(L6 will das), damit L5 nicht in eine Sackgasse zu Attrappen greift, die später
niemand mehr aufbohren will.

## Synergie 4: kleine Allgemeinheiten (kuhl-5iv.5 und Bruno-Skripte)

performance.now, atob und btoa sind in L5 aus Playwright-Gründen nötig. Ein
Bruno-Testskript nutzt `res.getResponseTime()` und gelegentlich Base64; beides
ist danach da, ohne eigene Arbeit. Das ist ein Geschenk, kein Plan.

## Wo es keine Synergie gibt

- child_process (kuhl-5iv.2) und readline (kuhl-5iv.3): Bruno braucht beides
  nicht. kuhl startet Browser und Prozesse nicht, und ein API-Test braucht
  keinen Kindprozess.
- kuhl-5iv.4 (Signale, Prozessgruppe): ebenfalls Playwright-exklusiv.
- Bundler kuhl-a9e: Bruno-Dateien sind Skripte, sie werden nicht gebündelt.
  Playwright-Code kommt als npm-Paket und könnte gebündelt werden, aber das ist
  Playwright Stufe 3 und nicht im Umfang.
- Der eigene CDP-Weg (internal/browser/cdp) bleibt unberührt; beide Tickets
  sagen das schon.

## Vorschlag zur Reihenfolge

1. Bruno Stufe 1 (kuhl-zj1, kuhl-igt, kuhl-mw7, kuhl-0o0). Klein, selbsterklärend,
   und kuhl-mw7 liefert die Session, auf der Playwright L1 billiger wird.
2. Danach kuhl-5iv.1 auf der Session, dann L2, L3, L4.
3. kuhl-5iv.5 erst, wenn entschieden ist, ob http echte Sockets bekommt (L6).
4. Der Bundler kuhl-a9e steht frei; er hilft keinem der beiden Stränge.

## Was das an Tickets ändert

- kuhl-5iv.1 sollte kuhl-mw7 als Abhängigkeit bekommen, statt die Session
  doppelt zu bauen.
- kuhl-mw7 und kuhl-0o0 sollten den Satz zur Ausgabe aufnehmen: Fixture unter
  testdata, Bytevergleich gegen node, Skip mit Grund.
- kuhl-5iv.5 sollte den Vorbehalt zu http nennen (Attrappen vor der Frage, ob
  echte Sockets kommen).

Keine dieser Änderungen ist durchgeführt; sie sind Vorschlag, nicht Befund.

## Was diese Analyse nicht ist

Keine Zeitschätzung für Playwright. Die Schichten L1 bis L5 sind von einer
Voruntersuchung abgeleitet, nicht von mir gemessen; L2 ist dort selbst als
mittel bis groß eingestuft.
